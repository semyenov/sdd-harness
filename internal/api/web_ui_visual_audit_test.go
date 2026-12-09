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

func TestWebUIVisualAuditPolish(t *testing.T) {
	ctx := context.Background()
	ts, mem, adminToken := newSimplifyWebUITestServer(t)
	cookie, _ := actorLoginCookieSession(t, ts, adminToken)
	cookies := []*http.Cookie{cookie}

	// 1. /specs очищает сырой inline-Markdown (бэктики и **) в сниппете карточки.
	mat, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "spec:polish-demo",
		Zone:        contracts.ZoneTeam,
		VikingURI:   "viking://resources/specs/polish-demo/spec.md",
		Title:       "Capability: polish-demo",
		BodyText:    "# Capability: polish-demo\n\n## Requirements\n\n### Requirement: Demo\nПакет `internal/openviking` и **важно** для поиска.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := mem.UpsertSpec(ctx, "polish-demo", "Capability: polish-demo", mat.ID, mat.BlobSHA256); err != nil {
		t.Fatal(err)
	}
	code, _, specsBody := editorialGetHTML(t, ts, "/specs", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /specs status=%d", code)
	}
	if strings.Contains(specsBody, "`internal/openviking`") || strings.Contains(specsBody, "**важно**") {
		t.Fatalf("GET /specs snippet must not contain raw markdown backticks or **")
	}
	if !strings.Contains(specsBody, "internal/openviking") {
		t.Fatalf("GET /specs snippet missing cleaned text internal/openviking")
	}

	// 2. Пустой /inbox показывает живую сводку ожидающих предложений и активных агентов.
	if _, err := mem.CreateProposal(ctx, "", "admin-1", contracts.ProposalDecision, "Pending ADR", "Body"); err != nil {
		t.Fatal(err)
	}
	if _, err := mem.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:     "sdd-harness/feat/polish-agent",
		RepoName:        "sdd-harness",
		Branch:          "feat/polish-agent",
		ActorID:         "admin-1",
		AgentKind:       "agy",
		SessionID:       "sess-polish-1",
		Phase:           contracts.PhaseImplement,
		State:           store.AgentLeaseStateWorking,
		ActivitySummary: "go test ./internal/api",
	}, 2*time.Minute, false, false); err != nil {
		t.Fatal(err)
	}
	code, _, inboxBody := editorialGetHTML(t, ts, "/inbox", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /inbox status=%d", code)
	}
	if !strings.Contains(inboxBody, `href="/proposals?status=pending"`) || !strings.Contains(inboxBody, `href="/agents"`) {
		t.Fatalf("empty /inbox must show live summary links to /proposals and /agents")
	}

	// 3. /agents содержит компактный layout и tooltip на кнопке копирования worktree_key.
	code, _, agentsBody := editorialGetHTML(t, ts, "/agents", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /agents status=%d", code)
	}
	if !strings.Contains(agentsBody, `title="Копировать worktree_key"`) || !strings.Contains(agentsBody, `tg-agent-row-main`) || !strings.Contains(agentsBody, `<span data-copy-label>Копировать</span>`) {
		t.Fatalf("GET /agents missing compact layout or copy tooltip")
	}

	// 4. /architecture показывает счетчик на табе стека и полные описания контейнеров до 80 символов.
	longDesc := "CTX Hub — HTTP/Huma OpenAPI 3.1 server, SSR UI, SSE stream and River workers"
	manifestJSON, _ := json.Marshal(archManifestDTO{
		RepoID:      "org/ctx",
		DisplayName: "CTX",
		Kind:        "platform",
		Stack:       "go",
		Containers: []archContainerDTO{
			{ID: "ctx-hub", Kind: "service", Stack: "go", Description: longDesc},
		},
	})
	if _, err := mem.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:           "org/ctx",
		DisplayName:      "CTX",
		DefaultBranch:    "main",
		Kind:             "platform",
		Stack:            "go",
		ArchitectureJSON: manifestJSON,
	}); err != nil {
		t.Fatal(err)
	}
	code, _, archBody := editorialGetHTML(t, ts, "/architecture", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /architecture status=%d", code)
	}
	if !strings.Contains(archBody, `href="/architecture?stack=go">go <span class="tg-tab-count">1</span>`) {
		t.Fatalf("GET /architecture missing stack tab count for go")
	}
	if !strings.Contains(archBody, `<tspan`) ||
		!strings.Contains(archBody, "CTX Hub — HTTP/Huma OpenAPI 3.1 server, SSR UI, SSE stream") ||
		!strings.Contains(archBody, "and River workers") {
		t.Fatalf("GET /architecture did not wrap full container description into <tspan> lines")
	}
}

func TestSoftUIActionTitleAndDirectionalAccents(t *testing.T) {
	ts, repo, token := newSimplifyWebUITestServer(t)
	task, err := repo.CreateTask(t.Context(), store.CreateTaskInput{Title: "Редизайн", CreatedBy: "admin-1"})
	if err != nil {
		t.Fatal(err)
	}
	page, _, err := repo.CreateActionPage(t.Context(), store.ActionPage{
		TaskID: task.ID, CreatedBy: "admin-1", Audience: store.AudienceTeam,
		Title: "Обзор изменений", BodyMarkdown: "# **Обзор изменений** #\r\n\r\n## Подробности\nТекст",
		Mode: store.ActionPageModeSingle, Options: []store.ActionPageOption{{ID: "A", Label: "Принять"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cookies := editorialLoginCookie(t, ts, token)
	code, _, html := editorialGetHTML(t, ts, "/p/"+page.ID, cookies)
	if code != http.StatusOK || strings.Count(html, ">Обзор изменений</h") != 1 || !strings.Contains(html, "Подробности") {
		t.Fatal("expected one visible title and the document content")
	}
	_, _, css := editorialGetHTML(t, ts, uiAssets.styles.path, nil)
	for _, line := range strings.Split(css, "\n") {
		if strings.Contains(line, "border-left") && !strings.Contains(line, "solid transparent") {
			t.Errorf("unexpected directional border: %s", line)
		}
	}
}
