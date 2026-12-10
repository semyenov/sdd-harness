package api

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestTasksWaveGraph_AuthAndModes(t *testing.T) {
	providerCalled := false
	ts, repo := setupWebAPITestServer(t, func(d *Dependencies) {
		d.WavePlanProvider = func(context.Context) (openspec.WavePlanReport, error) {
			providerCalled = true
			return openspec.WavePlanReport{
				Waves: []openspec.WaveNodeReport{
					{
						Change:     "change-a",
						Wave:       1,
						OwnedPaths: []string{"internal/api/**"},
						Ready:      true,
					},
					{
						Change:     "change-b",
						Wave:       2,
						OwnedPaths: []string{"cmd/ctx-serve/**"},
						DependsOn:  []string{"change-a"},
						BlockedBy:  []string{"change-a"},
						Ready:      false,
					},
				},
			}, nil
		}
	})

	if _, err := repo.CreateTask(context.Background(), store.CreateTaskInput{
		Title:       "Wave graph task",
		Description: "Task description",
		Status:      contracts.TaskStatusInProgress,
		CreatedBy:   "dev-1",
	}); err != nil {
		t.Fatalf("create task: %v", err)
	}

	t.Run("unauthenticated request to /tasks?view=waves is blocked before reading wave data", func(t *testing.T) {
		providerCalled = false
		resp, err := http.Get(ts.URL + "/tasks?view=waves")
		if err != nil {
			t.Fatalf("GET /tasks?view=waves: %v", err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		body := string(raw)

		if providerCalled {
			t.Fatalf("WavePlanProvider must not be called for unauthenticated requests")
		}
		if strings.Contains(body, "change-a") || strings.Contains(body, "internal/api/**") {
			t.Fatalf("unauthenticated response leaked wave data")
		}
	})

	t.Run("GET /tasks without view preserves list mode and shows waves switch", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/tasks", nil)
		req.Header.Set("Authorization", "Bearer tok-dev")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET /tasks: %v", err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		body := string(raw)

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if !strings.Contains(body, "Wave graph task") {
			t.Fatalf("expected task list item in default /tasks view")
		}
		if !strings.Contains(body, `href="/tasks?view=waves"`) || !strings.Contains(body, "Граф волн") {
			t.Fatalf("expected switch link to /tasks?view=waves")
		}
	})

	t.Run("GET /tasks?view=waves renders SVG graph with waves and dependency arrow", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/tasks?view=waves", nil)
		req.Header.Set("Authorization", "Bearer tok-dev")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET /tasks?view=waves: %v", err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		body := string(raw)

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		for _, want := range []string{
			`<svg class="ctx-arch-svg"`,
			"ВОЛНА 1",
			"ВОЛНА 2",
			"change-a",
			"change-b",
			`marker-end="url(#ctx-arrow)"`,
			"Готова",
			"Заблокирована",
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("expected %q in /tasks?view=waves response", want)
			}
		}
	})
}

func TestTasksWaveGraph_EmptyState(t *testing.T) {
	ts, _ := setupWebAPITestServer(t, func(d *Dependencies) {
		d.WavePlanProvider = nil
	})

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/tasks?view=waves", nil)
	req.Header.Set("Authorization", "Bearer tok-dev")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /tasks?view=waves: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(string(raw), "Активных волн OpenSpec не найдено") {
		t.Fatalf("expected empty state message when no active waves exist")
	}
}

func TestTasksWaveGraph_ConflictsCyclesAndEscaping(t *testing.T) {
	report := openspec.WavePlanReport{
		Waves: []openspec.WaveNodeReport{
			{
				Change:     "wave-alpha",
				Wave:       1,
				OwnedPaths: []string{"internal/api/**"},
				Ready:      true,
			},
			{
				Change:     "wave-beta",
				Wave:       1,
				OwnedPaths: []string{"internal/api/tasks_page.go"},
				Ready:      true,
			},
			{
				Change:              "cycle-a",
				DependsOn:           []string{"cycle-b", "missing-dep"},
				BlockedBy:           []string{"cycle-b"},
				MissingDependencies: []string{"missing-dep"},
				ParseError:          `bad <script>alert("xss")</script> & syntax`,
				Ready:               false,
			},
			{
				Change:    "cycle-b",
				DependsOn: []string{"cycle-a"},
				BlockedBy: []string{"cycle-a"},
				Ready:     false,
			},
		},
		Cycles: [][]string{{"cycle-a", "cycle-b", "cycle-a"}},
		PathOverlaps: []openspec.WavePathOverlap{
			{
				ChangeA: "wave-alpha",
				ChangeB: "wave-beta",
				PathA:   "internal/api/**",
				PathB:   "internal/api/tasks_page.go",
			},
		},
	}

	ts, _ := setupWebAPITestServer(t, func(d *Dependencies) {
		d.WavePlanProvider = func(context.Context) (openspec.WavePlanReport, error) {
			return report, nil
		}
	})

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/tasks?view=waves", nil)
	req.Header.Set("Authorization", "Bearer tok-dev")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /tasks?view=waves: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	body := string(raw)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	for _, want := range []string{
		"ctx-svg-edge-conflict",
		"is-conflict",
		"Конфликт (1)",
		"Пересечения owned_paths",
		"wave-alpha",
		"wave-beta",
		"internal/api/**",
		"internal/api/tasks_page.go",
		"Циклы зависимостей",
		"cycle-a -&gt; cycle-b -&gt; cycle-a",
		"missing-dep",
		`marker-end="url(#ctx-arrow-danger)"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %q in rendered response", want)
		}
	}

	if strings.Contains(body, `<script>alert("xss")</script>`) {
		t.Fatalf("unescaped <script> tag found in response")
	}
	if !strings.Contains(body, "&lt;script&gt;") {
		t.Fatalf("expected escaped script text in response")
	}
}
