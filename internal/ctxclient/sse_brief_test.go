package ctxclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestStreamEventsResponseHeaderTimeoutReconnects(t *testing.T) {
	t.Parallel()

	var attempts atomic.Int32
	unblockFirst := make(chan struct{})
	defer close(unblockFirst)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if n == 1 {
			// Stall before writing response headers.
			select {
			case <-unblockFirst:
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Stream-Epoch", "e1")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		ev := contracts.Event{
			Seq:  7,
			Kind: "spec.approved",
		}
		raw, _ := json.Marshal(ev)
		_, _ = fmt.Fprintf(w, "id: 7\ndata: %s\n\n", string(raw))
		if flusher != nil {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer srv.Close()

	baseTr := http.DefaultTransport.(*http.Transport).Clone()
	baseTr.ResponseHeaderTimeout = 0
	cl := &Client{
		BaseURL: srv.URL,
		Token:   "tok",
		HTTP:    &http.Client{Transport: baseTr},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var mu sync.Mutex
	var sawReconnecting bool
	var gotEvent contracts.Event
	eventCh := make(chan contracts.Event, 1)

	done := make(chan struct{})
	go func() {
		defer close(done)
		cl.StreamEvents(ctx, SSEOptions{
			InitialBackoff:        20 * time.Millisecond,
			MaxBackoff:            50 * time.Millisecond,
			ResponseHeaderTimeout: 80 * time.Millisecond,
			OnState: func(st SSEState, _ error) {
				if st == SSEReconnecting {
					mu.Lock()
					sawReconnecting = true
					mu.Unlock()
				}
			},
			OnEvent: func(ev contracts.Event) {
				select {
				case eventCh <- ev:
				default:
				}
				cancel()
			},
		})
	}()

	select {
	case gotEvent = <-eventCh:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for SSE event after header timeout reconnect (attempts=%d)", attempts.Load())
	}
	<-done

	if gotEvent.Seq != 7 {
		t.Fatalf("got event seq=%d, want 7", gotEvent.Seq)
	}
	mu.Lock()
	reconn := sawReconnecting
	mu.Unlock()
	if !reconn {
		t.Fatalf("expected SSEReconnecting state after stalled headers")
	}
	if baseTr.ResponseHeaderTimeout != 0 {
		t.Fatalf("caller transport was mutated: ResponseHeaderTimeout=%v", baseTr.ResponseHeaderTimeout)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSSENon200DrainsCappedBodyAndReturnsErrorText(t *testing.T) {
	t.Parallel()

	var mode atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		switch mode.Load() {
		case 0:
			_, _ = w.Write([]byte("backend overloaded\n"))
		case 1:
			_, _ = w.Write([]byte(strings.Repeat("x", maxSSEErrorBodyBytes+512)))
		case 2:
			// Empty response body triggers fallback to resp.Status.
		}
	}))
	defer srv.Close()

	cl := &Client{BaseURL: srv.URL, Token: "tok", HTTP: srv.Client()}

	// 1. ListEventsOnce surfaces body text.
	_, err := cl.ListEventsOnce(context.Background(), 0)
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("ListEventsOnce: expected APIError, got %v", err)
	}
	if apiErr.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("ListEventsOnce: got status %d, want 503", apiErr.StatusCode)
	}
	if !strings.Contains(apiErr.Body, "backend overloaded") {
		t.Fatalf("ListEventsOnce: expected body to contain 'backend overloaded', got %q", apiErr.Body)
	}

	// 2. streamOnce surfaces body text.
	var seq int64
	var epoch string
	sseClient, owned := cl.newSSEHTTPClient(2 * time.Second)
	if !owned {
		t.Fatalf("expected owned cloned transport for *http.Transport")
	}
	defer sseClient.CloseIdleConnections()
	err = cl.streamOnce(context.Background(), sseClient, &seq, &epoch, nil, nil)
	apiErr = nil
	if !errors.As(err, &apiErr) {
		t.Fatalf("streamOnce: expected APIError, got %v", err)
	}
	if apiErr.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("streamOnce: got status %d, want 503", apiErr.StatusCode)
	}
	if !strings.Contains(apiErr.Body, "backend overloaded") {
		t.Fatalf("streamOnce: expected body to contain 'backend overloaded', got %q", apiErr.Body)
	}

	// 3. Large (> 4096 byte) error body is truncated to maxSSEErrorBodyBytes.
	mode.Store(1)
	err = cl.streamOnce(context.Background(), sseClient, &seq, &epoch, nil, nil)
	apiErr = nil
	if !errors.As(err, &apiErr) {
		t.Fatalf("streamOnce large body: expected APIError, got %v", err)
	}
	if len(apiErr.Body) != maxSSEErrorBodyBytes {
		t.Fatalf("expected truncated body length %d, got %d", maxSSEErrorBodyBytes, len(apiErr.Body))
	}

	// 4. Empty non-200 error body falls back to HTTP status text.
	mode.Store(2)
	err = cl.streamOnce(context.Background(), sseClient, &seq, &epoch, nil, nil)
	apiErr = nil
	if !errors.As(err, &apiErr) {
		t.Fatalf("streamOnce empty body: expected APIError, got %v", err)
	}
	if apiErr.Body != "503 Service Unavailable" {
		t.Fatalf("expected fallback status text '503 Service Unavailable', got %q", apiErr.Body)
	}

	// 5. Default ResponseHeaderTimeout is 15s on cloned transport, and custom non-*http.Transport is preserved as non-owned.
	defClient, defOwned := (&Client{BaseURL: srv.URL}).newSSEHTTPClient(0)
	if !defOwned {
		t.Fatalf("expected owned default transport")
	}
	defer defClient.CloseIdleConnections()
	tr, ok := defClient.Transport.(*http.Transport)
	if !ok || tr.ResponseHeaderTimeout != defaultSSEResponseHeaderTimeout {
		t.Fatalf("expected default ResponseHeaderTimeout=%v, got %T %+v", defaultSSEResponseHeaderTimeout, defClient.Transport, tr)
	}
	customRT := roundTripFunc(func(r *http.Request) (*http.Response, error) { return srv.Client().Do(r) })
	customClient, customOwned := (&Client{BaseURL: srv.URL, HTTP: &http.Client{Transport: customRT}}).newSSEHTTPClient(0)
	if customOwned {
		t.Fatalf("expected owned=false for caller-provided custom RoundTripper")
	}
	if customClient.Transport == nil {
		t.Fatalf("expected custom RoundTripper to be preserved")
	}
}

func TestBuildBriefParallelHubQueries(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepoWithBranch(t, "main")

	const perCallDelay = 150 * time.Millisecond
	var healthDone atomic.Int64

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"status":"ok","postgres_ok":true,"openviking_ok":true}`))
			healthDone.Store(time.Now().UnixNano())
		case "/api/v1/proposals":
			time.Sleep(perCallDelay)
			_, _ = w.Write([]byte(`{"proposals":[{"id":"p1","kind":"decision","title":"D1","status":"pending"}]}`))
		case "/api/v1/inbox":
			time.Sleep(perCallDelay)
			_, _ = w.Write([]byte(`{"items":[{"id":"i1"},{"id":"i2"}]}`))
		case "/api/v1/leases":
			time.Sleep(perCallDelay)
			_, _ = w.Write([]byte(`{"leases":[{"worktree_key":"repo/main","actor_id":"dev","session_id":"s1","phase":"implement","state":"working"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cl := &Client{BaseURL: srv.URL, Token: "tok", HTTP: srv.Client()}
	brief, err := BuildBriefWithOptions(ctx, cl, repo, BriefOptions{Full: false})
	postHealthElapsed := time.Since(time.Unix(0, healthDone.Load()))
	if err != nil {
		t.Fatalf("BuildBriefWithOptions: %v", err)
	}
	if brief.ControlPlane.PendingProposals != 1 {
		t.Fatalf("got PendingProposals=%d, want 1", brief.ControlPlane.PendingProposals)
	}
	if brief.ControlPlane.OpenInboxCount != 2 {
		t.Fatalf("got OpenInboxCount=%d, want 2", brief.ControlPlane.OpenInboxCount)
	}
	if len(brief.ActiveLeases) != 1 || brief.ActiveLeases[0].WorktreeKey != "repo/main" {
		t.Fatalf("unexpected ActiveLeases: %+v", brief.ActiveLeases)
	}
	// Sequential execution would take >= 3 * 150ms = 450ms; parallel should finish well under 380ms.
	if postHealthElapsed >= 380*time.Millisecond {
		t.Fatalf("expected parallel post-health Hub queries (< 380ms), took %v", postHealthElapsed)
	}
}
