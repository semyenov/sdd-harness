package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alecthomas/kong"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestAgentStartRequiresNonEmptyWhy(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	repoDir := t.TempDir()

	// 1. Отсутствие --why отклоняется парсером Kong до выполнения.
	var cli CLI
	parser, err := kong.New(&cli, kong.Exit(func(int) {}))
	if err != nil {
		t.Fatalf("kong.New: %v", err)
	}
	if _, err := parser.Parse([]string{"agent", "start", "demo-feature", "--repo", repoDir}); err == nil {
		t.Fatalf("expected error when --why is omitted")
	}

	// 2. Пробельный --why отклоняется в Run до создания worktree и сетевых вызовов.
	var out, errBuf bytes.Buffer
	cli = CLI{
		URL:    "http://127.0.0.1:1",
		Token:  "tok",
		out:    &out,
		errOut: &errBuf,
	}
	cmd := &AgentStartCmd{
		Slug: "demo-feature",
		Why:  "   \t\n  ",
		Repo: repoDir,
	}
	if err := cmd.Run(&cli); err == nil || !strings.Contains(err.Error(), "--why") {
		t.Fatalf("expected --why validation error, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(repoDir, "openspec", "changes", "demo-feature")); !os.IsNotExist(statErr) {
		t.Fatalf("openspec change dir should not be created on invalid --why")
	}
}

func TestAgentProposeAndProposalCreateCanonicalURLAndBodyValidation(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	tmp := t.TempDir()

	bodyFile := filepath.Join(tmp, "proposal.md")
	if err := os.WriteFile(bodyFile, []byte("Содержимое из файла"), 0o644); err != nil {
		t.Fatalf("write body file: %v", err)
	}

	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/proposals" {
			requests++
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(store.ProposalRecord{
				ID:         "prop-123",
				Kind:       contracts.ProposalDecision,
				Status:     contracts.ProposalPending,
				Title:      "Заголовок",
				BodyText:   "Описание",
				BlobSHA256: "abcdef1234567890abcdef1234567890",
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	newCLI := func() (*CLI, *bytes.Buffer) {
		var out bytes.Buffer
		return &CLI{
			URL:    srv.URL,
			Token:  "tok",
			out:    &out,
			errOut: &bytes.Buffer{},
		}, &out
	}

	// 1. Без --body и без --body-file -> ошибка до HTTP.
	cli, _ := newCLI()
	if err := (&AgentProposeCmd{Title: "Заголовок", Dir: tmp}).Run(cli); err == nil {
		t.Fatalf("expected error for AgentProposeCmd without body")
	}
	if err := (&ProposalCreateCmd{Title: "Заголовок", Kind: "decision", Dir: tmp}).Run(cli); err == nil {
		t.Fatalf("expected error for ProposalCreateCmd without body")
	}
	// 2. Одновременно --body и --body-file -> ошибка до HTTP.
	if err := (&AgentProposeCmd{Title: "Заголовок", Body: "x", BodyFile: bodyFile, Dir: tmp}).Run(cli); err == nil {
		t.Fatalf("expected error for AgentProposeCmd with both --body and --body-file")
	}
	if err := (&ProposalCreateCmd{Title: "Заголовок", Kind: "decision", Body: "x", BodyFile: bodyFile, Dir: tmp}).Run(cli); err == nil {
		t.Fatalf("expected error for ProposalCreateCmd with both --body and --body-file")
	}
	if requests != 0 {
		t.Fatalf("expected 0 HTTP requests on validation errors, got %d", requests)
	}

	expectedURL := srv.URL + "/proposals/prop-123"

	// 3. Текстовый вывод обеих команд содержит канонический URL <baseURL>/proposals/<id>.
	cli, out := newCLI()
	if err := (&AgentProposeCmd{Title: "Заголовок", Kind: "decision", Body: "Описание", Dir: tmp}).Run(cli); err != nil {
		t.Fatalf("AgentProposeCmd text: %v", err)
	}
	if !strings.Contains(out.String(), expectedURL) {
		t.Fatalf("AgentProposeCmd output missing canonical URL %q: %s", expectedURL, out.String())
	}

	cli, out = newCLI()
	if err := (&ProposalCreateCmd{Title: "Заголовок", Kind: "decision", BodyFile: bodyFile, Dir: tmp}).Run(cli); err != nil {
		t.Fatalf("ProposalCreateCmd text: %v", err)
	}
	if !strings.Contains(out.String(), expectedURL) {
		t.Fatalf("ProposalCreateCmd output missing canonical URL %q: %s", expectedURL, out.String())
	}

	// 4. Режим --json обеих команд содержит поле url и поля ProposalRecord.
	for _, tc := range []struct {
		name string
		run  func(*CLI) error
	}{
		{
			name: "agent propose --json",
			run: func(c *CLI) error {
				return (&AgentProposeCmd{Title: "Заголовок", Kind: "decision", Body: "Описание", Dir: tmp, JSON: true}).Run(c)
			},
		},
		{
			name: "agent proposal create --json",
			run: func(c *CLI) error {
				return (&ProposalCreateCmd{Title: "Заголовок", Kind: "decision", Body: "Описание", Dir: tmp, JSON: true}).Run(c)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, buf := newCLI()
			if err := tc.run(c); err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			var got map[string]any
			if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
				t.Fatalf("invalid json: %v (%s)", err, buf.String())
			}
			if got["url"] != expectedURL {
				t.Fatalf("url=%v, want %q", got["url"], expectedURL)
			}
			if got["id"] != "prop-123" || got["status"] != "pending" || got["blob_sha256"] != "abcdef1234567890abcdef1234567890" {
				t.Fatalf("unexpected ProposalRecord fields: %+v", got)
			}
		})
	}
}

func TestAgentProposalWaitScenarios(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())

	t.Run("approved via SSE", func(t *testing.T) {
		var (
			mu     sync.Mutex
			status = contracts.ProposalPending
		)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/proposals/prop-123":
				mu.Lock()
				st := status
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(store.ProposalRecord{
					ID:     "prop-123",
					Kind:   contracts.ProposalDecision,
					Status: st,
					Title:  "Use PG17",
				})
			case "/api/v1/events":
				w.Header().Set("Content-Type", "text/event-stream")
				fl, _ := w.(http.Flusher)
				mu.Lock()
				status = contracts.ProposalApproved
				mu.Unlock()
				ev := contracts.Event{
					Kind:     contracts.EventProposalApproved,
					EntityID: "prop-123",
				}
				raw, _ := json.Marshal(ev)
				fmt.Fprintf(w, "id: 1\nevent: message\ndata: %s\n\n", raw)
				if fl != nil {
					fl.Flush()
				}
				<-r.Context().Done()
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		var out bytes.Buffer
		cli := &CLI{URL: srv.URL, Token: "tok", out: &out, errOut: &bytes.Buffer{}}
		cmd := &AgentProposalWaitCmd{ID: "prop-123", Timeout: 5 * time.Second}
		if err := cmd.Run(cli); err != nil {
			t.Fatalf("expected exit 0 on approved, got %v", err)
		}
		if !strings.Contains(out.String(), srv.URL+"/proposals/prop-123") {
			t.Fatalf("expected canonical URL in output, got: %s", out.String())
		}
	})

	t.Run("rejected with reason text and json", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v1/proposals/prop-rej" {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(store.ProposalRecord{
					ID:     "prop-rej",
					Kind:   contracts.ProposalNote,
					Status: contracts.ProposalRejected,
					Title:  "Draft",
					Reason: "Недостаточно обоснования",
				})
				return
			}
			http.NotFound(w, r)
		}))
		defer srv.Close()

		// Text mode
		var out bytes.Buffer
		cli := &CLI{URL: srv.URL, Token: "tok", out: &out, errOut: &bytes.Buffer{}}
		err := (&AgentProposalWaitCmd{ID: "prop-rej", Timeout: 2 * time.Second}).Run(cli)
		if err == nil || !strings.Contains(err.Error(), "Недостаточно обоснования") {
			t.Fatalf("expected rejection error with reason, got %v", err)
		}

		// JSON mode
		out.Reset()
		err = (&AgentProposalWaitCmd{ID: "prop-rej", Timeout: 2 * time.Second, JSON: true}).Run(cli)
		if err == nil || !strings.Contains(err.Error(), "Недостаточно обоснования") {
			t.Fatalf("expected rejection error in JSON mode, got %v", err)
		}
		var got map[string]any
		if jErr := json.Unmarshal(out.Bytes(), &got); jErr != nil {
			t.Fatalf("expected JSON on stdout for rejected --json, got %v (%s)", jErr, out.String())
		}
		if got["status"] != "rejected" || got["reason"] != "Недостаточно обоснования" || got["url"] != srv.URL+"/proposals/prop-rej" {
			t.Fatalf("unexpected JSON payload: %+v", got)
		}
	})

	t.Run("already approved fast path json", func(t *testing.T) {
		var sseHits int
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/proposals/prop-done":
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(store.ProposalRecord{
					ID:     "prop-done",
					Kind:   contracts.ProposalDecision,
					Status: contracts.ProposalApproved,
					Title:  "Done",
				})
			case "/api/v1/events":
				sseHits++
				http.NotFound(w, r)
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		var out bytes.Buffer
		cli := &CLI{URL: srv.URL, Token: "tok", out: &out, errOut: &bytes.Buffer{}}
		if err := (&AgentProposalWaitCmd{ID: "prop-done", Timeout: 2 * time.Second, JSON: true}).Run(cli); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if sseHits != 0 {
			t.Fatalf("expected no SSE connection for already-approved proposal, got %d", sseHits)
		}
		var got map[string]any
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("invalid json: %v", err)
		}
		if got["url"] != srv.URL+"/proposals/prop-done" || got["status"] != "approved" {
			t.Fatalf("unexpected JSON: %+v", got)
		}
	})

	t.Run("timeout on pending", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/proposals/prop-pend":
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(store.ProposalRecord{
					ID:     "prop-pend",
					Kind:   contracts.ProposalNote,
					Status: contracts.ProposalPending,
					Title:  "Pending",
				})
			case "/api/v1/events":
				w.Header().Set("Content-Type", "text/event-stream")
				<-r.Context().Done()
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		cli := &CLI{URL: srv.URL, Token: "tok", out: &bytes.Buffer{}, errOut: &bytes.Buffer{}}
		err := (&AgentProposalWaitCmd{ID: "prop-pend", Timeout: 150 * time.Millisecond}).Run(cli)
		if err == nil || !strings.Contains(err.Error(), "таймаут") {
			t.Fatalf("expected timeout error, got %v", err)
		}
	})

	t.Run("not found fails immediately", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, `{"detail":"proposal not found"}`, http.StatusNotFound)
		}))
		defer srv.Close()

		cli := &CLI{URL: srv.URL, Token: "tok", out: &bytes.Buffer{}, errOut: &bytes.Buffer{}}
		start := time.Now()
		err := (&AgentProposalWaitCmd{ID: "unknown-id", Timeout: 10 * time.Second}).Run(cli)
		if err == nil {
			t.Fatalf("expected 404 error, got nil")
		}
		if time.Since(start) > 2*time.Second {
			t.Fatalf("expected immediate 404 failure, took %s", time.Since(start))
		}
	})
}
