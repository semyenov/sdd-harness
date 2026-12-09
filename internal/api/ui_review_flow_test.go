package api

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestUIReviewFlowInboxAttentionReasons(t *testing.T) {
	ctx := context.Background()
	ts, mem, adminToken := newSimplifyWebUITestServer(t)
	if err := mem.UpsertActor(ctx, store.Actor{
		ID:        "member-1",
		Name:      "Member One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-member-1"),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}
	cookie, csrf := actorLoginCookieSession(t, ts, adminToken)
	cookies := []*http.Cookie{cookie}

	task, err := mem.CreateTask(ctx, store.CreateTaskInput{
		Title:     "Wave 1 review flow task",
		CreatedBy: "admin-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Open L1 checkpoint action page (should show "Агент ждет вашего решения" and L1 quick-respond).
	l1Page, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		Kind:             store.ActionPageKindCheckpoint,
		GateLevel:        store.GateLevelL1,
		TaskID:           task.ID,
		CreatedBy:        "member-1",
		CreatedByKind:    contracts.ExecutorAgent,
		RecipientActorID: "admin-1",
		Audience:         store.AudienceTeam,
		Title:            "Уточнить формат вывода CLI",
		BodyMarkdown:     "Выберите формат по умолчанию.",
		Mode:             store.ActionPageModeSingle,
		Options: []store.ActionPageOption{
			{ID: "json", Label: "JSON"},
			{ID: "text", Label: "Text"},
		},
		AllowComment: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 2. Open proposal_approve action page (should show "Ожидает утверждения предложения").
	prop, err := mem.CreateProposal(ctx, task.ID, "admin-1", contracts.ProposalDecision, "ADR: Focus flow", "Decision body")
	if err != nil {
		t.Fatal(err)
	}
	propPage, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		Kind:             store.ActionPageKindProposalApprove,
		GateLevel:        store.GateLevelL2,
		TaskID:           task.ID,
		RequirementRef:   "R-PROP",
		TargetID:         prop.ID,
		TargetSHA256:     store.HashBytes([]byte("Decision body")),
		CreatedBy:        "member-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceTeam,
		Title:            "Утвердить предложение ADR: Focus flow",
		BodyMarkdown:     "Проверьте предложение.",
		Mode:             store.ActionPageModeSingle,
		Options: []store.ActionPageOption{
			{ID: "approve", Label: "Утвердить"},
			{ID: "reject", Label: "Отклонить"},
		},
		AllowComment: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 3. Open handoff addressed to admin-1 (should show "Вам передали задачу").
	if _, _, err := mem.CreateTaskHandoff(ctx, store.TaskHandoff{
		TaskID:      task.ID,
		FromActorID: "member-1",
		ToActorID:   "admin-1",
		Summary:     "Нужно проверить ревью ветки",
		Status:      store.TaskHandoffStatusOpen,
	}); err != nil {
		t.Fatal(err)
	}

	// 4. Open team question in thread (should show "Нужен ответ команды").
	if _, _, err := mem.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "member-1",
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindQuestion,
		BodyMarkdown:  "Какую стратегию ретраев выбрать для очереди?",
	}, nil); err != nil {
		t.Fatal(err)
	}

	code, _, body := editorialGetHTML(t, ts, "/inbox?scope=mine", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /inbox status=%d", code)
	}
	for _, want := range []string{
		"data-attention-reason",
		"Агент ждет вашего решения",
		"Ожидает утверждения предложения",
		"Вам передали задачу",
		"Нужен ответ команды",
		`data-inbox-id="action_page:` + l1Page.ID + `"`,
		`data-inbox-id="action_page:` + propPage.ID + `"`,
		`action="/pages/` + l1Page.ID + `/respond"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("GET /inbox missing %q", want)
		}
	}

	// Verify L1 quick-respond still works end-to-end.
	form := url.Values{
		"_csrf":       {csrf},
		"page_sha256": {l1Page.ContentSHA256},
		"option_id":   {"json"},
		"return_to":   {"/inbox?scope=mine"},
	}
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/pages/"+l1Page.ID+"/respond", strings.NewReader(form.Encode()))
	req.AddCookie(cookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noFollow.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/inbox?scope=mine" {
		t.Fatalf("L1 quick-respond got status=%d loc=%q, want 303 /inbox?scope=mine", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestUIReviewFlowDecisionReceiptAndDockFocus(t *testing.T) {
	ctx := context.Background()
	ts, mem, adminToken := newSimplifyWebUITestServer(t)
	if err := mem.UpsertActor(ctx, store.Actor{
		ID:        "member-1",
		Name:      "Member One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-member-1"),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}
	cookie, csrf := actorLoginCookieSession(t, ts, adminToken)
	cookies := []*http.Cookie{cookie}

	task, err := mem.CreateTask(ctx, store.CreateTaskInput{Title: "Queue focus task", CreatedBy: "admin-1"})
	if err != nil {
		t.Fatal(err)
	}
	p1, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		Kind:             store.ActionPageKindQuestion,
		GateLevel:        store.GateLevelL2,
		TaskID:           task.ID,
		CreatedBy:        "member-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceTeam,
		Title:            "Первый запрос очереди",
		BodyMarkdown:     "Подробности первого запроса.",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "ok", Label: "Принять"}},
		AllowComment:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	p2, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		Kind:             store.ActionPageKindQuestion,
		GateLevel:        store.GateLevelL2,
		TaskID:           task.ID,
		RequirementRef:   "R2",
		CreatedBy:        "member-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceTeam,
		Title:            "Второй запрос очереди",
		BodyMarkdown:     "Подробности второго запроса.",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "ok", Label: "Принять"}},
		AllowComment:     true,
	})
	if err != nil {
		t.Fatal(err)
	}

	returnTo := "/inbox?scope=mine&gate=L2"
	form := url.Values{
		"_csrf":           {csrf},
		"page_sha256":     {p1.ContentSHA256},
		"option_id":       {"ok"},
		"inbox_return_to": {returnTo},
	}
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/pages/"+p1.ID+"/respond", strings.NewReader(form.Encode()))
	req.AddCookie(cookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noFollow.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	wantLoc := "/pages/" + p1.ID + "?return_to=" + url.QueryEscape(returnTo)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != wantLoc {
		t.Fatalf("POST respond got status=%d loc=%q, want 303 %q", resp.StatusCode, resp.Header.Get("Location"), wantLoc)
	}

	code, _, body := editorialGetHTML(t, ts, wantLoc, cookies)
	if code != http.StatusOK {
		t.Fatalf("GET answered page status=%d", code)
	}
	wantNextHref := "/pages/" + p2.ID + "?return_to=" + url.QueryEscape(returnTo)
	for _, want := range []string{
		`id="decision-receipt"`,
		`tabindex="-1"`,
		`data-decision-receipt`,
		`data-next-queue-link`,
		`href="` + wantNextHref + `"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("answered /pages/{id} missing %q", want)
		}
	}

	for _, jsNeed := range []string{
		"[data-dock-jump]",
		"focusFirstDecisionControl",
		"initDecisionReceiptFocus",
		"[data-decision-receipt]",
		"[data-next-queue-link]",
	} {
		if !strings.Contains(uiEnhanceJS, jsNeed) {
			t.Fatalf("ui_enhance.js missing %q", jsNeed)
		}
	}
}

func TestUIReviewFlowStalePageLinksToLatest(t *testing.T) {
	ctx := context.Background()
	ts, mem, adminToken := newSimplifyWebUITestServer(t)
	if err := mem.UpsertActor(ctx, store.Actor{
		ID:        "member-1",
		Name:      "Member One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-member-1"),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}
	cookie, csrf := actorLoginCookieSession(t, ts, adminToken)
	cookies := []*http.Cookie{cookie}

	task, err := mem.CreateTask(ctx, store.CreateTaskInput{Title: "Stale page task", CreatedBy: "admin-1"})
	if err != nil {
		t.Fatal(err)
	}
	pOld, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		Kind:         store.ActionPageKindCheckpoint,
		GateLevel:    store.GateLevelL2,
		TaskID:       task.ID,
		VersionRef:   "v1",
		CreatedBy:    "admin-1",
		Audience:     store.AudienceTeam,
		Title:        "Устаревший чекпоинт v1",
		BodyMarkdown: "Старый снимок.",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "Принять"}},
		AllowComment: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Close the older page so a newer checkpoint can be opened cleanly.
	if _, _, err := mem.CloseActionPage(ctx, pOld.ID, "admin-1", "Заменено новой версией"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)

	pNew, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		Kind:         store.ActionPageKindCheckpoint,
		GateLevel:    store.GateLevelL2,
		TaskID:       task.ID,
		VersionRef:   "v2",
		CreatedBy:    "admin-1",
		Audience:     store.AudienceTeam,
		Title:        "Актуальный чекпоинт v2",
		BodyMarkdown: "Новый снимок.",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "Принять"}},
		AllowComment: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	returnTo := "/inbox?scope=mine"
	wantLatestHref := "/pages/" + pNew.ID + "?return_to=" + url.QueryEscape(returnTo)

	// 1. GET closed/stale page renders direct link to newer open page preserving return_to.
	code, _, closedBody := editorialGetHTML(t, ts, "/pages/"+pOld.ID+"?return_to="+url.QueryEscape(returnTo), cookies)
	if code != http.StatusOK {
		t.Fatalf("GET closed /pages/{id} status=%d", code)
	}
	if !strings.Contains(closedBody, `data-latest-action-page`) || !strings.Contains(closedBody, `href="`+wantLatestHref+`"`) {
		t.Fatalf("closed /pages/{id} missing direct link to latest page %q", wantLatestHref)
	}

	// 2. POST with stale SHA still returns 409 Conflict and shows direct link to latest open page.
	staleForm := url.Values{
		"_csrf":           {csrf},
		"page_sha256":     {strings.Repeat("0", 64)},
		"option_id":       {"ok"},
		"inbox_return_to": {returnTo},
	}
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/pages/"+pOld.ID+"/respond", strings.NewReader(staleForm.Encode()))
	req.AddCookie(cookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rawBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale SHA respond status=%d, want 409", resp.StatusCode)
	}
	staleHTML := string(rawBody)
	if !strings.Contains(staleHTML, `id="err-stale_sha"`) || !strings.Contains(staleHTML, `href="`+wantLatestHref+`"`) {
		t.Fatalf("409 stale HTML missing err-stale_sha or latest link %q", wantLatestHref)
	}

	// 3. L3 confirmation check remains enforced.
	pL3, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		Kind:         store.ActionPageKindQuestion,
		GateLevel:    store.GateLevelL3,
		TaskID:       task.ID,
		CreatedBy:    "admin-1",
		Audience:     store.AudienceTeam,
		Title:        "L3 критичное решение",
		BodyMarkdown: "Требуется подтверждение L3.",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "go", Label: "Подтвердить"}},
		AllowComment: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	l3Form := url.Values{
		"_csrf":       {csrf},
		"page_sha256": {pL3.ContentSHA256},
		"option_id":   {"go"},
	}
	reqL3, _ := http.NewRequest(http.MethodPost, ts.URL+"/pages/"+pL3.ID+"/respond", strings.NewReader(l3Form.Encode()))
	reqL3.AddCookie(cookie)
	reqL3.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	respL3, err := http.DefaultClient.Do(reqL3)
	if err != nil {
		t.Fatal(err)
	}
	respL3.Body.Close()
	if respL3.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("L3 without confirm_l3 status=%d, want 422", respL3.StatusCode)
	}
}

func TestUIReviewFlowDocTabsARIAAndKeyboard(t *testing.T) {
	ctx := context.Background()
	ts, mem, adminToken := newSimplifyWebUITestServer(t)
	cookie, _ := actorLoginCookieSession(t, ts, adminToken)
	cookies := []*http.Cookie{cookie}

	bodyMD := "## proposal.md\n\nКраткое описание изменений.\n\n---\n\n## design.md\n\nАрхитектурные детали.\n\n---\n\n## tasks.md\n\n- [x] Готово\n"
	page, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		Kind:         store.ActionPageKindCheckpoint,
		GateLevel:    store.GateLevelL2,
		CreatedBy:    "admin-1",
		Audience:     store.AudienceTeam,
		Title:        "Многораздельная спецификация",
		BodyMarkdown: bodyMD,
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "approve", Label: "Одобрить"}},
		AllowComment: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	code, _, htmlBody := editorialGetHTML(t, ts, "/pages/"+page.ID, cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /pages/{id} status=%d", code)
	}
	for _, want := range []string{
		`role="tablist"`,
		`id="tab-doc-sec-1"`,
		`aria-controls="panel-doc-sec-1"`,
		`aria-labelledby="tab-doc-sec-1"`,
		`id="tab-doc-sec-2"`,
		`aria-controls="panel-doc-sec-2"`,
		`aria-labelledby="tab-doc-sec-2"`,
		`id="tab-all"`,
	} {
		if !strings.Contains(htmlBody, want) {
			t.Fatalf("tabbed /pages/{id} missing %q", want)
		}
	}

	for _, jsNeed := range []string{
		`[data-doc-tabs] [role="tab"]`,
		`ArrowRight`,
		`ArrowLeft`,
		`"Home"`,
		`"End"`,
	} {
		if !strings.Contains(uiEnhanceJS, jsNeed) {
			t.Fatalf("ui_enhance.js missing keyboard tab handler token %q", jsNeed)
		}
	}
}

func TestUIReviewFlowSSESoftRefreshFocusPreservation(t *testing.T) {
	for _, jsNeed := range []string{
		"captureSoftRefreshFocus",
		"restoreSoftRefreshFocus",
		"data-inbox-id",
		"a, button, input, summary",
	} {
		if !strings.Contains(uiEnhanceJS, jsNeed) {
			t.Fatalf("ui_enhance.js missing SSE focus preservation token %q", jsNeed)
		}
	}
}
