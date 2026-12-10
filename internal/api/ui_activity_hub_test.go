package api

import (
	"net/http"
	"os"
	"sort"
	"strings"
	"testing"
)

func TestUIActivityHubNavAndTabs(t *testing.T) {
	ts, _, adminToken := newSimplifyWebUITestServer(t)
	cookie, _ := actorLoginCookieSession(t, ts, adminToken)
	cookies := []*http.Cookie{cookie}

	for _, tc := range []struct {
		path          string
		wantActiveTab string
	}{
		{path: "/timeline", wantActiveTab: `href="/timeline"`},
		{path: "/events", wantActiveTab: `href="/events"`},
	} {
		code, _, body := editorialGetHTML(t, ts, tc.path, cookies)
		if code != http.StatusOK {
			t.Fatalf("GET %s status=%d", tc.path, code)
		}

		// Extract sidebar <aside ...>...</aside>.
		asideStart := strings.Index(body, `<aside`)
		asideEnd := strings.Index(body, `</aside>`)
		if asideStart < 0 || asideEnd <= asideStart {
			t.Fatalf("GET %s missing sidebar <aside>", tc.path)
		}
		sidebar := body[asideStart:asideEnd]

		if !strings.Contains(sidebar, `id="ctx-nav-timeline" href="/timeline"`) {
			t.Fatalf("GET %s sidebar missing unified Activity link to /timeline", tc.path)
		}
		if !strings.Contains(sidebar, `>Активность</span>`) {
			t.Fatalf("GET %s sidebar missing label Активность", tc.path)
		}
		if strings.Contains(sidebar, `href="/events"`) {
			t.Fatalf("GET %s sidebar must not contain separate /events link", tc.path)
		}

		// Both /timeline and /events render the unified Activity Hub tab switcher.
		if !strings.Contains(body, `id="activity-hub-tabs"`) {
			t.Fatalf("GET %s missing #activity-hub-tabs switcher", tc.path)
		}
		for _, want := range []string{`Вехи и решения`, `Аудит-лог`, `href="/timeline"`, `href="/events"`, `aria-current="page"`} {
			if !strings.Contains(body, want) {
				t.Fatalf("GET %s missing %q in Activity Hub tabs", tc.path, want)
			}
		}
		_ = tc.wantActiveTab
	}
}

func TestTemplUICleanupOnlyUsedPackagesAndScriptsRemain(t *testing.T) {
	entries, err := os.ReadDir("views/ui")
	if err != nil {
		t.Fatalf("read views/ui: %v", err)
	}
	var got []string
	for _, e := range entries {
		if e.IsDir() {
			got = append(got, e.Name())
		}
	}
	sort.Strings(got)
	want := []string{"badge", "button", "card", "icon", "input"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("views/ui packages = %v, want %v", got, want)
	}

	// Ensure dead component scripts are gone while core and input scripts remain.
	for _, mustExist := range []string{
		"templates/ui/00_core.js",
		"templates/ui/99_boot.js",
		"templates/ui/input.js",
		"templates/ui/input.min.js",
	} {
		if _, err := os.Stat(mustExist); err != nil {
			t.Fatalf("expected %s to exist: %v", mustExist, err)
		}
	}
	for _, mustBeRemoved := range []string{
		"templates/ui/collapsible.js",
		"templates/ui/dialog.js",
		"templates/ui/popover.js",
		"templates/ui/selectbox.js",
		"templates/ui/tabs.js",
		"templates/ui/toast.js",
		"templates/ui/floating_ui_core.js",
	} {
		if _, err := os.Stat(mustBeRemoved); !os.IsNotExist(err) {
			t.Fatalf("expected unused script %s to be removed", mustBeRemoved)
		}
	}
}
