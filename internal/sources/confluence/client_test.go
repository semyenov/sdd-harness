package confluence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type recordingPublisher struct {
	writes []string
	titles []string
}

func (*recordingPublisher) Health(context.Context) error { return nil }
func (p *recordingPublisher) PutResource(_ context.Context, uri, title, body string, _ map[string]any) error {
	p.writes = append(p.writes, uri+"\n"+body)
	p.titles = append(p.titles, title)
	return nil
}

func TestSyncPagesRedactsBlocksAndPreservesSnapshotOnOutage(t *testing.T) {
	ctx := context.Background()
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" || r.URL.Query().Get("expand") != "body.view,body.storage,version,space" {
			t.Errorf("unexpected request headers or query: %v %v", r.Header, r.URL.Query())
		}
		if fail {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		switch r.URL.Path {
		case "/rest/api/content/1":
			fmt.Fprint(w, `{"id":"1","title":"Guide","space":{"key":"DOC"},"version":{"number":3},"body":{"view":{"value":"<p>Contact user@example.com</p>"}},"_links":{"webui":"/pages/1"}}`)
		case "/rest/api/content/2":
			fmt.Fprint(w, `{"id":"2","title":"Private","space":{"key":"DOC"},"version":{"number":1},"body":{"view":{"value":"<pre>-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEA...\n-----END RSA PRIVATE KEY-----</pre>"}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	repo := store.NewMemoryStore()
	if err := repo.UpsertSource(ctx, store.Source{ID: "source-1", Name: "wiki"}); err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	pub := &recordingPublisher{}
	cfg := Config{BaseURL: srv.URL, PAT: "test-token", PageIDs: []string{"1", "2"}}
	summary, err := Sync(ctx, repo, pub, scanner, "source-1", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if summary.SyncedPages != 1 || summary.BlockedSecret != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	materials, err := repo.ListActiveMaterials(ctx, nil)
	if err != nil || len(materials) != 1 {
		t.Fatalf("materials: %+v, %v", materials, err)
	}
	m := materials[0]
	if m.ExternalKey != "confluence:DOC:1" || m.SourceVersion != "3" || m.VikingURI != "viking://resources/confluence/DOC/1.md" || m.Provenance["url"] != srv.URL+"/pages/1" {
		t.Fatalf("unexpected material: %+v", m)
	}
	if strings.Contains(m.BodyText, "user@example.com") || !strings.Contains(m.BodyText, "[REDACTED:EMAIL]") {
		t.Fatalf("body not redacted: %q", m.BodyText)
	}
	if len(pub.writes) < 2 || strings.Contains(pub.writes[0], "user@example.com") {
		t.Fatalf("unexpected publications: %v", pub.writes)
	}
	hasOverview := false
	for _, w := range pub.writes {
		if strings.Contains(w, "viking://resources/confluence/DOC/.overview.md") {
			hasOverview = true
			break
		}
	}
	if !hasOverview {
		t.Fatalf("expected confluence directory overview to be published, got: %v", pub.writes)
	}
	initialWrites := len(pub.writes)
	audits := repo.AuditEvents()
	if len(audits) != 1 || audits[0].Decision != "deny" || audits[0].FilePath != "confluence:DOC:2" {
		t.Fatalf("unexpected audit: %+v", audits)
	}
	events, err := repo.ListEventsSince(ctx, 0, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("events: %+v, %v", events, err)
	}
	if _, err := Sync(ctx, repo, pub, scanner, "source-1", cfg); err != nil {
		t.Fatal(err)
	}
	if len(pub.writes) != initialWrites {
		t.Fatalf("unchanged page republished: %v", pub.writes)
	}
	events, _ = repo.ListEventsSince(ctx, 0, 10)
	if len(events) != 1 {
		t.Fatalf("unchanged page emitted event: %+v", events)
	}
	fail = true
	if _, err := Sync(ctx, repo, pub, scanner, "source-1", cfg); err == nil {
		t.Fatal("expected outage error")
	}
	materials, err = repo.ListActiveMaterials(ctx, nil)
	if err != nil || len(materials) != 1 || materials[0].BodyText != m.BodyText || materials[0].Revision != m.Revision {
		t.Fatalf("snapshot changed on outage: %+v, %v", materials, err)
	}
	source, err := repo.GetSourceByName(ctx, "wiki")
	if err != nil || !strings.Contains(source.LastError, "HTTP 503") {
		t.Fatalf("source error not recorded: %+v, %v", source, err)
	}
}

func TestSyncSanitizesTitlePIIAndBlocksTitleSecret(t *testing.T) {
	ctx := context.Background()
	secretTitle := "Release token bearer " + "abcdefghijklmnopqrstuvwxyz0123456789"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/content/10":
			fmt.Fprint(w, `{"id":"10","title":"Runbook alice@corp.example +7 999 123-45-67","space":{"key":"OPS"},"version":{"number":1},"body":{"view":{"value":"<p>Clean body</p>"}},"_links":{"webui":"/pages/10"}}`)
		case "/rest/api/content/11":
			fmt.Fprintf(w, `{"id":"11","title":%q,"space":{"key":"OPS"},"version":{"number":1},"body":{"view":{"value":"<p>Clean body</p>"}},"_links":{"webui":"/pages/11"}}`, secretTitle)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	repo := store.NewMemoryStore()
	if err := repo.UpsertSource(ctx, store.Source{ID: "src-title", Name: "wiki-title"}); err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	pub := &recordingPublisher{}
	summary, err := Sync(ctx, repo, pub, scanner, "src-title", Config{
		BaseURL: srv.URL,
		PAT:     "test-token",
		PageIDs: []string{"10", "11"},
	})
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if summary.SyncedPages != 1 || summary.BlockedSecret != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}

	materials, err := repo.ListActiveMaterials(ctx, nil)
	if err != nil || len(materials) != 1 {
		t.Fatalf("materials: %+v, err=%v", materials, err)
	}
	if strings.Contains(materials[0].Title, "alice@corp.example") || strings.Contains(materials[0].Title, "999") {
		t.Fatalf("raw PII leaked into material title: %q", materials[0].Title)
	}
	if !strings.Contains(materials[0].Title, "[REDACTED:EMAIL]") || !strings.Contains(materials[0].Title, "[REDACTED:PHONE]") {
		t.Fatalf("expected PII placeholders in material title, got: %q", materials[0].Title)
	}

	events, err := repo.ListEventsSince(ctx, 0, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("events: %+v, err=%v", events, err)
	}
	if strings.Contains(events[0].Summary, "alice@corp.example") || strings.Contains(events[0].Summary, "999") {
		t.Fatalf("raw PII leaked into event summary: %q", events[0].Summary)
	}

	for _, title := range pub.titles {
		if strings.Contains(title, "alice@corp.example") || strings.Contains(title, "999") {
			t.Fatalf("raw PII leaked into published title: %q", title)
		}
	}
	for _, w := range pub.writes {
		if strings.Contains(w, "alice@corp.example") || strings.Contains(w, "999") {
			t.Fatalf("raw PII leaked into published body/overview: %q", w)
		}
	}

	audits := repo.AuditEvents()
	if len(audits) != 1 || audits[0].Decision != "deny" || audits[0].FilePath != "confluence:OPS:11" {
		t.Fatalf("expected deny audit for secret title page, got %+v", audits)
	}
	if strings.Contains(audits[0].Reason, secretTitle) {
		t.Fatalf("raw secret title leaked into audit reason: %q", audits[0].Reason)
	}
}

type recordingBatchPublisher struct {
	batchCalls int
	batchRoot  string
	batchItems []openviking.BatchResource
	putCalls   int
	overviews  []string
	failBatch  error
}

func (*recordingBatchPublisher) Health(context.Context) error { return nil }

func (p *recordingBatchPublisher) PutResource(_ context.Context, uri, _, _ string, _ map[string]any) error {
	p.putCalls++
	if strings.HasSuffix(uri, ".overview.md") {
		p.overviews = append(p.overviews, uri)
	}
	return nil
}

func (p *recordingBatchPublisher) BatchPutResources(_ context.Context, rootURI string, items []openviking.BatchResource) error {
	p.batchCalls++
	p.batchRoot = rootURI
	p.batchItems = append([]openviking.BatchResource(nil), items...)
	return p.failBatch
}

func TestFetchSpacePagesPaginationContextPathAndDedup(t *testing.T) {
	ctx := context.Background()
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/confluence/rest/api/content" {
			t.Errorf("unexpected path %q (want /confluence/rest/api/content)", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("expand") != "body.view,body.storage,version,space" {
			t.Errorf("missing/unexpected expand query: %q", r.URL.RawQuery)
		}
		switch r.URL.Query().Get("start") {
		case "0":
			fmt.Fprint(w, `{
				"results":[
					{"id":"101","title":"P1","space":{"key":"ENG"},"version":{"number":1},"body":{"view":{"value":"<p>1</p>"}}},
					{"id":"102","title":"P2","space":{"key":"ENG"},"version":{"number":1},"body":{"view":{"value":"<p>2</p>"}}}
				],
				"start":0,"limit":2,"size":2,
				"_links":{"next":"/rest/api/content?spaceKey=ENG&type=page&start=2&limit=2"}
			}`)
		case "2":
			fmt.Fprint(w, `{
				"results":[
					{"id":"103","title":"P3","space":{"key":"ENG"},"version":{"number":1},"body":{"view":{"value":"<p>3</p>"}}},
					{"id":"104","title":"P4","space":{"key":"ENG"},"version":{"number":1},"body":{"view":{"value":"<p>4</p>"}}}
				],
				"start":2,"limit":2,"size":2,
				"_links":{"next":"/confluence/rest/api/content?spaceKey=ENG&type=page&start=4&limit=2&expand=body.view,body.storage,version,space"}
			}`)
		case "4":
			fmt.Fprint(w, `{
				"results":[
					{"id":"104","title":"P4","space":{"key":"ENG"},"version":{"number":1},"body":{"view":{"value":"<p>4</p>"}}},
					{"id":"105","title":"P5","space":{"key":"ENG"},"version":{"number":1},"body":{"view":{"value":"<p>5</p>"}}}
				],
				"start":4,"limit":2,"size":2,
				"_links":{}
			}`)
		default:
			t.Errorf("unexpected start param: %q", r.URL.RawQuery)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := NewClient(Config{
		BaseURL:  srv.URL + "/confluence",
		PAT:      "test-token",
		PageSize: 2,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	pages, err := client.FetchSpacePages(ctx, "ENG", 0)
	if err != nil {
		t.Fatalf("FetchSpacePages: %v", err)
	}
	if requests != 3 {
		t.Fatalf("expected 3 paginated requests, got %d", requests)
	}
	if len(pages) != 5 {
		t.Fatalf("expected 5 unique pages, got %d: %+v", len(pages), pages)
	}
	wantIDs := []string{"101", "102", "103", "104", "105"}
	for i, want := range wantIDs {
		if pages[i].ID != want {
			t.Fatalf("pages[%d].ID = %q, want %q", i, pages[i].ID, want)
		}
	}
}

func TestFetchSpacePagesRespectsMaxPagesCap(t *testing.T) {
	ctx := context.Background()
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		start := r.URL.Query().Get("start")
		switch start {
		case "0":
			fmt.Fprint(w, `{
				"results":[
					{"id":"1","title":"1","space":{"key":"DOCS"},"version":{"number":1},"body":{"view":{"value":"<p>1</p>"}}},
					{"id":"2","title":"2","space":{"key":"DOCS"},"version":{"number":1},"body":{"view":{"value":"<p>2</p>"}}},
					{"id":"3","title":"3","space":{"key":"DOCS"},"version":{"number":1},"body":{"view":{"value":"<p>3</p>"}}}
				],
				"start":0,"limit":3,"size":3,
				"_links":{"next":"/rest/api/content?spaceKey=DOCS&type=page&start=3&limit=3&expand=body.view,body.storage,version,space"}
			}`)
		case "3":
			fmt.Fprint(w, `{
				"results":[
					{"id":"4","title":"4","space":{"key":"DOCS"},"version":{"number":1},"body":{"view":{"value":"<p>4</p>"}}},
					{"id":"5","title":"5","space":{"key":"DOCS"},"version":{"number":1},"body":{"view":{"value":"<p>5</p>"}}},
					{"id":"6","title":"6","space":{"key":"DOCS"},"version":{"number":1},"body":{"view":{"value":"<p>6</p>"}}}
				],
				"start":3,"limit":3,"size":3,
				"_links":{"next":"/rest/api/content?spaceKey=DOCS&type=page&start=6&limit=3&expand=body.view,body.storage,version,space"}
			}`)
		default:
			t.Errorf("unexpected extra pagination request for start=%q", start)
			http.Error(w, "should not be requested", http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	client, err := NewClient(Config{
		BaseURL:  srv.URL,
		PAT:      "test-token",
		PageSize: 3,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	pages, err := client.FetchSpacePages(ctx, "DOCS", 5)
	if err != nil {
		t.Fatalf("FetchSpacePages: %v", err)
	}
	if requests != 2 {
		t.Fatalf("expected exactly 2 requests, got %d", requests)
	}
	if len(pages) != 5 {
		t.Fatalf("expected 5 pages (capped at MaxPages), got %d", len(pages))
	}
}

func TestFetchSpacePagesBlocksCrossOriginNextLink(t *testing.T) {
	ctx := context.Background()
	var evilHits atomic.Int32
	evilSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		evilHits.Add(1)
		t.Errorf("cross-origin host must not be contacted (Authorization=%q)", r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusOK)
	}))
	defer evilSrv.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload := map[string]any{
			"results": []map[string]any{
				{"id": "1", "title": "Safe", "space": map[string]any{"key": "SEC"}, "version": map[string]any{"number": 1}},
			},
			"_links": map[string]any{
				"next": evilSrv.URL + "/rest/api/content?spaceKey=SEC&start=1&limit=1",
			},
		}
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer srv.Close()

	for _, tc := range []struct {
		name string
		cfg  Config
	}{
		{name: "pat", cfg: Config{BaseURL: srv.URL, AuthMode: "pat", PAT: "secret-pat-value", PageSize: 1}},
		{name: "basic", cfg: Config{BaseURL: srv.URL, AuthMode: "basic", Username: "svc-user", Password: "secret-password-value", PageSize: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, err := NewClient(tc.cfg)
			if err != nil {
				t.Fatalf("NewClient: %v", err)
			}
			_, err = client.FetchSpacePages(ctx, "SEC", 0)
			if err == nil {
				t.Fatal("expected fail-closed error for cross-origin _links.next")
			}
			if !strings.Contains(strings.ToLower(err.Error()), "untrusted") {
				t.Fatalf("unexpected error: %v", err)
			}
			if evilHits.Load() != 0 {
				t.Fatalf("expected 0 hits to external host, got %d", evilHits.Load())
			}
		})
	}
}

func TestFetchSpacePagesDetectsPaginationLoop(t *testing.T) {
	ctx := context.Background()
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if requests > 5 {
			t.Fatal("pagination loop not terminated")
		}
		fmt.Fprint(w, `{
			"results":[{"id":"1","title":"Loop","space":{"key":"LOOP"},"version":{"number":1}}],
			"start":0,"limit":1,"size":1,
			"_links":{"next":"/rest/api/content?spaceKey=LOOP&type=page&start=0&limit=1&expand=body.view,body.storage,version,space"}
		}`)
	}))
	defer srv.Close()

	client, err := NewClient(Config{BaseURL: srv.URL, PageSize: 1})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	_, err = client.FetchSpacePages(ctx, "LOOP", 0)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "loop") {
		t.Fatalf("expected pagination loop error, got %v", err)
	}
	if requests > 2 {
		t.Fatalf("expected loop detected within <=2 requests, got %d", requests)
	}
}

func TestDoGetRetriesOn429RetryAfterAnd503(t *testing.T) {
	ctx := context.Background()
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		switch n {
		case 1:
			w.Header().Set("Retry-After", "0")
			http.Error(w, "rate limited", http.StatusTooManyRequests)
		case 2:
			http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
		default:
			fmt.Fprint(w, `{"id":"77","title":"Recovered","space":{"key":"OPS"},"version":{"number":2},"body":{"view":{"value":"<p>OK</p>"}}}`)
		}
	}))
	defer srv.Close()

	repo := store.NewMemoryStore()
	if err := repo.UpsertSource(ctx, store.Source{ID: "src-retry", Name: "wiki-retry"}); err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	pub := &recordingPublisher{}
	summary, err := Sync(ctx, repo, pub, scanner, "src-retry", Config{
		BaseURL:            srv.URL,
		PAT:                "test-token",
		PageIDs:            []string{"77"},
		MaxRetries:         3,
		RetryBaseBackoffMS: 1,
		RetryMaxBackoffMS:  20,
	})
	if err != nil {
		t.Fatalf("Sync failed despite recovery on attempt 3: %v", err)
	}
	if attempts.Load() != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts.Load())
	}
	if summary.SyncedPages != 1 {
		t.Fatalf("expected SyncedPages=1, got %+v", summary)
	}
	src, err := repo.GetSourceByName(ctx, "wiki-retry")
	if err != nil || src.LastError != "" {
		t.Fatalf("expected cleared LastError after recovery, got %+v err=%v", src, err)
	}

	t.Run("http-date Retry-After is honored and clamped by MaxBackoff", func(t *testing.T) {
		var dateAttempts atomic.Int32
		dateSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if dateAttempts.Add(1) == 1 {
				w.Header().Set("Retry-After", time.Now().UTC().Add(10*time.Second).Format(http.TimeFormat))
				http.Error(w, "slow down", http.StatusTooManyRequests)
				return
			}
			fmt.Fprint(w, `{"id":"78","title":"DateRetry","space":{"key":"OPS"},"version":{"number":1},"body":{"view":{"value":"<p>OK</p>"}}}`)
		}))
		defer dateSrv.Close()

		c, err := NewClient(Config{
			BaseURL:            dateSrv.URL,
			MaxRetries:         2,
			RetryBaseBackoffMS: 1,
			RetryMaxBackoffMS:  15,
		})
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		start := time.Now()
		page, err := c.FetchPage(ctx, "78")
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("FetchPage: %v", err)
		}
		if page.ID != "78" || dateAttempts.Load() != 2 {
			t.Fatalf("unexpected page=%+v attempts=%d", page, dateAttempts.Load())
		}
		if elapsed > time.Second {
			t.Fatalf("Retry-After was not clamped by MaxBackoff: elapsed=%v", elapsed)
		}
	})
}

func TestDoGetDoesNotRetryNonRetryable4xx(t *testing.T) {
	ctx := context.Background()
	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound} {
		t.Run(fmt.Sprintf("HTTP_%d", status), func(t *testing.T) {
			var attempts atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				attempts.Add(1)
				http.Error(w, "sensitive upstream body detail", status)
			}))
			defer srv.Close()

			c, err := NewClient(Config{
				BaseURL:            srv.URL,
				AuthMode:           "basic",
				Username:           "svc-account",
				Password:           "super-secret-pass",
				MaxRetries:         3,
				RetryBaseBackoffMS: 1,
				RetryMaxBackoffMS:  10,
			})
			if err != nil {
				t.Fatalf("NewClient: %v", err)
			}
			_, err = c.FetchPage(ctx, "999")
			if err == nil {
				t.Fatalf("expected error for HTTP %d", status)
			}
			if attempts.Load() != 1 {
				t.Fatalf("expected exactly 1 attempt for HTTP %d, got %d", status, attempts.Load())
			}
			wantCode := fmt.Sprintf("HTTP %d", status)
			if !strings.Contains(err.Error(), wantCode) {
				t.Fatalf("expected %q in error, got %q", wantCode, err.Error())
			}
			for _, forbidden := range []string{"super-secret-pass", "svc-account", "sensitive upstream body detail"} {
				if strings.Contains(err.Error(), forbidden) {
					t.Fatalf("error leaked %q: %q", forbidden, err.Error())
				}
			}
		})
	}
}

func TestDoGetAbortsBackoffOnContextCancel(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.Header().Set("Retry-After", "60")
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c, err := NewClient(Config{
		BaseURL:            srv.URL,
		MaxRetries:         3,
		RetryBaseBackoffMS: 5000,
		RetryMaxBackoffMS:  60000,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err = c.FetchPage(ctx, "1")
	elapsed := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context cancellation error, got %v", err)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("backoff did not abort promptly on context cancel: elapsed=%v", elapsed)
	}
	if attempts.Load() != 1 {
		t.Fatalf("expected only 1 attempt before cancel, got %d", attempts.Load())
	}
}

func TestSyncUsesSharedPublishPendingIntentsBatch(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/content/1":
			fmt.Fprint(w, `{"id":"1","title":"Doc One","space":{"key":"ENG"},"version":{"number":1},"body":{"view":{"value":"<p>One</p>"}}}`)
		case "/rest/api/content":
			fmt.Fprint(w, `{
				"results":[
					{"id":"1","title":"Doc One","space":{"key":"ENG"},"version":{"number":1},"body":{"view":{"value":"<p>One</p>"}}},
					{"id":"2","title":"Doc Two","space":{"key":"ENG"},"version":{"number":1},"body":{"view":{"value":"<p>Two</p>"}}}
				],
				"start":0,"limit":50,"size":2,"_links":{}
			}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("batch success confirms all intents and deduplicates overlapping PageIDs/SpaceKeys", func(t *testing.T) {
		repo := store.NewMemoryStore()
		if err := repo.UpsertSource(ctx, store.Source{ID: "src-b1", Name: "wiki-b1"}); err != nil {
			t.Fatal(err)
		}
		pub := &recordingBatchPublisher{}
		summary, err := Sync(ctx, repo, pub, scanner, "src-b1", Config{
			BaseURL:   srv.URL,
			PAT:       "test-token",
			PageIDs:   []string{"1"},
			SpaceKeys: []string{"ENG"},
		})
		if err != nil {
			t.Fatalf("Sync: %v", err)
		}
		if summary.SyncedPages != 2 {
			t.Fatalf("expected SyncedPages=2 (deduplicated), got %+v", summary)
		}
		if pub.batchCalls != 1 || pub.batchRoot != "viking://resources" || len(pub.batchItems) != 2 {
			t.Fatalf("unexpected batch publication: calls=%d root=%q items=%d", pub.batchCalls, pub.batchRoot, len(pub.batchItems))
		}
		if len(pub.overviews) == 0 {
			t.Fatalf("expected directory overview to be published")
		}
		remaining, err := repo.ListPendingPublicationIntents(ctx, 10)
		if err != nil || len(remaining) != 0 {
			t.Fatalf("expected 0 remaining intents, got %+v err=%v", remaining, err)
		}
	})

	t.Run("batch failure marks all intents degraded", func(t *testing.T) {
		repo := store.NewMemoryStore()
		if err := repo.UpsertSource(ctx, store.Source{ID: "src-b2", Name: "wiki-b2"}); err != nil {
			t.Fatal(err)
		}
		pub := &recordingBatchPublisher{failBatch: errors.New("openviking down")}
		_, err := Sync(ctx, repo, pub, scanner, "src-b2", Config{
			BaseURL:   srv.URL,
			PAT:       "test-token",
			SpaceKeys: []string{"ENG"},
		})
		if err == nil || !strings.Contains(err.Error(), "openviking down") {
			t.Fatalf("expected wrapped batch error, got %v", err)
		}
		remaining, err := repo.ListPendingPublicationIntents(ctx, 10)
		if err != nil || len(remaining) != 2 {
			t.Fatalf("expected 2 degraded intents, got %+v err=%v", remaining, err)
		}
		for _, it := range remaining {
			if it.Status != store.PublicationDegraded {
				t.Fatalf("expected degraded status, got %s", it.Status)
			}
		}
		src, err := repo.GetSourceByName(ctx, "wiki-b2")
		if err != nil || src.LastError != "remote publication failed" {
			t.Fatalf("unexpected source error: %+v err=%v", src, err)
		}
	})
}
