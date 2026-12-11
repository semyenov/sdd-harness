package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func readUIModuleSource(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("templates", "ui", name))
	if err != nil {
		t.Fatalf("read templates/ui/%s: %v", name, err)
	}
	return string(raw)
}

func TestHxBoostSSERefreshUsesLiveMainElAndReconcilesScope(t *testing.T) {
	src := readUIModuleSource(t, "30_sse_refresh.js")

	// Must not cache mainEl or toast once at module/top level.
	cachedMainRe := regexp.MustCompile(`(?m)^\s*(?:const|let|var)\s+mainEl\s*=\s*document\.querySelector\("main\[data-stream-epoch\]"\)`)
	if cachedMainRe.MatchString(src) {
		t.Fatalf("30_sse_refresh.js must not cache top-level mainEl reference across hx-boost swaps")
	}
	cachedToastRe := regexp.MustCompile(`(?m)^\s*(?:const|let|var)\s+toast\s*=\s*document\.getElementById\("ctx-sse-toast"\)`)
	if cachedToastRe.MatchString(src) {
		t.Fatalf("30_sse_refresh.js must not cache top-level toast reference across hx-boost swaps")
	}

	for _, want := range []string{
		`function getStreamMainEl()`,
		`document.querySelector("main[data-stream-epoch]")`,
		`function getSSEToastEl()`,
		`document.getElementById("ctx-sse-toast")`,
		`function resolveActiveScope(`,
		`function closeBroadcastChannel()`,
		`bc.close()`,
		`function openBroadcastChannel()`,
		`new BroadcastChannel("sdd-sse-v1:" + scopeKey)`,
		`function syncSSEStreamFromDOM()`,
		`activeScope = nextScope`,
		`scopeKey = nextScopeKey`,
		`epoch = nextEpoch`,
		`cursor = nextCursor`,
		`openBroadcastChannel()`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("30_sse_refresh.js missing live mainEl / scope reconciliation token %q", want)
		}
	}

	// Verify SSR preserves hx-boost="true" on sidebar nav and emits distinct live data-active-scope on <main>.
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "org-a/repo-a", ProjectID: "alpha"})
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "org-b/repo-b", ProjectID: "beta"})
	if _, err := repo.CreateActor(ctx, "dev-1", "Dev One", contracts.RoleAdmin, store.HashToken("tok-hx-dev1")); err != nil {
		t.Fatalf("CreateActor: %v", err)
	}
	handler, _ := NewRouter(Dependencies{Repo: repo})
	ts := httptest.NewServer(handler)
	defer ts.Close()
	cookie, _ := actorLoginCookieSession(t, ts, "tok-hx-dev1")
	cookies := []*http.Cookie{cookie}

	codeA, _, bodyA := editorialGetHTML(t, ts, "/inbox?repo=org-a/repo-a", cookies)
	if codeA != http.StatusOK {
		t.Fatalf("GET /inbox?repo=org-a/repo-a status=%d", codeA)
	}
	if !strings.Contains(bodyA, `aria-label="Разделы" hx-boost="true"`) {
		t.Fatalf("sidebar nav missing hx-boost=\"true\" attribute")
	}
	if !strings.Contains(bodyA, `data-active-scope="org-a/repo-a"`) {
		t.Fatalf("expected live <main> to carry data-active-scope=\"org-a/repo-a\"")
	}

	codeB, _, bodyB := editorialGetHTML(t, ts, "/tasks?repo=org-b/repo-b", cookies)
	if codeB != http.StatusOK {
		t.Fatalf("GET /tasks?repo=org-b/repo-b status=%d", codeB)
	}
	if !strings.Contains(bodyB, `data-active-scope="org-b/repo-b"`) {
		t.Fatalf("expected live <main> on /tasks to carry data-active-scope=\"org-b/repo-b\"")
	}
}

func TestHxBoostSSERefreshPreservesStreamOnSameScopeAndEpoch(t *testing.T) {
	src := readUIModuleSource(t, "30_sse_refresh.js")

	for _, want := range []string{
		`if (initialized && nextScopeKey === scopeKey && nextEpoch === epoch)`,
		`if (nextCursor > cursor)`,
		`cursor = nextCursor`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("30_sse_refresh.js missing same-scope preservation check %q", want)
		}
	}
}

func TestHxBoostSSERefreshHooksAfterSwapAndHistoryRestore(t *testing.T) {
	src := readUIModuleSource(t, "30_sse_refresh.js")

	for _, want := range []string{
		`document.addEventListener("htmx:afterSwap", syncSSEStreamFromDOM)`,
		`document.addEventListener("htmx:historyRestore", syncSSEStreamFromDOM)`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("30_sse_refresh.js missing document HTMX hook %q", want)
		}
	}
}

func TestHxBoostSSERefreshHaltsCleanlyWhenMainMissing(t *testing.T) {
	src := readUIModuleSource(t, "30_sse_refresh.js")

	idx := strings.Index(src, `if (!liveMain || !liveToast)`)
	if idx < 0 {
		t.Fatalf("30_sse_refresh.js missing guard for absent liveMain or liveToast")
	}
	block := src[idx:]
	if end := strings.Index(block, "return;"); end > 0 {
		block = block[:end+len("return;")]
	}
	for _, want := range []string{
		`streamGeneration += 1`,
		`abortStream()`,
		`closeBroadcastChannel()`,
		`initialized = false`,
	} {
		if !strings.Contains(block, want) {
			t.Errorf("30_sse_refresh.js missing cleanup %q when main/toast absent", want)
		}
	}
}

func TestHxBoostSSERefreshGuardsStaleGenerationCallbacks(t *testing.T) {
	src := readUIModuleSource(t, "30_sse_refresh.js")

	for _, want := range []string{
		`let streamGeneration = 0`,
		`streamGeneration += 1`,
		`if (boundGen !== streamGeneration || bc !== channel) return;`,
		`if (gen !== streamGeneration`,
		`if (targetGen !== streamGeneration`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("30_sse_refresh.js missing streamGeneration guard %q", want)
		}
	}
}

func TestHxBoostBootWidgetsBoundOnDocumentForSwapAndHistory(t *testing.T) {
	boot := readUIModuleSource(t, "99_boot.js")
	docUI := readUIModuleSource(t, "60_doc_ui.js")

	if strings.Contains(boot, "document.body.addEventListener") {
		t.Fatalf("99_boot.js must not bind listeners on document.body")
	}
	for _, want := range []string{
		`function reinitBootWidgets()`,
		`initArchPanZoom()`,
		`initCodeCopyButtons()`,
		`initNotificationCenter()`,
		`document.addEventListener("htmx:afterSwap", reinitBootWidgets)`,
		`document.addEventListener("htmx:historyRestore", reinitBootWidgets)`,
	} {
		if !strings.Contains(boot, want) {
			t.Errorf("99_boot.js missing document-level reinit wiring %q", want)
		}
	}
	// Preserve idempotency guards in 60_doc_ui.js.
	for _, want := range []string{
		`svg.dataset.panZoomInit === "1"`,
		`pre.dataset.copyBound === "1"`,
	} {
		if !strings.Contains(docUI, want) {
			t.Errorf("60_doc_ui.js missing idempotency guard %q", want)
		}
	}
}

func TestHxBoostNotificationCenterCleansUpDocumentListeners(t *testing.T) {
	src := readUIModuleSource(t, "70_notifications.js")

	for _, want := range []string{
		`let notifDocClickHandler = null`,
		`let notifDocKeydownHandler = null`,
		`function cleanupNotificationCenterListeners()`,
		`document.removeEventListener("click", notifDocClickHandler)`,
		`document.removeEventListener("keydown", notifDocKeydownHandler)`,
		`if (rootEl.dataset.notifBound === "1") return;`,
		`if (!rootEl.isConnected) return;`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("70_notifications.js missing listener cleanup / guard %q", want)
		}
	}

	// Verify partial-swap idempotency guard runs before cleanup of existing bound listeners,
	// while missing rootEl cleans up stale listeners immediately.
	missingIdx := strings.Index(src, `if (!rootEl) {`)
	boundIdx := strings.Index(src, `if (rootEl.dataset.notifBound === "1") return;`)
	if missingIdx < 0 || boundIdx < 0 || missingIdx >= boundIdx {
		t.Fatalf("70_notifications.js must handle !rootEl cleanup before checking rootEl.dataset.notifBound")
	}
	missingBlock := src[missingIdx:boundIdx]
	if !strings.Contains(missingBlock, `cleanupNotificationCenterListeners()`) || !strings.Contains(missingBlock, `window.__sddOnSSENotification = null`) {
		t.Fatalf("70_notifications.js !rootEl branch must clean up listeners and clear __sddOnSSENotification")
	}
}

func TestHxBoostNoDocumentBodyListenersInUIModules(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join("templates", "ui"))
	if err != nil {
		t.Fatalf("read templates/ui: %v", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".js") {
			continue
		}
		src := readUIModuleSource(t, entry.Name())
		if strings.Contains(src, "document.body.addEventListener") {
			t.Errorf("templates/ui/%s must not attach listeners to document.body", entry.Name())
		}
	}
	if strings.Contains(UIEnhanceJS(), "document.body.addEventListener") {
		t.Fatalf("assembled ui_enhance.js must not contain document.body.addEventListener")
	}
}
