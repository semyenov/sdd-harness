package api

import (
	"bytes"
	"context"
	"io/fs"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/api/views"
)

func TestNoLegacyHTMLTemplatesInEmbedFS(t *testing.T) {
	t.Parallel()
	var htmlFiles []string
	err := fs.WalkDir(templateFS, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(strings.ToLower(path), ".html") {
			htmlFiles = append(htmlFiles, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk templateFS: %v", err)
	}
	if len(htmlFiles) > 0 {
		t.Fatalf("legacy html templates still present in internal/api/templates: %v", htmlFiles)
	}
	for _, asset := range []string{"templates/styles.css", "templates/htmx.min.js", "templates/alpine.csp.min.js"} {
		if _, err := templateFS.ReadFile(asset); err != nil {
			t.Fatalf("expected embedded static asset %s: %v", asset, err)
		}
	}
}

func TestActionPageTemplOpenL3AndTabs(t *testing.T) {
	t.Parallel()
	data := views.ActionPageData{
		Shell:         views.NavShell{ActorID: "u1", ActorName: "Alice"},
		ID:            "page-1",
		Title:         "Утвердить миграцию",
		GateLevel:     "L3",
		GateLabel:     "L3 · Высокий риск",
		IsL3:          true,
		Status:        "open",
		CanRespond:    true,
		AllowComment:  true,
		Mode:          "confirm",
		CSRFToken:     "csrf-tok",
		ContentSHA256: "abcdef0123456789",
		ShortSHA:      "abcdef012345",
		InboxPath:     "/inbox",
		DocSections: []views.ActionPageDocSection{
			{ID: "proposal", Label: "Proposal", BodyHTML: "<p>Prop</p>"},
			{ID: "design", Label: "Design", BodyHTML: "<p>Des</p>"},
		},
		Options: []views.ActionPageOption{
			{ID: "approve", Label: "Утвердить", Style: "primary"},
		},
	}
	var buf bytes.Buffer
	if err := views.ActionPage(data, uiAssets.viewPaths()).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render ActionPage: %v", err)
	}
	html := buf.String()
	for _, want := range []string{
		`data-annotatable="true"`,
		`data-doc-tabs`,
		`id="tab-all"`,
		`action="/pages/page-1/respond"`,
		`name="_csrf"`,
		`name="page_sha256"`,
		`name="confirm_l3"`,
		`data-ann-rows`,
		`data-copy-url="/pages/page-1"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("ActionPage open L3 HTML missing %q", want)
		}
	}
	if strings.Contains(html, `style="`) {
		t.Errorf("ActionPage HTML must not contain inline style=")
	}
}

func TestActionPageTemplAnsweredStaleAndACL(t *testing.T) {
	t.Parallel()
	answered := views.ActionPageData{
		Shell:          views.NavShell{ActorID: "u1", ActorName: "Alice"},
		ID:             "page-2",
		Title:          "Отвеченная страница",
		Status:         "answered",
		ResponseActor:  "Alice",
		SelectedLabels: []string{"Утвердить"},
		InboxPath:      "/inbox",
	}
	var buf bytes.Buffer
	if err := views.ActionPage(answered, uiAssets.viewPaths()).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render answered ActionPage: %v", err)
	}
	html := buf.String()
	if !strings.Contains(html, `id="decision-receipt"`) {
		t.Errorf("answered ActionPage missing #decision-receipt")
	}
	if strings.Contains(html, "<form") {
		t.Errorf("answered ActionPage must not contain <form>")
	}

	stale := views.ActionPageData{
		Shell:              views.NavShell{ActorID: "u1", ActorName: "Alice"},
		ID:                 "page-3",
		Title:              "Устаревшая страница",
		Status:             "open",
		IsStaleSHA:         true,
		ErrorMessage:       "Версия обновилась",
		ContentSHA256:      "1111222233334444",
		ShortSHA:           "111122223333",
		LatestOpenPagePath: "/pages/page-4",
		InboxPath:          "/inbox",
	}
	buf.Reset()
	if err := views.ActionPage(stale, uiAssets.viewPaths()).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render stale ActionPage: %v", err)
	}
	if !strings.Contains(buf.String(), `id="err-stale_sha"`) {
		t.Errorf("stale ActionPage missing #err-stale_sha")
	}
}

func TestReviewPageTemplPendingSignAndDiff(t *testing.T) {
	t.Parallel()
	data := views.ReviewPageData{
		Shell:             views.NavShell{ActorID: "admin", ActorName: "Admin"},
		TaskID:            "task-1",
		Snapshot:          strings.Repeat("a", 64),
		Title:             "Согласование спецификации",
		StatusBadge:       "Ожидает подписи",
		InboxPath:         "/inbox",
		ActionLabel:       "Утверждение версии",
		CanSign:           true,
		ReviewerID:        "admin",
		ReviewerName:      "Admin",
		ReviewerPublicKey: "pub-key-b64",
		CSRFToken:         "csrf-tok",
		Requirements: []views.ReviewReqDiff{
			{Key: "R1", Text: "New text", Prev: "Old text", Status: "изменено", StatusKind: "changed"},
		},
	}
	var buf bytes.Buffer
	if err := views.ReviewPage(data, uiAssets.viewPaths()).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render ReviewPage: %v", err)
	}
	html := buf.String()
	for _, want := range []string{
		`data-annotatable="true"`,
		`data-ann-req="R1"`,
		`id="sign-section"`,
		`data-sign-task-id="task-1"`,
		`data-sign-csrf="csrf-tok"`,
		`id="confirm-btn"`,
		`id="ann-box"`,
		`id="browser-key-row"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("ReviewPage pending HTML missing %q", want)
		}
	}
	if strings.Contains(html, `style="`) {
		t.Errorf("ReviewPage HTML must not contain inline style=")
	}
}

func TestReviewPageTemplInvalidAndStaleSnapshot(t *testing.T) {
	t.Parallel()
	data := views.ReviewPageData{
		Shell:        views.NavShell{ActorID: "u1", ActorName: "Alice"},
		TaskID:       "task-1",
		Snapshot:     "invalid",
		Title:        "Ошибка снимка",
		StatusBadge:  "Согласование",
		InboxPath:    "/inbox",
		ErrorMessage: "Ссылка на решение неполная",
		CanSign:      false,
	}
	var buf bytes.Buffer
	if err := views.ReviewPage(data, uiAssets.viewPaths()).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render invalid ReviewPage: %v", err)
	}
	html := buf.String()
	if !strings.Contains(html, `role="alert"`) {
		t.Errorf("invalid ReviewPage missing role=alert")
	}
	if strings.Contains(html, `id="sign-section"`) || strings.Contains(html, `id="confirm-btn"`) {
		t.Errorf("invalid ReviewPage must not render #sign-section or #confirm-btn")
	}
}
