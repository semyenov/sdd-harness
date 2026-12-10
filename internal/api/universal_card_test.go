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

	// Scenario 1: All 7 list pages render unified .ctx-ucard structure without inline styles.
	pages := []struct {
		path      string
		wantFoot  bool
		extraWant []string
	}{
		{path: "/agents", extraWant: []string{"Developer 1", "Тред", `<span>Ответить</span>`, "Освободить"}},
		{path: "/tasks", extraWant: []string{`href="/tasks/`}},
		{path: "/inbox", extraWant: []string{`<span>Ответить</span>`}},
		{path: "/proposals", extraWant: []string{"Открыть согласование"}},
		{path: "/specs", extraWant: []string{"<span>Читать спецификацию</span>"}},
		{path: "/architecture", extraWant: []string{"<span>Фокус C2/C3</span>"}},
		{path: "/events", extraWant: []string{"Обновлена спецификация универсальных карточек"}},
	}
	for _, tc := range pages {
		code, _, body := editorialGetHTML(t, ts, tc.path, []*http.Cookie{adminCookie})
		if code != http.StatusOK {
			t.Fatalf("GET %s status=%d", tc.path, code)
		}
		for _, want := range tc.extraWant {
			if !strings.Contains(body, want) {
				t.Fatalf("GET %s missing %q", tc.path, want)
			}
		}
		if strings.Contains(body, `style="`) {
			t.Fatalf("GET %s must not contain inline style attribute", tc.path)
		}
	}

	// Scenario 2: /agents orders footer actions danger -> secondary -> primary (with ACL).
	_, _, dev1Agents := editorialGetHTML(t, ts, "/agents", []*http.Cookie{dev1Cookie})
	idxRelease := strings.Index(dev1Agents, "Освободить")
	idxThread := strings.Index(dev1Agents, "Тред")
	idxReply := strings.Index(dev1Agents, `<span>Ответить</span>`)
	if !(idxRelease > 0 && idxRelease < idxThread && idxThread < idxReply) {
		t.Fatalf("/agents footer action priority order invalid (release=%d thread=%d reply=%d)", idxRelease, idxThread, idxReply)
	}
	_, _, dev2Agents := editorialGetHTML(t, ts, "/agents", []*http.Cookie{dev2Cookie})
	if strings.Contains(dev2Agents, "Освободить") {
		t.Fatalf("non-owner on /agents must not see lease release action")
	}

	// Scenario 3: /inbox renders quick-respond form before open/reply CTA.
	_, _, inboxBody := editorialGetHTML(t, ts, "/inbox", []*http.Cookie{adminCookie})
	idxQuickForm := strings.Index(inboxBody, `/respond"`)
	idxOpenBtn := strings.Index(inboxBody, `<span>Ответить</span>`)
	if idxOpenBtn < 0 {
		idxOpenBtn = strings.Index(inboxBody, "Открыть &rarr;")
	}
	if idxQuickForm < 0 || idxOpenBtn < idxQuickForm {
		t.Fatalf("/inbox quick actions must appear before action CTA (quick=%d open=%d)", idxQuickForm, idxOpenBtn)
	}
}
