package ctxclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/tmaxmax/go-sse"
)

// SSEState отслеживает жизненный цикл подключения потока событий реального времени.
type SSEState string

const (
	SSEDisconnected SSEState = "disconnected"
	SSEConnecting   SSEState = "connecting"
	SSEConnected    SSEState = "connected"
	SSEReconnecting SSEState = "reconnecting"

	defaultSSEResponseHeaderTimeout = 15 * time.Second
	maxSSEErrorBodyBytes            = 4096
)

// SSEOptions настраивает переподключение и обработчики StreamEvents.
type SSEOptions struct {
	Since                 int64
	InitialBackoff        time.Duration
	MaxBackoff            time.Duration
	ResponseHeaderTimeout time.Duration
	OnEvent               func(contracts.Event)
	OnState               func(SSEState, error)
}

// ListEventsOnce загружает накопленные события из GET /api/v1/events?since=<n>&once=true.
func (c *Client) ListEventsOnce(ctx context.Context, since int64) ([]contracts.Event, error) {
	url := fmt.Sprintf("%s/api/v1/events?since=%d&once=true", strings.TrimRight(c.BaseURL, "/"), since)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Recovery-Version", "recovery.v1")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	c.applyIdentityHeaders(req)
	if since > 0 {
		req.Header.Set("Last-Event-ID", strconv.FormatInt(since, 10))
		req.Header.Set("Stream-Epoch", "e1")
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, &APIError{StatusCode: resp.StatusCode, Body: readCappedSSEErrorBody(resp)}
	}

	var events []contracts.Event
	readCfg := &sse.ReadConfig{MaxEventSize: 2 << 20}
	for ev, err := range sse.Read(resp.Body, readCfg) {
		if err != nil {
			return events, err
		}
		var ce contracts.Event
		if err := json.Unmarshal([]byte(ev.Data), &ce); err != nil {
			continue
		}
		events = append(events, ce)
	}
	return events, nil
}

// StreamEvents поддерживает постоянное SSE-соединение с GET /api/v1/events с
// воспроизведением по Last-Event-ID и экспоненциальным backoff до отмены ctx.
func (c *Client) StreamEvents(ctx context.Context, opts SSEOptions) {
	backoff := opts.InitialBackoff
	if backoff <= 0 {
		backoff = time.Second
	}
	maxBackoff := opts.MaxBackoff
	if maxBackoff <= 0 {
		maxBackoff = 15 * time.Second
	}
	lastSeq := opts.Since
	streamEpoch := ""
	firstAttempt := true

	sseClient, ownedTransport := c.newSSEHTTPClient(opts.ResponseHeaderTimeout)
	if ownedTransport {
		defer sseClient.CloseIdleConnections()
	}

	notifyState := func(st SSEState, err error) {
		if opts.OnState != nil {
			opts.OnState(st, err)
		}
	}

	for {
		if ctx.Err() != nil {
			notifyState(SSEDisconnected, nil)
			return
		}
		if firstAttempt {
			notifyState(SSEConnecting, nil)
			firstAttempt = false
		} else {
			notifyState(SSEReconnecting, nil)
		}

		err := c.streamOnce(ctx, sseClient, &lastSeq, &streamEpoch, func() {
			backoff = opts.InitialBackoff
			if backoff <= 0 {
				backoff = time.Second
			}
			notifyState(SSEConnected, nil)
		}, func(ev contracts.Event) {
			if opts.OnEvent != nil {
				opts.OnEvent(ev)
			}
		})

		if ctx.Err() != nil {
			notifyState(SSEDisconnected, nil)
			return
		}
		if isTerminalSSEError(err) {
			notifyState(SSEDisconnected, err)
			return
		}
		notifyState(SSEReconnecting, err)

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			notifyState(SSEDisconnected, nil)
			return
		case <-timer.C:
		}
		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func (c *Client) newSSEHTTPClient(headerTimeout time.Duration) (*http.Client, bool) {
	if headerTimeout <= 0 {
		headerTimeout = defaultSSEResponseHeaderTimeout
	}
	var rt http.RoundTripper
	owned := false
	switch {
	case c.HTTP != nil && c.HTTP.Transport != nil:
		if tr, ok := c.HTTP.Transport.(*http.Transport); ok {
			cloned := tr.Clone()
			cloned.ResponseHeaderTimeout = headerTimeout
			rt = cloned
			owned = true
		} else {
			rt = c.HTTP.Transport
		}
	default:
		if dt, ok := http.DefaultTransport.(*http.Transport); ok {
			cloned := dt.Clone()
			cloned.ResponseHeaderTimeout = headerTimeout
			rt = cloned
		} else {
			rt = &http.Transport{ResponseHeaderTimeout: headerTimeout}
		}
		owned = true
	}
	return &http.Client{Timeout: 0, Transport: rt}, owned
}

func readCappedSSEErrorBody(resp *http.Response) string {
	if resp == nil {
		return ""
	}
	if resp.Body == nil {
		return resp.Status
	}
	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, maxSSEErrorBodyBytes))
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxSSEErrorBodyBytes))
	if trimmed := strings.TrimSpace(string(bodyBytes)); trimmed != "" {
		return trimmed
	}
	return resp.Status
}

func (c *Client) streamOnce(ctx context.Context, sseClient *http.Client, lastSeq *int64, streamEpoch *string, onConnected func(), onEvent func(contracts.Event)) error {
	endpoint := strings.TrimRight(c.BaseURL, "/") + "/api/v1/events"
	if *lastSeq == 0 {
		endpoint += "?since=0"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Recovery-Version", "recovery.v1")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	c.applyIdentityHeaders(req)
	if *lastSeq > 0 {
		req.Header.Set("Last-Event-ID", strconv.FormatInt(*lastSeq, 10))
		ep := *streamEpoch
		if ep == "" {
			ep = "e1"
		}
		req.Header.Set("Stream-Epoch", ep)
	}

	if sseClient == nil {
		var owned bool
		sseClient, owned = c.newSSEHTTPClient(0)
		if owned {
			defer sseClient.CloseIdleConnections()
		}
	}
	resp, err := sseClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusConflict {
		bodyText := readCappedSSEErrorBody(resp)
		var conflict struct {
			Error    string `json:"error"`
			Epoch    string `json:"epoch"`
			Boundary string `json:"boundary"`
		}
		_ = json.Unmarshal([]byte(bodyText), &conflict)
		if b, parseErr := strconv.ParseInt(strings.TrimSpace(conflict.Boundary), 10, 64); parseErr == nil && b > 0 {
			*lastSeq = b
		} else {
			*lastSeq = 0
		}
		*streamEpoch = strings.TrimSpace(conflict.Epoch)
		return &APIError{StatusCode: resp.StatusCode, Body: bodyText}
	}
	if resp.StatusCode != http.StatusOK {
		return &APIError{StatusCode: resp.StatusCode, Body: readCappedSSEErrorBody(resp)}
	}
	if ep := strings.TrimSpace(resp.Header.Get("Stream-Epoch")); ep != "" {
		if *streamEpoch != "" && *streamEpoch != ep {
			*lastSeq = 0
		}
		*streamEpoch = ep
	}
	if onConnected != nil {
		onConnected()
	}

	readCfg := &sse.ReadConfig{MaxEventSize: 2 << 20}
	for ev, err := range sse.Read(resp.Body, readCfg) {
		if err != nil {
			return err
		}
		var ce contracts.Event
		if err := json.Unmarshal([]byte(ev.Data), &ce); err != nil {
			continue
		}
		if ce.Seq <= *lastSeq {
			continue
		}
		*lastSeq = ce.Seq
		if onEvent != nil {
			onEvent(ce)
		}
	}
	return nil
}

func isTerminalSSEError(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	switch apiErr.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusUpgradeRequired:
		return true
	default:
		return false
	}
}
