package openviking

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestObserverStatusAndSubsystems(t *testing.T) {
	var gotReqID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotReqID = r.Header.Get("X-Request-ID")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/observer/system":
			_, _ = w.Write([]byte(`{
				"status": "ok",
				"result": {
					"is_healthy": true,
					"components": {
						"models": {"is_healthy": false},
						"vikingdb": {"is_healthy": true},
						"queue": {"pending": 4, "error_count": 2, "is_healthy": true}
					}
				}
			}`))
		case "/api/v1/observer/queue":
			_, _ = w.Write([]byte(`{"status":"ok","result":{"pending":4,"error_count":2}}`))
		case "/api/v1/observer/models":
			_, _ = w.Write([]byte(`{"status":"ok","result":{"is_healthy":false}}`))
		case "/api/v1/observer/vikingdb":
			_, _ = w.Write([]byte(`{"status":"ok","result":{"is_healthy":true}}`))
		case "/api/v1/tasks":
			_, _ = w.Write([]byte(`{
				"status": "ok",
				"result": [
					{"task_id":"t-1","task_type":"reindex","status":"running","resource_id":"viking://resources/specs"},
					{"task_id":"t-2","task_type":"ingest","status":"failed","resource_id":"viking://resources/git/a.md","error":"embedding_timeout"}
				]
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "ov-secret-token")
	ctx := WithRequestID(context.Background(), "req-obs-42")

	st, err := c.Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if gotReqID != "req-obs-42" {
		t.Fatalf("expected X-Request-ID req-obs-42, got %q", gotReqID)
	}
	if st.Healthy {
		t.Fatalf("expected Healthy=false when models unhealthy, got %+v", st)
	}
	if st.ModelsOK == nil || *st.ModelsOK {
		t.Fatalf("expected ModelsOK=false, got %+v", st.ModelsOK)
	}
	if st.VikingDBOK == nil || !*st.VikingDBOK {
		t.Fatalf("expected VikingDBOK=true, got %+v", st.VikingDBOK)
	}
	if st.QueuePending != 4 || st.QueueErrors != 2 {
		t.Fatalf("unexpected queue metrics: pending=%d errors=%d", st.QueuePending, st.QueueErrors)
	}
	if !strings.Contains(st.DegradedReason, "models_unhealthy") || !strings.Contains(st.DegradedReason, "queue_errors=2") {
		t.Fatalf("unexpected degraded reason: %q", st.DegradedReason)
	}

	if q, err := c.QueueStatus(ctx); err != nil || q["pending"] != float64(4) {
		t.Fatalf("QueueStatus failed: q=%#v err=%v", q, err)
	}
	if m, err := c.ModelsStatus(ctx); err != nil || m["is_healthy"] != false {
		t.Fatalf("ModelsStatus failed: m=%#v err=%v", m, err)
	}
	if db, err := c.VikingDBStatus(ctx); err != nil || db["is_healthy"] != true {
		t.Fatalf("VikingDBStatus failed: db=%#v err=%v", db, err)
	}

	tasks, err := c.ListTasks(ctx, TaskFilter{Limit: 1})
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(tasks) != 1 || tasks[0].TaskID != "t-1" || tasks[0].Status != "running" {
		t.Fatalf("unexpected tasks: %#v", tasks)
	}
}

func TestConsistencyAndReindexURIValidationAndPathBusyRetry(t *testing.T) {
	var hitCount atomic.Int32
	var reindexAttempts atomic.Int32
	var gotReindexBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitCount.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "consistency"):
			_, _ = w.Write([]byte(`{"status":"ok","result":{"consistent":false,"issues":["missing_vec_1","orphan_2"],"summary":"drift_detected"}}`))
		case strings.Contains(r.URL.Path, "reindex"):
			attempt := reindexAttempts.Add(1)
			if attempt == 1 {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"status":"error","error":{"code":"path_busy","message":"locked by secret-token-value"}}`))
				return
			}
			_ = json.NewDecoder(r.Body).Decode(&gotReindexBody)
			_, _ = w.Write([]byte(`{"status":"ok","result":{"task_id":"reidx-77","status":"queued"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClientWithConfig(ClientConfig{
		BaseURL:        srv.URL,
		APIKey:         "super-secret-api-key",
		RetryBaseDelay: 5 * time.Millisecond,
	})

	// Недопустимые URI должны отклоняться до отправки HTTP-запроса.
	for _, bad := range []string{"viking://agent/skills", "viking://resources/../secret", "viking://resources/%2e%2e/x", "http://example.com"} {
		if _, err := c.CheckConsistency(context.Background(), bad); !errors.Is(err, ErrInvalidURI) {
			t.Fatalf("CheckConsistency(%q) expected ErrInvalidURI, got %v", bad, err)
		}
		if _, err := c.Reindex(context.Background(), bad, ReindexOptions{}); !errors.Is(err, ErrInvalidURI) {
			t.Fatalf("Reindex(%q) expected ErrInvalidURI, got %v", bad, err)
		}
	}
	if hitCount.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls for invalid URIs, got %d", hitCount.Load())
	}

	// Недопустимый режим переиндексации.
	if _, err := c.Reindex(context.Background(), "viking://resources", ReindexOptions{Mode: "drop_all"}); err == nil {
		t.Fatal("expected error for unsupported reindex mode")
	}

	// Валидная проверка консистентности корня и поддерева.
	rep, err := c.CheckConsistency(context.Background(), "viking://resources")
	if err != nil {
		t.Fatalf("CheckConsistency root: %v", err)
	}
	if rep.URI != "viking://resources" || rep.Consistent || rep.IssueCount != 2 || rep.Summary != "drift_detected" {
		t.Fatalf("unexpected consistency report: %+v", rep)
	}

	// Reindex с ретраем после 409 path_busy.
	rec := true
	res, err := c.Reindex(context.Background(), "viking://resources/specs", ReindexOptions{
		Mode:      "incremental",
		Force:     true,
		Recursive: &rec,
		Wait:      false,
	})
	if err != nil {
		t.Fatalf("Reindex: %v", err)
	}
	if reindexAttempts.Load() != 2 {
		t.Fatalf("expected 2 attempts after path_busy, got %d", reindexAttempts.Load())
	}
	if res.URI != "viking://resources/specs" || res.TaskID != "reidx-77" || res.Status != "queued" || !res.Queued {
		t.Fatalf("unexpected reindex result: %+v", res)
	}
	if gotReindexBody["uri"] != "viking://resources/specs" || gotReindexBody["force"] != true {
		t.Fatalf("unexpected reindex body: %#v", gotReindexBody)
	}
}

func TestObserverCircuitBreakerAndSanitizedError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"status":"error","error":{"code":"upstream_down","message":"Bearer super-secret-key failed"}}`))
	}))
	defer srv.Close()

	c := NewClientWithConfig(ClientConfig{
		BaseURL:          srv.URL,
		APIKey:           "super-secret-key",
		BreakerThreshold: 2,
		BreakerCooldown:  time.Minute,
	})

	for i := 0; i < 2; i++ {
		_, err := c.Status(context.Background())
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("attempt %d: expected ErrUnavailable, got %v", i+1, err)
		}
		if strings.Contains(err.Error(), "super-secret-key") {
			t.Fatalf("error leaked secret: %v", err)
		}
	}

	// Третий вызов должен мгновенно завершиться с разомкнутым circuit breaker.
	_, err := c.Status(context.Background())
	if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "circuit open") {
		t.Fatalf("expected circuit open error, got %v", err)
	}
}

func TestObserverEdgeCasesSanitizationAndParsing(t *testing.T) {
	longURI := "viking://resources/git/very-long-service-repository-name/openspec/specs/team-context-hub/spec.md"
	if got := sanitizeResourceDisplay(longURI); got != longURI {
		t.Fatalf("expected long URI preserved, got %q", got)
	}
	if got := sanitizeSafeCode("Bearer sk-secret-12345 failed", "task_error"); got != "task_error" {
		t.Fatalf("expected free-form secret message redacted to task_error, got %q", got)
	}

	// Top-level status="ok" must NOT infer ModelsOK/VikingDBOK when component maps are absent.
	stMinimal := parseObserverStatus(map[string]any{"status": "ok"})
	if stMinimal.ModelsOK != nil || stMinimal.VikingDBOK != nil || !stMinimal.Healthy {
		t.Fatalf("unexpected minimal status: %+v", stMinimal)
	}

	// Split vlm (healthy) + embedding (unhealthy), pending=0 with size=100 must report pending=0.
	stSplit := parseObserverStatus(map[string]any{
		"is_healthy": true,
		"components": map[string]any{
			"vlm":       map[string]any{"is_healthy": true},
			"embedding": map[string]any{"is_healthy": false},
			"queue":     map[string]any{"pending": float64(0), "size": float64(100), "error_count": float64(0)},
		},
	})
	if stSplit.Healthy || stSplit.ModelsOK == nil || *stSplit.ModelsOK || stSplit.QueuePending != 0 {
		t.Fatalf("unexpected split status: %+v", stSplit)
	}

	// missing_count + orphan_count summed accurately.
	rep := parseConsistencyReport("viking://resources", map[string]any{
		"missing_count": float64(2),
		"orphan_count":  float64(3),
	})
	if rep.Consistent || rep.IssueCount != 5 {
		t.Fatalf("expected IssueCount=5, got %+v", rep)
	}

	// Wait: true (defaultQueued=false) with terminal status="done" must stay Queued=false.
	reidx := parseReindexResult("viking://resources", map[string]any{"task_id": "t-9", "status": "done"}, false)
	if reidx.Queued {
		t.Fatalf("expected Queued=false for Wait:true done task, got %+v", reidx)
	}

	// Double-encoded traversal must be rejected.
	if _, err := validateConsistencyURI("viking://resources/%252e%252e/secret"); !errors.Is(err, ErrInvalidURI) {
		t.Fatalf("expected ErrInvalidURI for double-encoded traversal, got %v", err)
	}

	// Extended consistency categories: fs_only + vector_only -> IssueCount=3, Breakdown & Summary populated.
	repExt := parseConsistencyReport("viking://resources", map[string]any{
		"consistent":  false,
		"fs_only":     []any{"a.md", "b.md"},
		"vector_only": []any{"c.md"},
	})
	if repExt.Consistent || repExt.IssueCount != 3 || repExt.Breakdown["fs_only"] != 2 || repExt.Breakdown["vector_only"] != 1 || repExt.Summary != "fs_only=2,vector_only=1" {
		t.Fatalf("unexpected extended consistency report: %+v", repExt)
	}

	// Nested details map + inconsistent_no_details fallback.
	repDetails := parseConsistencyReport("viking://resources", map[string]any{
		"consistent": false,
		"details": map[string]any{
			"missing_in_vector": []any{"x.md"},
			"drifted_count":     float64(2),
		},
	})
	if repDetails.Consistent || repDetails.IssueCount != 3 || repDetails.Breakdown["drifted"] != 2 || repDetails.Breakdown["missing_in_vector"] != 1 {
		t.Fatalf("unexpected details consistency report: %+v", repDetails)
	}

	repNoDetails := parseConsistencyReport("viking://resources", map[string]any{"consistent": false})
	if repNoDetails.Consistent || repNoDetails.IssueCount != 0 || repNoDetails.Summary != "inconsistent_no_details" {
		t.Fatalf("expected inconsistent_no_details summary, got %+v", repNoDetails)
	}
}
