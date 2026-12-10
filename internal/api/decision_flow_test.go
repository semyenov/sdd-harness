package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestSplitActionPageDocumentSections(t *testing.T) {
	t.Run("openspec checkpoint with script escaping and fenced code blocks", func(t *testing.T) {
		body := strings.Join([]string{
			"# CHECKPOINT 1 (План): web-ux-decision-flow",
			"",
			"- `proposal.md`",
			"- `design.md`",
			"- `tasks.md`",
			"- `specs/action-pages/spec.md`",
			"",
			"---",
			"",
			"## Документ: proposal.md",
			"",
			"### Контекст",
			"Raw html <script>alert(1)</script> must be escaped.",
			"",
			"---",
			"",
			"## Документ: design.md",
			"",
			"### Архитектура",
			"```md",
			"---",
			"## Fake Heading",
			"```",
			"",
			"~~~md",
			"## Документ: fake.md",
			"~~~",
			"",
			"---",
			"",
			"## Документ: tasks.md",
			"",
			"### Контекст",
			"- [ ] Task 1",
			"",
			"---",
			"",
			"## Документ: specs/action-pages/spec.md",
			"",
			"### Requirement: Test",
			"Details.",
		}, "\n")

		introHTML, sections, toc, err := splitActionPageDocumentSections(body, "")
		if err != nil {
			t.Fatalf("splitActionPageDocumentSections failed: %v", err)
		}
		if !strings.Contains(string(introHTML), "CHECKPOINT 1") {
			t.Fatalf("expected introHTML to contain checkpoint title, got %q", string(introHTML))
		}
		if len(sections) != 4 {
			t.Fatalf("expected 4 sections, got %d: %+v", len(sections), sections)
		}
		wantLabels := []string{"Proposal", "Design", "Tasks", "Spec: action-pages"}
		for i, want := range wantLabels {
			if sections[i].Label != want {
				t.Fatalf("section %d label = %q, want %q", i, sections[i].Label, want)
			}
			if sections[i].ID == "" {
				t.Fatalf("section %d missing ID", i)
			}
		}
		if strings.Contains(string(sections[0].BodyHTML), "<script>alert(1)</script>") {
			t.Fatalf("raw script tag was not stripped/escaped in section 0")
		}
		if !strings.Contains(string(sections[1].BodyHTML), "Fake Heading") {
			t.Fatalf("expected fenced code block content to remain inside Design section")
		}

		// Verify TOC heading IDs are unique across all sections (including duplicate "### Контекст").
		seen := make(map[string]bool, len(toc))
		for _, item := range toc {
			if item.ID == "" {
				t.Fatalf("TOC item %q has empty ID", item.Text)
			}
			if seen[item.ID] {
				t.Fatalf("duplicate TOC ID %q", item.ID)
			}
			seen[item.ID] = true
		}
		if len(toc) < 6 {
			t.Fatalf("expected TOC entries across all sections, got %d", len(toc))
		}
	})

	t.Run("named openspec sections and summary", func(t *testing.T) {
		body := strings.Join([]string{
			"## Сводка изменений и верификации",
			"All green.",
			"",
			"## Proposal",
			"Why.",
			"",
			"## Design",
			"How.",
			"",
			"## Tasks",
			"Steps.",
			"",
			"## Spec",
			"Requirements.",
		}, "\n")

		_, sections, _, err := splitActionPageDocumentSections(body, "")
		if err != nil {
			t.Fatalf("splitActionPageDocumentSections failed: %v", err)
		}
		wantLabels := []string{"Сводка", "Proposal", "Design", "Tasks", "Spec"}
		if len(sections) != len(wantLabels) {
			t.Fatalf("expected %d sections, got %d", len(wantLabels), len(sections))
		}
		for i, want := range wantLabels {
			if sections[i].Label != want {
				t.Fatalf("section %d label = %q, want %q", i, sections[i].Label, want)
			}
		}
	})

	t.Run("horizontal rule separated custom sections", func(t *testing.T) {
		body := strings.Join([]string{
			"Введение",
			"",
			"---",
			"",
			"## Первый артефакт",
			"Текст 1",
			"",
			"---",
			"",
			"## Второй артефакт",
			"Текст 2",
		}, "\n")

		_, sections, _, err := splitActionPageDocumentSections(body, "")
		if err != nil {
			t.Fatalf("splitActionPageDocumentSections failed: %v", err)
		}
		if len(sections) != 2 || sections[0].Label != "Первый артефакт" || sections[1].Label != "Второй артефакт" {
			t.Fatalf("unexpected sections: %+v", sections)
		}
	})

	t.Run("single document returns no sections", func(t *testing.T) {
		body := "## Короткий вопрос\n\nНужно выбрать вариант.\n\n## Подробности\n\nБез разделителя и не OpenSpec."
		introHTML, sections, toc, err := splitActionPageDocumentSections(body, "")
		if err != nil {
			t.Fatalf("splitActionPageDocumentSections failed: %v", err)
		}
		if introHTML != "" || len(sections) != 0 || len(toc) != 0 {
			t.Fatalf("expected empty result for single-document page, got intro=%q sections=%d toc=%d", string(introHTML), len(sections), len(toc))
		}
	})
}

func TestDecisionQueueUnit(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	admin := store.Actor{ID: "admin-1", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true}
	dev1 := store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true}
	dev2 := store.Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true}
	viewer := store.Actor{ID: "viewer-1", Name: "Viewer", Role: contracts.RoleViewer, TokenHash: store.HashToken("viewer-tok"), Active: true}
	for _, a := range []store.Actor{admin, dev1, dev2, viewer} {
		_ = repo.UpsertActor(ctx, a)
	}

	makePage := func(title, createdBy, recipient, audience string) store.ActionPage {
		p := store.ActionPage{
			CreatedBy:        createdBy,
			RecipientActorID: recipient,
			Audience:         audience,
			Title:            title,
			BodyMarkdown:     "Body " + title,
			Mode:             store.ActionPageModeSingle,
			Options:          []store.ActionPageOption{{ID: "ok", Label: "OK"}},
			AllowComment:     true,
		}
		_ = p.Normalize()
		p.ContentSHA256 = p.ComputeContentSHA256()
		created, _, err := repo.CreateActionPage(ctx, p)
		if err != nil {
			t.Fatalf("CreateActionPage(%s): %v", title, err)
		}
		return created
	}

	pOpen := makePage("Team Open", "dev-1", "", store.AudienceTeam)
	pDone := makePage("Team Done", "dev-1", "", store.AudienceTeam)
	_, err := repo.RecordActionPageResponse(ctx, pDone.ID, pDone.ContentSHA256, store.ActionPageResponse{
		ActorID:     "dev-2",
		ActorName:   "Dev 2",
		SelectedIDs: []string{"ok"},
		PageSHA256:  pDone.ContentSHA256,
	})
	if err != nil {
		t.Fatalf("RecordActionPageResponse: %v", err)
	}
	_ = makePage("Restricted 1", "admin-1", "dev-1", store.AudienceRestricted)
	_ = makePage("Restricted 2", "admin-1", "dev-1", store.AudienceRestricted)

	// dev-2 on pDone sees remaining=1 pointing to pOpen with preserved return_to.
	qDone := resolveDecisionQueue(ctx, repo, &dev2, "action_page", pDone.ID, "/inbox?scope=mine")
	if qDone.Remaining != 1 {
		t.Fatalf("dev-2 on pDone remaining = %d, want 1", qDone.Remaining)
	}
	wantURL := "/pages/" + pOpen.ID + "?return_to=%2Finbox%3Fscope%3Dmine"
	if qDone.NextURL != wantURL {
		t.Fatalf("dev-2 on pDone nextURL = %q, want %q", qDone.NextURL, wantURL)
	}

	// dev-2 on pOpen sees remaining=0 (restricted pages for dev-1 must not leak).
	qOpen := resolveDecisionQueue(ctx, repo, &dev2, "action_page", pOpen.ID, "/inbox?scope=mine")
	if qOpen.Remaining != 0 || qOpen.NextURL != "" {
		t.Fatalf("dev-2 on pOpen leaked restricted items: %+v", qOpen)
	}

	// viewer never gets a decision queue.
	qViewer := resolveDecisionQueue(ctx, repo, &viewer, "action_page", pDone.ID, "/inbox?scope=mine")
	if qViewer.Remaining != 0 || qViewer.NextURL != "" {
		t.Fatalf("viewer got non-empty queue: %+v", qViewer)
	}
}

func TestDecisionFlowStickyDockAndQueueAndTabsHTTP(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	admin := store.Actor{ID: "admin-1", Name: "Lead Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true}
	dev1 := store.Actor{ID: "dev-1", Name: "Dev One", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true}
	dev2 := store.Actor{ID: "dev-2", Name: "Dev Two", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true}
	viewer := store.Actor{ID: "viewer-1", Name: "Viewer", Role: contracts.RoleViewer, TokenHash: store.HashToken("viewer-tok"), Active: true}
	for _, a := range []store.Actor{admin, dev1, dev2, viewer} {
		_ = repo.UpsertActor(ctx, a)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:    repo,
		Scanner: scanner,
	})
	ts := httptest.NewServer(router)
	defer ts.Close()

	adminCookie, adminCSRF := loginCookieSession(t, ts.URL, "admin-tok")
	dev2Cookie, _ := loginCookieSession(t, ts.URL, "dev2-tok")
	viewerCookie, _ := loginCookieSession(t, ts.URL, "viewer-tok")

	createPage := func(title, body, createdBy, recipient, audience, gate string) store.ActionPage {
		p := store.ActionPage{
			CreatedBy:        createdBy,
			RecipientActorID: recipient,
			Audience:         audience,
			GateLevel:        gate,
			Title:            title,
			BodyMarkdown:     body,
			Mode:             store.ActionPageModeSingle,
			Options: []store.ActionPageOption{
				{ID: "approve", Label: "Утвердить"},
				{ID: "changes", Label: "Доработать"},
			},
			AllowComment: true,
		}
		_ = p.Normalize()
		p.ContentSHA256 = p.ComputeContentSHA256()
		created, _, err := repo.CreateActionPage(ctx, p)
		if err != nil {
			t.Fatalf("CreateActionPage(%s): %v", title, err)
		}
		return created
	}

	// Scenario 1 + 2: Open /pages/P1 (L2), /pages/P2, and pending review /reviews/R1 + /review/R1.
	p1 := createPage("Decision P1", "## Контекст\n\nДлинное описание первого запроса.\n", "dev-1", "", store.AudienceTeam, store.GateLevelL2)
	p2 := createPage("Decision P2", "## Контекст\n\nВторой открытый запрос.\n", "dev-1", "", store.AudienceTeam, store.GateLevelL2)

	taskR1, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:       "Review Task R1",
		Description: "Spec approval task",
		CreatedBy:   "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if _, err := repo.WriteWorkflow(ctx, taskR1.ID, "dev-1", store.WorkflowCommand{
		Key:      "draft-r1",
		Expected: 0,
		Action:   "draft",
		Spec:     &store.WorkflowVersion{Requirements: map[string]string{"R1": "Требование для ревью"}},
	}, false); err != nil {
		t.Fatalf("WriteWorkflow draft: %v", err)
	}
	wfR1, _ := repo.ReadWorkflow(ctx, taskR1.ID)
	if _, err := repo.WriteWorkflow(ctx, taskR1.ID, "dev-1", store.WorkflowCommand{
		Key:      "req-r1",
		Expected: wfR1.Revision,
		Action:   "request",
		Decision: &store.WorkflowDecision{Key: "req-r1", Reviewer: "admin-1", Action: "approve", Version: wfR1.Draft},
	}, false); err != nil {
		t.Fatalf("WriteWorkflow request: %v", err)
	}
	wfR1, _ = repo.ReadWorkflow(ctx, taskR1.ID)
	previewR1, err := decisionBody(taskR1.ID, wfR1)
	if err != nil {
		t.Fatalf("decisionBody: %v", err)
	}
	snapR1 := store.HashBytes([]byte(previewR1))

	// Check /inbox?scope=mine propagates return_to on review links as well.
	codeInbox, _, htmlInbox := editorialGetHTML(t, ts, "/inbox?scope=mine", []*http.Cookie{adminCookie})
	if codeInbox != http.StatusOK {
		t.Fatalf("GET /inbox?scope=mine status=%d", codeInbox)
	}
	if !strings.Contains(htmlInbox, "/reviews/"+taskR1.ID+"?snapshot="+snapR1+"&amp;return_to=%2Finbox%3Fscope%3Dmine") {
		t.Fatalf("expected /inbox review link to preserve return_to")
	}

	// Open /pages/P1?return_to=%2Finbox%3Fscope%3Dmine -> Sticky Action Dock + Skip link without mutating P1.
	retQuery := "return_to=" + url.QueryEscape("/inbox?scope=mine")
	codeP1, hdrP1, htmlP1 := editorialGetHTML(t, ts, "/pages/"+p1.ID+"?"+retQuery, []*http.Cookie{adminCookie})
	if codeP1 != http.StatusOK {
		t.Fatalf("GET /pages/P1 status=%d", codeP1)
	}
	if hdrP1.Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /pages/P1 Cache-Control=%q want no-store", hdrP1.Get("Cache-Control"))
	}
	if hdrP1.Get("Content-Security-Policy") != actionPageCSP {
		t.Fatalf("GET /pages/P1 CSP=%q want %q", hdrP1.Get("Content-Security-Policy"), actionPageCSP)
	}
	for _, want := range []string{
		`data-action-dock`,
		`data-dock-ann-count`,
		`href="#decision-section"`,
		`Пропустить &rarr;`,
		`return_to=%2Finbox%3Fscope%3Dmine`,
		`L2`,
	} {
		if !strings.Contains(htmlP1, want) {
			t.Fatalf("GET /pages/P1 missing %q", want)
		}
	}
	// Verify P1 is still open after viewing.
	p1AfterView, _ := repo.GetActionPage(ctx, p1.ID)
	if p1AfterView.Status != store.ActionPageStatusOpen {
		t.Fatalf("P1 status changed to %q on view", p1AfterView.Status)
	}

	// Open /reviews/{R1} and /review/{R1} -> Sticky Action Dock + #sign-section + next-queue metadata.
	for _, rPath := range []string{
		"/reviews/" + taskR1.ID + "?snapshot=" + snapR1 + "&" + retQuery,
		"/review/" + taskR1.ID + "?snapshot=" + snapR1 + "&" + retQuery,
	} {
		codeR, hdrR, htmlR := editorialGetHTML(t, ts, rPath, []*http.Cookie{adminCookie})
		if codeR != http.StatusOK {
			t.Fatalf("GET %s status=%d", rPath, codeR)
		}
		if hdrR.Get("Cache-Control") != "no-store" || hdrR.Get("Content-Security-Policy") != actionPageCSP {
			t.Fatalf("GET %s headers invalid: cache=%q csp=%q", rPath, hdrR.Get("Cache-Control"), hdrR.Get("Content-Security-Policy"))
		}
		for _, want := range []string{
			`data-action-dock`,
			`data-action-dock`,
			`data-dock-ann-count`,
			`href="#sign-section"`,
			`Пропустить &rarr;`,
			`data-next-queue-remaining="2"`,
			`data-next-queue-url="`,
			`return_to=%2Finbox%3Fscope%3Dmine`,
		} {
			if !strings.Contains(htmlR, want) {
				t.Fatalf("GET %s missing %q", rPath, want)
			}
		}
	}

	// Respond to P1 with 2 annotations via POST /pages/P1/respond.
	form := url.Values{}
	form.Set("_csrf", adminCSRF)
	form.Set("page_sha256", p1.ContentSHA256)
	form.Set("option_id", "approve")
	form.Set("inbox_return_to", "/inbox?scope=mine")
	form.Add("annotation_file_path", "internal/api/action_pages.go")
	form.Add("annotation_comment", "Check dock counter 1")
	form.Add("annotation_file_path", "internal/api/review_page.go")
	form.Add("annotation_comment", "Check dock counter 2")

	reqPost, _ := http.NewRequest(http.MethodPost, ts.URL+"/pages/"+p1.ID+"/respond", strings.NewReader(form.Encode()))
	reqPost.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqPost.AddCookie(adminCookie)
	clientNoRedir := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	respPost, err := clientNoRedir.Do(reqPost)
	if err != nil {
		t.Fatalf("POST /pages/P1/respond: %v", err)
	}
	respPost.Body.Close()
	if respPost.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /pages/P1/respond status=%d want 303", respPost.StatusCode)
	}

	// Open answered receipt GET /pages/P1?return_to=%2Finbox%3Fscope%3Dmine.
	codeReceipt, _, htmlReceipt := editorialGetHTML(t, ts, "/pages/"+p1.ID+"?"+retQuery, []*http.Cookie{adminCookie})
	if codeReceipt != http.StatusOK {
		t.Fatalf("GET /pages/P1 receipt status=%d", codeReceipt)
	}
	for _, want := range []string{
		`Следующий запрос (2) &rarr;`,
		`return_to=%2Finbox%3Fscope%3Dmine`,
		`<strong data-dock-ann-count>2</strong>`,
	} {
		if !strings.Contains(htmlReceipt, want) {
			t.Fatalf("GET /pages/P1 receipt missing %q", want)
		}
	}

	// Record decision on R1 with 1 annotation and open /review/{R1}?snapshot=<sha> receipt.
	if _, err := repo.WriteWorkflow(ctx, taskR1.ID, "admin-1", store.WorkflowCommand{
		Key:        "confirm-r1",
		Expected:   wfR1.Revision,
		Action:     "approve",
		Version:    wfR1.Draft,
		DecisionID: "chat/" + snapR1,
		Annotations: []store.ReviewAnnotation{
			{FilePath: "internal/api/review_page.go", Comment: "Recorded review note"},
		},
	}, true); err != nil {
		t.Fatalf("WriteWorkflow confirm: %v", err)
	}
	codeR1Receipt, _, htmlR1Receipt := editorialGetHTML(t, ts, "/review/"+taskR1.ID+"?snapshot="+snapR1+"&"+retQuery, []*http.Cookie{adminCookie})
	if codeR1Receipt != http.StatusOK {
		t.Fatalf("GET /review/R1 receipt status=%d", codeR1Receipt)
	}
	for _, want := range []string{
		`Следующий запрос (1) &rarr;`,
		"/pages/" + p2.ID + "?return_to=%2Finbox%3Fscope%3Dmine",
		`<strong data-dock-ann-count>1</strong>`,
	} {
		if !strings.Contains(htmlR1Receipt, want) {
			t.Fatalf("GET /review/R1 receipt missing %q", want)
		}
	}

	// Scenario 3: Strict ACL isolation for dev-2 and viewer-1.
	// Close p2 first so we have a clean isolated set: P_open, P_done, plus 2 restricted pages for dev-1.
	if _, _, err := repo.CloseActionPage(ctx, p2.ID, "admin-1", "cleanup"); err != nil {
		t.Fatalf("CloseActionPage p2: %v", err)
	}
	pOpen := createPage("ACL Team Open", "Open for dev-2", "dev-1", "", store.AudienceTeam, store.GateLevelL2)
	pDone := createPage("ACL Team Done", "Answered for dev-2", "dev-1", "", store.AudienceTeam, store.GateLevelL2)
	if _, err := repo.RecordActionPageResponse(ctx, pDone.ID, pDone.ContentSHA256, store.ActionPageResponse{
		ActorID:     "dev-2",
		ActorName:   "Dev Two",
		SelectedIDs: []string{"approve"},
		PageSHA256:  pDone.ContentSHA256,
	}); err != nil {
		t.Fatalf("RecordActionPageResponse pDone: %v", err)
	}
	pRestr1 := createPage("Secret Restricted Alpha", "Private 1", "admin-1", "dev-1", store.AudienceRestricted, store.GateLevelL2)
	pRestr2 := createPage("Secret Restricted Beta", "Private 2", "admin-1", "dev-1", store.AudienceRestricted, store.GateLevelL2)

	codeDoneDev2, _, htmlDoneDev2 := editorialGetHTML(t, ts, "/pages/"+pDone.ID, []*http.Cookie{dev2Cookie})
	if codeDoneDev2 != http.StatusOK {
		t.Fatalf("dev-2 GET /pages/P_done status=%d", codeDoneDev2)
	}
	if !strings.Contains(htmlDoneDev2, `Следующий запрос (1) &rarr;`) || !strings.Contains(htmlDoneDev2, `href="/pages/`+pOpen.ID+`"`) {
		t.Fatalf("dev-2 on P_done expected next queue (1) pointing to P_open")
	}
	for _, secret := range []string{pRestr1.ID, pRestr2.ID, "Secret Restricted Alpha", "Secret Restricted Beta"} {
		if strings.Contains(htmlDoneDev2, secret) {
			t.Fatalf("dev-2 on P_done leaked restricted data %q", secret)
		}
	}

	codeOpenDev2, _, htmlOpenDev2 := editorialGetHTML(t, ts, "/pages/"+pOpen.ID, []*http.Cookie{dev2Cookie})
	if codeOpenDev2 != http.StatusOK {
		t.Fatalf("dev-2 GET /pages/P_open status=%d", codeOpenDev2)
	}
	for _, forbidden := range []string{`Пропустить ->`, `Следующий запрос (`, pRestr1.ID, pRestr2.ID, "Secret Restricted Alpha", "Secret Restricted Beta"} {
		if strings.Contains(htmlOpenDev2, forbidden) {
			t.Fatalf("dev-2 on P_open leaked queue or restricted data %q", forbidden)
		}
	}

	// Viewer must not receive queue links.
	codeViewer, _, htmlViewer := editorialGetHTML(t, ts, "/pages/"+pDone.ID, []*http.Cookie{viewerCookie})
	if codeViewer != http.StatusOK {
		t.Fatalf("viewer GET /pages/P_done status=%d", codeViewer)
	}
	if strings.Contains(htmlViewer, `Следующий запрос (`) || strings.Contains(htmlViewer, `Пропустить ->`) {
		t.Fatalf("viewer must not see decision queue actions")
	}

	// Scenario 4: Multi-document OpenSpec checkpoint tabs + "Показать все целиком" + immutable SHA.
	checkpointMD := strings.Join([]string{
		"# CHECKPOINT 1 (План): demo-tabs",
		"",
		"---",
		"",
		"## Документ: proposal.md",
		"",
		"### Цель",
		"Текст с <script>alert(1)</script>.",
		"",
		"---",
		"",
		"## Документ: design.md",
		"",
		"### Архитектура",
		"```md",
		"---",
		"## Fake Heading",
		"```",
		"",
		"---",
		"",
		"## Документ: tasks.md",
		"",
		"### Цель",
		"- [ ] Задача 1",
	}, "\n")
	pTabs := createPage("Checkpoint Tabs", checkpointMD, "dev-1", "", store.AudienceTeam, store.GateLevelL2)
	origSHA := pTabs.ContentSHA256

	codeTabs, _, htmlTabs := editorialGetHTML(t, ts, "/pages/"+pTabs.ID, []*http.Cookie{adminCookie})
	if codeTabs != http.StatusOK {
		t.Fatalf("GET /pages/pTabs status=%d", codeTabs)
	}
	for _, want := range []string{
		`data-doc-tabs`,
		`data-doc-tab="doc-sec-1">Proposal</button>`,
		`data-doc-tab="doc-sec-2">Design</button>`,
		`data-doc-tab="doc-sec-3">Tasks</button>`,
		`data-doc-tab="all">Показать все целиком</button>`,
		`data-doc-panel="doc-sec-1"`,
		`data-doc-panel="doc-sec-2"`,
		`data-doc-panel="doc-sec-3"`,
		`id="sec-цель"`,
		`id="sec-цель-2"`,
		`Fake Heading`,
	} {
		if !strings.Contains(htmlTabs, want) {
			t.Fatalf("GET /pages/pTabs missing %q", want)
		}
	}
	if strings.Count(htmlTabs, `data-doc-panel="`) != 3 {
		t.Fatalf("expected exactly 3 doc panels, got %d", strings.Count(htmlTabs, `data-doc-panel="`))
	}
	if strings.Contains(htmlTabs, "<script>alert(1)</script>") {
		t.Fatalf("raw <script> leaked in tabbed document")
	}
	if strings.Contains(htmlTabs, `>Fake Heading</button>`) {
		t.Fatalf("fenced code block heading must not create a tab")
	}
	pTabsAfter, _ := repo.GetActionPage(ctx, pTabs.ID)
	if pTabsAfter.ContentSHA256 != origSHA {
		t.Fatalf("content_sha256 mutated: got %q want %q", pTabsAfter.ContentSHA256, origSHA)
	}

	// Scenario 5: Single-document action page renders without .ctx-doc-tabs.
	pSingle := createPage("Short Single Question", "Короткий вопрос команде без секций OpenSpec.", "dev-1", "", store.AudienceTeam, store.GateLevelL1)
	codeSingle, _, htmlSingle := editorialGetHTML(t, ts, "/pages/"+pSingle.ID, []*http.Cookie{adminCookie})
	if codeSingle != http.StatusOK {
		t.Fatalf("GET /pages/pSingle status=%d", codeSingle)
	}
	if strings.Contains(htmlSingle, `class="ctx-doc-tabs"`) || strings.Contains(htmlSingle, `data-doc-tabs`) {
		t.Fatalf("single-document page must not render .ctx-doc-tabs")
	}
	if !strings.Contains(htmlSingle, `class="ctx-body`) || !strings.Contains(htmlSingle, `data-action-dock`) {
		t.Fatalf("single-document page missing .ctx-body or data-action-dock")
	}

	// Edge cases from Pass 1 review:
	// (a) Exactly 1 OpenSpec section must NOT activate .ctx-doc-tabs.
	pOneSec := createPage("Single OpenSpec Section", "## Документ: proposal.md\n\nТолько один документ.", "dev-1", "", store.AudienceTeam, store.GateLevelL2)
	codeOneSec, _, htmlOneSec := editorialGetHTML(t, ts, "/pages/"+pOneSec.ID, []*http.Cookie{adminCookie})
	if codeOneSec != http.StatusOK {
		t.Fatalf("GET /pages/pOneSec status=%d", codeOneSec)
	}
	if strings.Contains(htmlOneSec, `class="ctx-doc-tabs"`) || strings.Contains(htmlOneSec, `data-doc-tabs`) {
		t.Fatalf("single OpenSpec section must not render .ctx-doc-tabs")
	}

	// (b) Invalid return_to values are stripped; valid /inbox?scope=mine&gate=L2 is preserved.
	for _, badRet := range []string{"https://evil.com", "//evil.com", `/\evil.com`} {
		codeBad, _, htmlBad := editorialGetHTML(t, ts, "/pages/"+pDone.ID+"?return_to="+url.QueryEscape(badRet), []*http.Cookie{dev2Cookie})
		if codeBad != http.StatusOK {
			t.Fatalf("GET /pages/P_done with bad return_to %q status=%d", badRet, codeBad)
		}
		if strings.Contains(htmlBad, "evil.com") {
			t.Fatalf("invalid return_to %q leaked into HTML", badRet)
		}
	}
	validRet := "/inbox?scope=mine&gate=L2"
	codeValidRet, _, htmlValidRet := editorialGetHTML(t, ts, "/pages/"+pDone.ID+"?return_to="+url.QueryEscape(validRet), []*http.Cookie{dev2Cookie})
	if codeValidRet != http.StatusOK {
		t.Fatalf("GET /pages/P_done with valid return_to status=%d", codeValidRet)
	}
	wantEncRet := "return_to=" + url.QueryEscape(validRet)
	if !strings.Contains(htmlValidRet, wantEncRet) {
		t.Fatalf("valid return_to %q not preserved in next-queue link (want %q)", validRet, wantEncRet)
	}

	// (c) Non-admin must not receive a pending review in resolveDecisionQueue (cannot sign).
	taskMemberRev, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:       "Non-Admin Reviewer Task",
		Description: "Assigned to non-admin dev-2",
		CreatedBy:   "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask member review: %v", err)
	}
	if _, err := repo.WriteWorkflow(ctx, taskMemberRev.ID, "dev-1", store.WorkflowCommand{
		Key:      "draft-m",
		Expected: 0,
		Action:   "draft",
		Spec:     &store.WorkflowVersion{Requirements: map[string]string{"R1": "Member review test"}},
	}, false); err != nil {
		t.Fatalf("WriteWorkflow draft-m: %v", err)
	}
	wfM, _ := repo.ReadWorkflow(ctx, taskMemberRev.ID)
	if _, err := repo.WriteWorkflow(ctx, taskMemberRev.ID, "dev-1", store.WorkflowCommand{
		Key:      "req-m",
		Expected: wfM.Revision,
		Action:   "request",
		Decision: &store.WorkflowDecision{Key: "req-m", Reviewer: "dev-2", Action: "approve", Version: wfM.Draft},
	}, false); err != nil {
		t.Fatalf("WriteWorkflow req-m: %v", err)
	}
	// Close all open pages visible to dev-2 so only taskMemberRev remains in mine inbox.
	for _, id := range []string{pOpen.ID, pTabs.ID, pSingle.ID, pOneSec.ID} {
		if _, _, err := repo.CloseActionPage(ctx, id, "admin-1", "cleanup"); err != nil {
			t.Fatalf("CloseActionPage(%s): %v", id, err)
		}
	}
	qNonAdmin := resolveDecisionQueue(ctx, repo, &dev2, "action_page", pDone.ID, "/inbox?scope=mine")
	if qNonAdmin.Remaining != 0 || qNonAdmin.NextURL != "" {
		t.Fatalf("non-admin dev-2 must not receive unsignable pending review in decision queue: %+v", qNonAdmin)
	}

	// (d) Assets contain .ctx-shell, decodeURIComponent, hashchange, and .ctx-cmdk-item anchor handling.
	if !strings.Contains(telegraphBaseCSS, ".ctx-shell") {
		t.Fatalf("styles.css missing .ctx-shell rule")
	}
	for _, wantJS := range []string{"decodeURIComponent", "hashchange", `.ctx-cmdk-item[href^="#"]`} {
		if !strings.Contains(uiEnhanceJS, wantJS) {
			t.Fatalf("ui_enhance.js missing %q", wantJS)
		}
	}
}
