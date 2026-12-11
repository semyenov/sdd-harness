package api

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

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/service"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type stubContinuityOV struct {
	failNext atomic.Bool
	putCalls atomic.Int32
}

func (s *stubContinuityOV) Health(context.Context) error { return nil }
func (s *stubContinuityOV) PutResource(_ context.Context, _, _, _ string, _ map[string]any) error {
	s.putCalls.Add(1)
	if s.failNext.Load() {
		return errors.New("openviking temporary outage")
	}
	return nil
}

func TestTaskContinuityAndSyncIndexRoutes_IdempotentRetryAndRBAC(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	memberToken := "tok-member-continuity"
	viewerToken := "tok-viewer-continuity"
	for _, a := range []store.Actor{
		{ID: "dev-1", Name: "Dev One", Role: contracts.RoleMember, TokenHash: store.HashToken(memberToken), Active: true},
		{ID: "viewer-1", Name: "Viewer One", Role: contracts.RoleViewer, TokenHash: store.HashToken(viewerToken), Active: true},
	} {
		if err := repo.UpsertActor(ctx, a); err != nil {
			t.Fatalf("UpsertActor: %v", err)
		}
	}

	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:        "acme/payments",
		ProjectID:     "acme",
		RepoSlug:      "payments",
		DefaultBranch: "main",
		Kind:          "service",
		Stack:         "go",
	}); err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}

	specURI := "viking://resources/git/acme/payments/openspec/specs/payments-api/spec.md"
	ingest, err := repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "sync:acme/payments:rev1",
		Material: store.UpsertMaterialInput{
			SourceID:      "src-payments",
			ExternalKey:   "git:acme/payments:openspec/specs/payments-api/spec.md",
			Zone:          contracts.ZoneConfirmed,
			VikingURI:     specURI,
			Title:         "Payments API",
			BodyText:      "# Payments API\nSpec body for indexing.\n",
			SourceVersion: "rev1",
		},
		SpecRepoName: "acme/payments",
		SpecSlug:     "payments-api",
		SpecTitle:    "Payments API",
		EventKind:    contracts.EventSpecUpdated,
		EventSummary: "published",
	})
	if err != nil {
		t.Fatalf("CommitSourceVersion: %v", err)
	}

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey:      "acme",
		PrimaryRepoID:   "acme/payments",
		TicketKey:       "SDD-142",
		Title:           "Payments API completion",
		Status:          contracts.TaskStatusDone,
		Phase:           contracts.PhaseReview,
		AssigneeActorID: "dev-1",
		CreatedBy:       "dev-1",
		SpecID:          ingest.Spec.ID,
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := repo.SetTaskRepositories(ctx, task.ID, []store.TaskRepositoryLink{{TaskID: task.ID, RepoID: "acme/payments", Role: "primary"}}); err != nil {
		t.Fatalf("SetTaskRepositories: %v", err)
	}
	if _, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    store.TaskMessageAuthorAgent,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindStatusNote,
		BodyMarkdown: contracts.FormatExecutionReportMarkdown(contracts.ExecutionReport{
			CommitSHA:    "cafe12345678",
			Summary:      "Implemented Payments API",
			ChecksPassed: []string{"go test -race ./..."},
		}),
	}, nil); err != nil {
		t.Fatalf("PostTaskMessage: %v", err)
	}

	ov := &stubContinuityOV{}
	ov.failNext.Store(true)
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}

	router, _ := NewRouter(Dependencies{
		Repo:    repo,
		OV:      ov,
		Scanner: scanner,
	})

	// 1. Unauthenticated GET returns 401.
	reqUnauth := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/"+task.ID+"/continuity", nil)
	recUnauth := httptest.NewRecorder()
	router.ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", recUnauth.Code)
	}

	// 2. Authenticated GET by ticket key returns 200 with 2 confirmed facts + queued search_index.
	reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/SDD-142/continuity", nil)
	reqGet.Header.Set("Authorization", "Bearer "+memberToken)
	recGet := httptest.NewRecorder()
	router.ServeHTTP(recGet, reqGet)
	if recGet.Code != http.StatusOK {
		t.Fatalf("expected 200 GET continuity, got %d: %s", recGet.Code, recGet.Body.String())
	}
	var gotSummary service.TaskContinuitySummary
	if err := json.Unmarshal(recGet.Body.Bytes(), &gotSummary); err != nil {
		t.Fatalf("decode continuity: %v", err)
	}
	if gotSummary.CompletionFacts.AcceptanceStatus != "accepted" {
		t.Fatalf("expected acceptance_status=accepted, got %q", gotSummary.CompletionFacts.AcceptanceStatus)
	}
	if gotSummary.CompletionFacts.GitCommit.Status != service.FactStatusConfirmed ||
		gotSummary.CompletionFacts.HubSpecPublication.Status != service.FactStatusConfirmed ||
		gotSummary.CompletionFacts.SearchIndex.Status != service.FactStatusQueued {
		t.Fatalf("unexpected initial completion facts: %+v", gotSummary.CompletionFacts)
	}

	// 3. Viewer cannot trigger sync-index (403).
	reqViewer := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/"+task.ID+"/sync-index", nil)
	reqViewer.Header.Set("Authorization", "Bearer "+viewerToken)
	recViewer := httptest.NewRecorder()
	router.ServeHTTP(recViewer, reqViewer)
	if recViewer.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer sync-index, got %d", recViewer.Code)
	}

	// 4. First retry while OpenViking is down -> search_index becomes failed; task commit & close report untouched.
	reqRetry1 := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/"+task.ID+"/sync-index", nil)
	reqRetry1.Header.Set("Authorization", "Bearer "+memberToken)
	recRetry1 := httptest.NewRecorder()
	router.ServeHTTP(recRetry1, reqRetry1)
	if recRetry1.Code != http.StatusOK {
		t.Fatalf("expected 200 on first retry, got %d: %s", recRetry1.Code, recRetry1.Body.String())
	}
	var retry1 taskSyncIndexBody
	if err := json.Unmarshal(recRetry1.Body.Bytes(), &retry1); err != nil {
		t.Fatalf("decode retry1: %v", err)
	}
	if retry1.RetryError == "" || retry1.Continuity.CompletionFacts.SearchIndex.Status != service.FactStatusFailed {
		t.Fatalf("expected failed search_index during outage, got %+v", retry1)
	}

	// 5. OpenViking recovers; call retry twice from fresh requests -> confirms once, second call is idempotent no-op.
	ov.failNext.Store(false)
	for i := range 2 {
		reqRetry := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/"+task.ID+"/sync-index", nil)
		reqRetry.Header.Set("Authorization", "Bearer "+memberToken)
		recRetry := httptest.NewRecorder()
		router.ServeHTTP(recRetry, reqRetry)
		if recRetry.Code != http.StatusOK {
			t.Fatalf("retry #%d failed with %d: %s", i+2, recRetry.Code, recRetry.Body.String())
		}
		var out taskSyncIndexBody
		if err := json.Unmarshal(recRetry.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode retry #%d: %v", i+2, err)
		}
		if out.Continuity.CompletionFacts.SearchIndex.Status != service.FactStatusConfirmed {
			t.Fatalf("retry #%d expected confirmed search_index, got %+v", i+2, out.Continuity.CompletionFacts.SearchIndex)
		}
		if i == 1 && !out.AlreadyIndexed {
			t.Fatalf("expected second retry after confirmation to report already_indexed=true")
		}
	}

	// Verify idempotency invariant (0e838558): still exactly 1 execution report message and 1 final commit.
	msgs, err := repo.ListTaskMessages(ctx, store.TaskMessageFilter{TaskID: task.ID, Limit: 50})
	if err != nil {
		t.Fatalf("ListTaskMessages: %v", err)
	}
	reportCount := 0
	for _, m := range msgs {
		if strings.Contains(m.BodyMarkdown, "### Execution Report") {
			reportCount++
		}
	}
	if reportCount != 1 {
		t.Fatalf("expected exactly 1 execution report after repeated sync retries, got %d", reportCount)
	}
	refreshedTask, err := repo.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if refreshedTask.Revision != task.Revision {
		t.Fatalf("expected task revision unchanged (%d), got %d", task.Revision, refreshedTask.Revision)
	}
}

func TestTaskSyncIndexRoute_FailClosedWithoutScanner(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	memberToken := "tok-member-noscanner"
	if err := repo.UpsertActor(ctx, store.Actor{
		ID: "dev-1", Name: "Dev One", Role: contracts.RoleMember, TokenHash: store.HashToken(memberToken), Active: true,
	}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}
	ingest, err := repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "sync:noscanner:rev1",
		Material: store.UpsertMaterialInput{
			SourceID:      "src-local",
			ExternalKey:   "git:acme/core:openspec/specs/core/spec.md",
			Zone:          contracts.ZoneConfirmed,
			VikingURI:     "viking://resources/git/acme/core/openspec/specs/core/spec.md",
			Title:         "Core Spec",
			BodyText:      "# Core\n",
			SourceVersion: "rev1",
		},
		SpecRepoName: "acme/core",
		SpecSlug:     "core",
		SpecTitle:    "Core Spec",
		EventKind:    contracts.EventSpecUpdated,
		EventSummary: "published",
	})
	if err != nil {
		t.Fatalf("CommitSourceVersion: %v", err)
	}
	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		TicketKey: "SDD-143",
		Title:     "Scanner check",
		Status:    contracts.TaskStatusDone,
		Phase:     contracts.PhaseReview,
		CreatedBy: "dev-1",
		SpecID:    ingest.Spec.ID,
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	router, _ := NewRouter(Dependencies{
		Repo:    repo,
		OV:      &stubContinuityOV{},
		Scanner: nil, // fail-closed!
	})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/"+task.ID+"/sync-index", nil)
	req.Header.Set("Authorization", "Bearer "+memberToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 fail-closed when scanner is nil, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestWave4SSR_ADRTraceabilityContinuityAndCompletionFacts(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	memberToken := "tok-member-ssr"
	viewerToken := "tok-viewer-ssr"
	for _, a := range []store.Actor{
		{ID: "dev-1", Name: "Dev One", Role: contracts.RoleMember, TokenHash: store.HashToken(memberToken), Active: true},
		{ID: "viewer-1", Name: "Viewer One", Role: contracts.RoleViewer, TokenHash: store.HashToken(viewerToken), Active: true},
		{ID: "reviewer-1", Name: "Reviewer One", Role: contracts.RoleAdmin, TokenHash: store.HashToken("tok-rev-ssr"), Active: true},
	} {
		if err := repo.UpsertActor(ctx, a); err != nil {
			t.Fatalf("UpsertActor: %v", err)
		}
	}

	archJSON, err := json.Marshal(archManifestDTO{
		Containers: []archContainerDTO{{ID: "payments-api", Kind: "service"}},
		Components: []archComponentDTO{{ID: "api", ContainerID: "payments-api", Specs: []string{"payments-contract"}}},
	})
	if err != nil {
		t.Fatalf("marshal archJSON: %v", err)
	}
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:           "acme/payments",
		ProjectID:        "acme",
		RepoSlug:         "payments",
		DefaultBranch:    "main",
		Kind:             "service",
		Stack:            "go",
		ArchitectureJSON: archJSON,
	}); err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}

	ingest, err := repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "sync:ssr:rev1",
		Material: store.UpsertMaterialInput{
			SourceID:      "src-pay",
			ExternalKey:   "git:acme/payments:openspec/specs/payments-contract/spec.md",
			Zone:          contracts.ZoneConfirmed,
			VikingURI:     "viking://resources/git/acme/payments/openspec/specs/payments-contract/spec.md",
			Title:         "Payments Contract",
			BodyText:      "# Payments Contract\n\n## Requirements\n\nSafe spec body.\n",
			SourceVersion: "rev1",
		},
		SpecRepoName: "acme/payments",
		SpecSlug:     "payments-contract",
		SpecTitle:    "Payments Contract",
		EventKind:    contracts.EventSpecUpdated,
		EventSummary: "published",
	})
	if err != nil {
		t.Fatalf("CommitSourceVersion: %v", err)
	}

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey:      "acme",
		PrimaryRepoID:   "acme/payments",
		TicketKey:       "SDD-90",
		Title:           "Payments ADR & Continuity",
		Status:          contracts.TaskStatusDone,
		Phase:           contracts.PhaseReview,
		AssigneeActorID: "dev-1",
		CreatedBy:       "dev-1",
		SpecID:          ingest.Spec.ID,
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := repo.SetTaskRepositories(ctx, task.ID, []store.TaskRepositoryLink{{TaskID: task.ID, RepoID: "acme/payments", Role: "primary"}}); err != nil {
		t.Fatalf("SetTaskRepositories: %v", err)
	}
	if _, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    store.TaskMessageAuthorAgent,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindStatusNote,
		BodyMarkdown: contracts.FormatExecutionReportMarkdown(contracts.ExecutionReport{
			CommitSHA: "fedcba987654",
			Summary:   "Completed payments contract",
		}),
	}, nil); err != nil {
		t.Fatalf("PostTaskMessage: %v", err)
	}

	adrNum := 12
	adr, _, err := repo.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "acme",
		Scope:      contracts.ADRScopeService,
		RepoName:   "acme/payments",
		SourcePath: "docs/adr/0012-payments.md",
		ADRNumber:  &adrNum,
		TicketKey:  "SDD-90",
		Title:      "Use deterministic contract pins",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "# ADR-12: Use deterministic contract pins\n\nDecision details.\n",
		AffectsC4: []string{
			"repo:acme/payments",
			"c2:acme/payments:payments-api",
			"c3:acme/payments:api",
			"spec:acme/payments:payments-contract",
			"unknown-ref",
		},
	})
	if err != nil {
		t.Fatalf("UpsertADR: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:    repo,
		OV:      &stubContinuityOV{},
		Scanner: scanner,
	})

	// Create cookie sessions for member and viewer to verify CSRF retry button RBAC.
	memberCookie := createTestWebSessionCookie(t, repo, "dev-1")
	viewerCookie := createTestWebSessionCookie(t, repo, "viewer-1")

	// 1. /adrs/{id} redirects to canonical hierarchical ADR URL which renders clickable ticket_key and 4 resolved affects_c4 links, leaving unknown-ref unlinked.
	reqADR := httptest.NewRequest(http.MethodGet, "/adrs/"+adr.ID, nil)
	reqADR.AddCookie(memberCookie)
	recADR := httptest.NewRecorder()
	router.ServeHTTP(recADR, reqADR)
	if recADR.Code == http.StatusFound {
		loc := recADR.Header().Get("Location")
		if loc == "" {
			t.Fatalf("GET /adrs/%s returned 302 with empty Location", adr.ID)
		}
		reqCanonADR := httptest.NewRequest(http.MethodGet, loc, nil)
		reqCanonADR.AddCookie(memberCookie)
		recADR = httptest.NewRecorder()
		router.ServeHTTP(recADR, reqCanonADR)
	}
	if recADR.Code != http.StatusOK {
		t.Fatalf("GET /adrs/%s status=%d", adr.ID, recADR.Code)
	}
	adrHTML := recADR.Body.String()
	for _, want := range []string{
		`href="/acme/tasks/SDD-90"`,
		`href="/acme/payments/architecture"`,
		`href="/acme/payments/architecture?container=payments-api&amp;view=c3#c3-components"`,
		`href="/acme/payments/specs/payments-contract"`,
		"unknown-ref",
	} {
		if !strings.Contains(adrHTML, want) {
			t.Fatalf("/adrs/%s missing expected snippet %q", adr.ID, want)
		}
	}
	if strings.Contains(adrHTML, `style="`) {
		t.Fatalf("/adrs/%s must not contain inline style attribute", adr.ID)
	}

	// 2. /acme/tasks/SDD-90 renders continuity summary, 3 completion facts, relevant ADR, and retry button (member only).
	reqTask := httptest.NewRequest(http.MethodGet, "/acme/tasks/SDD-90", nil)
	reqTask.AddCookie(memberCookie)
	recTask := httptest.NewRecorder()
	router.ServeHTTP(recTask, reqTask)
	if recTask.Code != http.StatusOK {
		t.Fatalf("GET /acme/tasks/SDD-90 status=%d", recTask.Code)
	}
	taskHTML := recTask.Body.String()
	for _, want := range []string{
		`data-task-continuity="true"`,
		`data-completion-facts="true"`,
		`data-completion-fact="git_commit"`,
		`data-completion-fact="hub_spec_publication"`,
		`data-completion-fact="search_index"`,
		`data-retry-sync-form="true"`,
		`data-task-adrs="true"`,
		`/adrs/` + adr.ID,
		"fedcba987654",
	} {
		if !strings.Contains(taskHTML, want) {
			t.Fatalf("/acme/tasks/SDD-90 missing expected snippet %q", want)
		}
	}
	if strings.Contains(taskHTML, `style="`) {
		t.Fatalf("/acme/tasks/SDD-90 must not contain inline style attribute")
	}

	// Viewer must NOT see retry form on task page.
	reqTaskViewer := httptest.NewRequest(http.MethodGet, "/acme/tasks/SDD-90", nil)
	reqTaskViewer.AddCookie(viewerCookie)
	recTaskViewer := httptest.NewRecorder()
	router.ServeHTTP(recTaskViewer, reqTaskViewer)
	if recTaskViewer.Code != http.StatusOK {
		t.Fatalf("GET /acme/tasks/SDD-90 (viewer) status=%d", recTaskViewer.Code)
	}
	if strings.Contains(recTaskViewer.Body.String(), `data-retry-sync-form="true"`) {
		t.Fatalf("viewer must not see retry sync form")
	}

	// 3. /acme/payments/specs/payments-contract renders linked ADR.
	reqSpec := httptest.NewRequest(http.MethodGet, "/acme/payments/specs/payments-contract", nil)
	reqSpec.AddCookie(memberCookie)
	recSpec := httptest.NewRecorder()
	router.ServeHTTP(recSpec, reqSpec)
	if recSpec.Code != http.StatusOK {
		t.Fatalf("GET spec detail status=%d", recSpec.Code)
	}
	specHTML := recSpec.Body.String()
	if !strings.Contains(specHTML, `data-spec-adrs="true"`) || !strings.Contains(specHTML, `/adrs/`+adr.ID) {
		t.Fatalf("spec detail page missing linked ADR %s", adr.ID)
	}
	if strings.Contains(specHTML, `style="`) {
		t.Fatalf("spec detail page must not contain inline style attribute")
	}

	// 4. /acme/payments/architecture renders linked ADR on repo, C3 component, and section.
	reqArch := httptest.NewRequest(http.MethodGet, "/acme/payments/architecture?view=c3", nil)
	reqArch.AddCookie(memberCookie)
	recArch := httptest.NewRecorder()
	router.ServeHTTP(recArch, reqArch)
	if recArch.Code != http.StatusOK {
		t.Fatalf("GET architecture status=%d", recArch.Code)
	}
	archHTML := recArch.Body.String()
	for _, want := range []string{`data-arch-adrs="true"`, `data-c3-adrs="true"`, `data-repo-adrs="true"`, `/adrs/` + adr.ID} {
		if !strings.Contains(archHTML, want) {
			t.Fatalf("architecture page missing expected snippet %q", want)
		}
	}
	if strings.Contains(archHTML, `style="`) {
		t.Fatalf("architecture page must not contain inline style attribute")
	}
}

func createTestWebSessionCookie(t *testing.T, repo *store.MemoryStore, actorID string) *http.Cookie {
	t.Helper()
	rawTok := "web-sess-" + actorID
	sess := contracts.WebSession{
		ID:        "sess-" + actorID,
		ActorID:   actorID,
		CSRFToken: "csrf-" + actorID,
		ExpiresAt: time.Now().UTC().Add(time.Hour),
		CreatedAt: time.Now().UTC(),
	}
	if err := repo.CreateWebSession(context.Background(), sess, store.HashToken(rawTok)); err != nil {
		t.Fatalf("CreateWebSession(%s): %v", actorID, err)
	}
	return &http.Cookie{Name: SessionCookieName, Value: rawTok, Path: "/"}
}
