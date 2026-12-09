package api

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/api/views"
)

func TestAvatarVariantsAndCSP(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		variant     string
		label       string
		size        string
		wantText    string
		wantVariant string
		wantClasses []string
	}{
		{
			name:        "human",
			variant:     "human",
			label:       "АС",
			size:        "sm",
			wantText:    "АС",
			wantVariant: `data-avatar-variant="human"`,
			wantClasses: []string{"bg-surface", "text-text-strong", "border-border", "w-7", "h-7"},
		},
		{
			name:        "agent",
			variant:     "agent",
			label:       "",
			size:        "md",
			wantText:    "AI",
			wantVariant: `data-avatar-variant="agent"`,
			wantClasses: []string{"bg-accent-soft", "text-accent", "border-accent-border", "w-8", "h-8"},
		},
		{
			name:        "system",
			variant:     "system",
			label:       "",
			size:        "md",
			wantText:    "L0",
			wantVariant: `data-avatar-variant="system"`,
			wantClasses: []string{"bg-surface", "text-muted", "border-border", "w-8", "h-8"},
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			if err := views.Avatar(tc.variant, tc.label, tc.size).Render(context.Background(), &buf); err != nil {
				t.Fatalf("render Avatar(%s): %v", tc.variant, err)
			}
			html := buf.String()
			if !strings.Contains(html, tc.wantVariant) {
				t.Errorf("Avatar(%s) missing %s: %s", tc.variant, tc.wantVariant, html)
			}
			if !strings.Contains(html, ">"+tc.wantText+"<") {
				t.Errorf("Avatar(%s) missing text %q: %s", tc.variant, tc.wantText, html)
			}
			for _, cls := range tc.wantClasses {
				if !strings.Contains(html, cls) {
					t.Errorf("Avatar(%s) missing class %q: %s", tc.variant, cls, html)
				}
			}
			if strings.Contains(html, "style=") {
				t.Errorf("Avatar(%s) must not contain inline style=: %s", tc.variant, html)
			}
			if strings.Contains(html, "http://") {
				t.Errorf("Avatar(%s) must not contain http://: %s", tc.variant, html)
			}
		})
	}
}

func TestTopNavSwitchAndAvatarCSP(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	err := views.TopNav("inbox", views.NavShell{
		ActorID:   "alex",
		ActorName: "Alex Semenov",
		CSRFToken: "tok",
	}).Render(context.Background(), &buf)
	if err != nil {
		t.Fatalf("render TopNav: %v", err)
	}
	html := buf.String()

	required := []string{
		`id="tg-notif-push-toggle"`,
		`role="switch"`,
		`aria-checked="false"`,
		`data-notif-push-track="true"`,
		`data-notif-push-thumb="true"`,
		`data-avatar-variant="human"`,
	}
	for _, needle := range required {
		if !strings.Contains(html, needle) {
			t.Errorf("TopNav missing %q", needle)
		}
	}
	if strings.Contains(html, "style=") {
		t.Errorf("TopNav must not contain inline style=")
	}
	if strings.Contains(html, "http://") {
		t.Errorf("TopNav must not contain http://")
	}
}

func TestTemplatesWave2AvatarSwitchAndCSP(t *testing.T) {
	t.Parallel()

	files := map[string][]string{
		"templates/team.html": {
			`data-avatar-variant="human"`,
			"bg-surface text-text-strong border-border",
		},
		"templates/thread.html": {
			`data-avatar-variant=`,
			`id="reply-kind" type="checkbox" role="switch"`,
			`class="sr-only peer"`,
			"peer-checked:bg-accent",
		},
		"templates/action_page.html": {
			`data-avatar-variant="human"`,
			"bg-surface text-text-strong border-border",
		},
	}

	for path, needles := range files {
		raw, err := templateFS.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		content := string(raw)
		for _, needle := range needles {
			if !strings.Contains(content, needle) {
				t.Errorf("%s missing %q", path, needle)
			}
		}
		if strings.Contains(content, "style=") {
			t.Errorf("%s must not contain inline style=", path)
		}
		if strings.Contains(content, "http://") {
			t.Errorf("%s must not contain http://", path)
		}
	}
}

func TestCmdkQuickActionsInUIEnhanceJS(t *testing.T) {
	t.Parallel()

	raw, err := templateFS.ReadFile("templates/ui_enhance.js")
	if err != nil {
		t.Fatalf("read ui_enhance.js: %v", err)
	}
	js := string(raw)

	required := []string{
		`appendCmdkGroup(cmdkList, "Действия", actionItems, cmdk, q)`,
		`Сменить тему (светлая / тёмная / система)`,
		`action: "theme:cycle"`,
		`function cycleTheme()`,
		`Открыть Таймлайн`,
		`href: "/timeline"`,
		`Открыть Входящие`,
		`href: "/inbox"`,
		`Открыть Предложения`,
		`href: "/proposals"`,
		`pushBtn.setAttribute("aria-checked"`,
	}
	for _, needle := range required {
		if !strings.Contains(js, needle) {
			t.Errorf("ui_enhance.js missing %q", needle)
		}
	}
}
