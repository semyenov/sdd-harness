package ctxclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestExtractTaskSummaryFromProposal(t *testing.T) {
	t.Parallel()
	raw := strings.Join([]string{
		"---",
		"wave: 1",
		"depends_on: []",
		"owned_paths:",
		"  - internal/ctxclient/checkpoint.go",
		"---",
		"# Proposal: Автозаполнение описания задачи (demo-change)",
		"",
		"## Why",
		"",
		"Сейчас описание задачи остается пустым после старта.",
		"",
		"## What Changes",
		"",
		"- Автоматически обновлять описание при чекпоинте.",
		"",
		"## Impact",
		"",
		"- Задачи сразу понятны в Web UI.",
	}, "\n")

	title, desc := extractTaskSummaryFromProposal(raw, "demo-change")
	if title != "Автозаполнение описания задачи" {
		t.Fatalf("unexpected title: %q", title)
	}
	if strings.Contains(desc, "owned_paths") || strings.Contains(desc, "wave:") {
		t.Fatalf("description must not include YAML frontmatter: %q", desc)
	}
	if !strings.Contains(desc, "Сейчас описание задачи остается пустым") || !strings.Contains(desc, "Автоматически обновлять описание") {
		t.Fatalf("unexpected description: %q", desc)
	}
}

func TestSyncTaskSummaryFromProposalBestEffort(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	changeSlug := "demo-change"
	propDir := filepath.Join(dir, "openspec", "changes", changeSlug)
	if err := os.MkdirAll(propDir, 0o755); err != nil {
		t.Fatal(err)
	}
	propMD := "# Proposal: Понятное название задачи (demo-change)\n\n## Why\n\nНужно заполнить описание.\n"
	if err := os.WriteFile(filepath.Join(propDir, "proposal.md"), []byte(propMD), 0o644); err != nil {
		t.Fatal(err)
	}

	// Case 1: empty description + slug title -> PATCH called
	var patchCalled bool
	var gotPatch PatchTaskRequest
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/tasks/task-1" {
			_ = json.NewEncoder(w).Encode(map[string]any{"task": contracts.Task{
				ID:       "task-1",
				Title:    changeSlug,
				Revision: 3,
			}})
			return
		}
		if r.Method == http.MethodPatch && r.URL.Path == "/api/v1/tasks/task-1" {
			patchCalled = true
			_ = json.NewDecoder(r.Body).Decode(&gotPatch)
			_ = json.NewEncoder(w).Encode(contracts.Task{ID: "task-1", Revision: 4})
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/tasks/task-2" {
			_ = json.NewEncoder(w).Encode(map[string]any{"task": contracts.Task{
				ID:          "task-2",
				Title:       "Ручной заголовок",
				Description: "Ручное описание",
				Revision:    5,
			}})
			return
		}
		if r.Method == http.MethodPatch && r.URL.Path == "/api/v1/tasks/task-2" {
			t.Errorf("PATCH must not be called when task already has custom title and description")
		}
	}))
	defer ts.Close()

	client := New(ts.URL, "tok")
	syncTaskSummaryFromProposalBestEffort(context.Background(), client, dir, changeSlug, "task-1")
	if !patchCalled {
		t.Fatalf("expected PATCH /api/v1/tasks/task-1 to be called")
	}
	if gotPatch.ExpectedRevision != 3 || gotPatch.Title == nil || *gotPatch.Title != "Понятное название задачи" || gotPatch.Description == nil || !strings.Contains(*gotPatch.Description, "Нужно заполнить описание.") {
		t.Fatalf("unexpected patch payload: %+v", gotPatch)
	}

	// Case 2: already filled manually -> PATCH not called
	syncTaskSummaryFromProposalBestEffort(context.Background(), client, dir, changeSlug, "task-2")
}
