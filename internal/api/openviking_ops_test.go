package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type fakeObserverOV struct {
	statusResp      *openviking.ObserverStatus
	statusErr       error
	tasks           []openviking.TaskSummary
	consistencyResp *openviking.ConsistencyReport
	consistencyErr  error
	consistencyHits int
	reindexResp     *openviking.ReindexResult
	reindexErr      error
	reindexHits     int
	lastReindexSys  bool
	lastReindexURI  string
}

func (f *fakeObserverOV) Health(context.Context) error { return nil }
func (f *fakeObserverOV) PutResource(context.Context, string, string, string, map[string]any) error {
	return nil
}
func (f *fakeObserverOV) Status(context.Context) (*openviking.ObserverStatus, error) {
	if f.statusErr != nil {
		return nil, f.statusErr
	}
	return f.statusResp, nil
}
func (f *fakeObserverOV) QueueStatus(context.Context) (map[string]any, error) {
	return map[string]any{}, nil
}
func (f *fakeObserverOV) ModelsStatus(context.Context) (map[string]any, error) {
	return map[string]any{}, nil
}
func (f *fakeObserverOV) VikingDBStatus(context.Context) (map[string]any, error) {
	return map[string]any{}, nil
}
func (f *fakeObserverOV) ListTasks(context.Context, openviking.TaskFilter) ([]openviking.TaskSummary, error) {
	return f.tasks, nil
}
func (f *fakeObserverOV) CheckConsistency(_ context.Context, uri string) (*openviking.ConsistencyReport, error) {
	f.consistencyHits++
	if f.consistencyErr != nil {
		return nil, f.consistencyErr
	}
	rep := *f.consistencyResp
	rep.URI = uri
	return &rep, nil
}
func (f *fakeObserverOV) Reindex(ctx context.Context, uri string, _ openviking.ReindexOptions) (*openviking.ReindexResult, error) {
	f.reindexHits++
	f.lastReindexURI = uri
	if id, ok := openviking.ActorIdentityFromContext(ctx); ok && id.SystemPublisher {
		f.lastReindexSys = true
	}
	if f.reindexErr != nil {
		return nil, f.reindexErr
	}
	res := *f.reindexResp
	res.URI = uri
	return &res, nil
}

func TestOpenVikingOpsStatusConsistencyAndReindexRBAC(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("tok-admin"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "member-1", Name: "Member", Role: contracts.RoleMember, TokenHash: store.HashToken("tok-member"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "viewer-1", Name: "Viewer", Role: contracts.RoleViewer, TokenHash: store.HashToken("tok-viewer"), Active: true})

	modelsOK := true
	dbOK := true
	ov := &fakeObserverOV{
		statusResp: &openviking.ObserverStatus{
			Healthy:      true,
			ModelsOK:     &modelsOK,
			VikingDBOK:   &dbOK,
			QueuePending: 1,
			QueueErrors:  0,
		},
		tasks: []openviking.TaskSummary{
			{TaskID: "t1", TaskType: "ingest", Status: "completed"},
			{TaskID: "t2", TaskType: "reindex", Status: "running"},
			{TaskID: "t3", TaskType: "ingest", Status: "queued"},
		},
		consistencyResp: &openviking.ConsistencyReport{
			Consistent: false,
			IssueCount: 3,
			Summary:    "missing_vectors",
		},
		reindexResp: &openviking.ReindexResult{
			TaskID: "reidx-9",
			Status: "queued",
			Queued: true,
		},
	}

	h, _ := NewRouter(Dependencies{Repo: repo, OV: ov})

	// 1. GET /api/v1/openviking/status доступен viewer и ограничивает число задач.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/openviking/status?include_tasks=true&task_limit=2", nil)
	req.Header.Set("Authorization", "Bearer tok-viewer")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var stBody OpenVikingStatusBody
	if err := json.Unmarshal(rec.Body.Bytes(), &stBody); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if !stBody.Configured || !stBody.ObserverSupported || !stBody.Healthy || len(stBody.RecentTasks) != 2 {
		t.Fatalf("unexpected status body: %+v", stBody)
	}

	// 2. Деградация OpenViking возвращает 200 OK с healthy=false и санитизированной причиной.
	ov.statusErr = openviking.ErrUnavailable
	reqDeg := httptest.NewRequest(http.MethodGet, "/api/v1/openviking/status", nil)
	reqDeg.Header.Set("Authorization", "Bearer tok-member")
	recDeg := httptest.NewRecorder()
	h.ServeHTTP(recDeg, reqDeg)
	if recDeg.Code != http.StatusOK {
		t.Fatalf("degraded status expected 200, got %d", recDeg.Code)
	}
	var degBody OpenVikingStatusBody
	_ = json.Unmarshal(recDeg.Body.Bytes(), &degBody)
	if degBody.Healthy || degBody.DegradedReason != "openviking_unavailable" {
		t.Fatalf("unexpected degraded body: %+v", degBody)
	}
	ov.statusErr = nil

	// 3. GET /api/v1/openviking/consistency: валидный URI -> 200, traversal -> 400 без вызова OV.
	reqCons := httptest.NewRequest(http.MethodGet, "/api/v1/openviking/consistency?uri=viking://resources/specs", nil)
	reqCons.Header.Set("Authorization", "Bearer tok-member")
	recCons := httptest.NewRecorder()
	h.ServeHTTP(recCons, reqCons)
	if recCons.Code != http.StatusOK {
		t.Fatalf("consistency expected 200, got %d: %s", recCons.Code, recCons.Body.String())
	}
	var consRep openviking.ConsistencyReport
	_ = json.Unmarshal(recCons.Body.Bytes(), &consRep)
	if consRep.Consistent || consRep.IssueCount != 3 || consRep.URI != "viking://resources/specs" {
		t.Fatalf("unexpected consistency report: %+v", consRep)
	}

	hitsBeforeBad := ov.consistencyHits
	reqBad := httptest.NewRequest(http.MethodGet, "/api/v1/openviking/consistency?uri=viking://agent/../etc", nil)
	reqBad.Header.Set("Authorization", "Bearer tok-member")
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("invalid URI expected 400, got %d: %s", recBad.Code, recBad.Body.String())
	}
	if ov.consistencyHits != hitsBeforeBad {
		t.Fatalf("expected no OpenViking call for invalid URI")
	}

	// 4. POST /api/v1/openviking/reindex: member -> 403, admin -> 200 + WithSystemPublisher + audit event.
	bodyBytes := []byte(`{"uri":"viking://resources/specs","mode":"incremental","force":true}`)
	reqMem := httptest.NewRequest(http.MethodPost, "/api/v1/openviking/reindex", bytes.NewReader(bodyBytes))
	reqMem.Header.Set("Authorization", "Bearer tok-member")
	reqMem.Header.Set("Content-Type", "application/json")
	recMem := httptest.NewRecorder()
	h.ServeHTTP(recMem, reqMem)
	if recMem.Code != http.StatusForbidden {
		t.Fatalf("member reindex expected 403, got %d: %s", recMem.Code, recMem.Body.String())
	}
	if ov.reindexHits != 0 {
		t.Fatalf("member must not trigger OpenViking reindex")
	}

	// 4b. Agent executor with admin token MUST still be blocked (403) on /reindex.
	reqAgentAdm := httptest.NewRequest(http.MethodPost, "/api/v1/openviking/reindex", bytes.NewReader(bodyBytes))
	reqAgentAdm.Header.Set("Authorization", "Bearer tok-admin")
	reqAgentAdm.Header.Set(HeaderExecutorKind, contracts.ExecutorAgent)
	reqAgentAdm.Header.Set("Content-Type", "application/json")
	recAgentAdm := httptest.NewRecorder()
	h.ServeHTTP(recAgentAdm, reqAgentAdm)
	if recAgentAdm.Code != http.StatusForbidden {
		t.Fatalf("agent executor reindex expected 403, got %d: %s", recAgentAdm.Code, recAgentAdm.Body.String())
	}
	if ov.reindexHits != 0 {
		t.Fatalf("agent executor must not trigger OpenViking reindex")
	}

	reqAdm := httptest.NewRequest(http.MethodPost, "/api/v1/openviking/reindex", bytes.NewReader(bodyBytes))
	reqAdm.Header.Set("Authorization", "Bearer tok-admin")
	reqAdm.Header.Set("Content-Type", "application/json")
	recAdm := httptest.NewRecorder()
	h.ServeHTTP(recAdm, reqAdm)
	if recAdm.Code != http.StatusOK {
		t.Fatalf("admin reindex expected 200, got %d: %s", recAdm.Code, recAdm.Body.String())
	}
	if ov.reindexHits != 1 || !ov.lastReindexSys || ov.lastReindexURI != "viking://resources/specs" {
		t.Fatalf("expected system publisher reindex call, hits=%d sys=%v uri=%q", ov.reindexHits, ov.lastReindexSys, ov.lastReindexURI)
	}

	events, err := repo.ListAuditEvents(ctx, store.AuditFilter{Limit: 10})
	if err != nil {
		t.Fatalf("ListAuditEvents: %v", err)
	}
	foundAudit := false
	for _, ev := range events {
		if ev.HookEvent == "openviking.reindex" && ev.ActorID == "admin-1" && ev.Audience == store.AudienceTeam && strings.Contains(ev.Reason, "uri=viking://resources/specs") {
			foundAudit = true
			break
		}
	}
	if !foundAudit {
		t.Fatalf("expected openviking.reindex audit event, got %#v", events)
	}
}
