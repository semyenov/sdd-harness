package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestUniversalCardSystemAllPagesAndActionHierarchy(t *testing.T) {
	ctx := context.Background()
	ts, mem, adminToken := newSimplifyWebUITestServer(t)

	_ = mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Developer 1",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("dev1-ucard-tok"),
		Active:    true,
	})
	_ = mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-2",
		Name:      "Developer 2",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("dev2-ucard-tok"),
		Active:    true,
	})

	// Seed task, open quick-respond action page, waiting agent lease, proposal, spec, repo, event.
	task, err := mem.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Универсальные карточки CTX",
		Description:     "Единая 3-поясная структура Header / Body / Footer.",
		TicketKey:       "SDD-201",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	page, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		Kind:             store.ActionPageKindCheckpoint,
		GateLevel:        store.GateLevelL1,
		CreatedBy:        "dev-1",
		CreatedByKind:    contracts.ExecutorAgent,
		CreatedByAgent:   "agy",
		CreatedBySession: "sess-ucard-1",
		Audience:         store.AudienceTeam,
		Title:            "CHECKPOINT 1: ui-universal-card-system",
		Subtitle:         "Утвердить 3-поясные карточки",
		BodyMarkdown:     "# План\n\nЕдиный компонент карточек.",
		Mode:             store.ActionPageModeSingle,
		Options: []store.ActionPageOption{
			{ID: "A", Label: "Утвердить", Style: "primary"},
			{ID: "B", Label: "Доработать", Style: "secondary"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mem.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:     "sdd-harness/feat/ui-universal-card-system",
		RepoName:        "sdd-harness",
		Branch:          "feat/ui-universal-card-system",
		ActorID:         "dev-1",
		AgentKind:       "agy",
		SessionID:       "sess-ucard-1",
		Phase:           contracts.PhaseReview,
		State:           store.AgentLeaseStateWaitingHuman,
		WaitingPageID:   page.ID,
		TaskID:          task.ID,
		TaskProgress:    "4/5",
		ActivitySummary: "go test -race ./internal/api/...",
	}, 20*time.Minute, false, true); err != nil {
		t.Fatal(err)
	}
	if _, err := mem.CreateProposal(ctx, "", "admin-1", contracts.ProposalDecision, "Единый стандарт карточек", "Тело ADR"); err != nil {
		t.Fatal(err)
	}
	mat, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "spec:ui-universal-card-system",
		Zone:        contracts.ZoneTeam,
		VikingURI:   "viking://resources/specs/ui-universal-card-system/spec.md",
		Title:       "Capability: ui-universal-card-system",
		BodyText:    "# Capability: ui-universal-card-system\n\n### Requirement: UCard\nЕдиные карточки.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := mem.UpsertSpec(ctx, "ui-universal-card-system", "Универсальные карточки", mat.ID, mat.BlobSHA256); err != nil {
		t.Fatal(err)
	}
	manifestJSON, _ := json.Marshal(archManifestDTO{
		RepoID:      "semyenov/sdd-harness",
		DisplayName: "CTX Platform",
		Kind:        "platform",
		Stack:       "go",
	})
	if _, err := mem.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:           "semyenov/sdd-harness",
		DisplayName:      "CTX Platform",
		DefaultBranch:    "main",
		Kind:             "platform",
		Stack:            "go",
		ArchitectureJSON: manifestJSON,
	}); err != nil {
		t.Fatal(err)
	}
	_, _ = mem.AppendEvent(ctx, contracts.Event{
		Kind:    "spec_updated",
		SpecID:  "ui-universal-card-system",
		Summary: "Обновлена спецификация универсальных карточек",
	})

	adminCookie, _ := actorLoginCookieSession(t, ts, adminToken)
	dev1Cookie, _ := actorLoginCookieSession(t, ts, "dev1-ucard-tok")
	dev2Cookie, _ := actorLoginCookieSession(t, ts, "dev2-ucard-tok")

	// Scenario 1: All 7 list pages render unified .tg-ucard structure without inline styles.
	pages := []struct {
		path      string
		wantFoot  bool
		extraWant []string
	}{
		{path: "/agents", wantFoot: true, extraWant: []string{"tg-ucard-warn", "tg-state-pill", "tg-ucard-foot-meta", "tg-ucard-foot-actions"}},
		{path: "/tasks", wantFoot: true, extraWant: []string{"tg-ucard-warn", "tg-state-pill", "Тред задачи &rarr;"}},
		{path: "/inbox", wantFoot: true, extraWant: []string{"tg-ucard-warn", "tg-status-inline warn", "tg-quick-actions"}},
		{path: "/proposals", wantFoot: true, extraWant: []string{"tg-ucard-warn", "tg-status-inline warn", "Открыть согласование"}},
		{path: "/specs", wantFoot: true, extraWant: []string{"tg-state-pill", "Читать спецификацию &rarr;"}},
		{path: "/architecture", wantFoot: true, extraWant: []string{"tg-state-pill ok", "Фокус C2/C3 &rarr;"}},
		{path: "/events", wantFoot: false, extraWant: []string{"tg-ucard-compact", "Обновлена спецификация универсальных карточек"}},
	}
	for _, tc := range pages {
		code, _, body := editorialGetHTML(t, ts, tc.path, []*http.Cookie{adminCookie})
		if code != http.StatusOK {
			t.Fatalf("GET %s status=%d", tc.path, code)
		}
		for _, want := range append([]string{"tg-ucard", "tg-ucard-head", "tg-ucard-head-start", "tg-ucard-head-end", "tg-ucard-body"}, tc.extraWant...) {
			if !strings.Contains(body, want) {
				t.Fatalf("GET %s missing %q", tc.path, want)
			}
		}
		if tc.wantFoot && !strings.Contains(body, "tg-ucard-foot") {
			t.Fatalf("GET %s missing tg-ucard-foot", tc.path)
		}
		if strings.Contains(body, `style="`) {
			t.Fatalf("GET %s must not contain inline style attribute", tc.path)
		}
	}

	// Scenario 2: /agents places status in head-end, owner in foot-meta, and orders footer actions danger -> secondary -> primary (with ACL).
	_, _, dev1Agents := editorialGetHTML(t, ts, "/agents", []*http.Cookie{dev1Cookie})
	idxHeadEnd := strings.Index(dev1Agents, `class="tg-ucard-head-end"`)
	idxStatePill := strings.Index(dev1Agents, `class="tg-state-pill warn"`)
	idxFootMeta := strings.Index(dev1Agents, `class="tg-ucard-foot-meta"`)
	idxOwner := strings.Index(dev1Agents, `<strong class="tg-agent-actor">Developer 1</strong>`)
	idxFootActions := strings.Index(dev1Agents, `class="tg-ucard-foot-actions"`)
	idxRelease := strings.Index(dev1Agents, "Освободить")
	idxThread := strings.Index(dev1Agents, "Тред задачи")
	idxReply := strings.Index(dev1Agents, "Ответить &rarr;")
	if idxHeadEnd < 0 || idxStatePill < idxHeadEnd || idxFootMeta < 0 || idxOwner < idxFootMeta {
		t.Fatalf("/agents header/footer slot ordering mismatch (headEnd=%d state=%d footMeta=%d owner=%d)", idxHeadEnd, idxStatePill, idxFootMeta, idxOwner)
	}
	if idxFootActions < 0 || !(idxFootActions < idxRelease && idxRelease < idxThread && idxThread < idxReply) {
		t.Fatalf("/agents footer action priority order invalid (actions=%d release=%d thread=%d reply=%d)", idxFootActions, idxRelease, idxThread, idxReply)
	}
	_, _, dev2Agents := editorialGetHTML(t, ts, "/agents", []*http.Cookie{dev2Cookie})
	if strings.Contains(dev2Agents, "Освободить") || strings.Contains(dev2Agents, `tg-ucard-action-danger`) {
		t.Fatalf("non-owner on /agents must not see lease release action")
	}

	// Scenario 3: /inbox places quick-respond form inside .tg-ucard-foot-actions (after .tg-ucard-foot), not inside .tg-ucard-body.
	_, _, inboxBody := editorialGetHTML(t, ts, "/inbox", []*http.Cookie{adminCookie})
	idxInboxFootActions := strings.Index(inboxBody, `class="tg-ucard-foot-actions"`)
	idxQuickActions := strings.Index(inboxBody, `class="tg-quick-actions"`)
	idxOpenBtn := strings.Index(inboxBody, "Ответить &rarr;")
	if idxOpenBtn < 0 {
		idxOpenBtn = strings.Index(inboxBody, "Открыть &rarr;")
	}
	if idxInboxFootActions < 0 || idxQuickActions < idxInboxFootActions || idxOpenBtn < idxQuickActions {
		t.Fatalf("/inbox quick actions must appear inside .tg-ucard-foot-actions before action CTA (footActions=%d quick=%d open=%d)", idxInboxFootActions, idxQuickActions, idxOpenBtn)
	}
}
