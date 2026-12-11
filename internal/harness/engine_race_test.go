package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestEngineSessionBindingNoDataRace(t *testing.T) {
	root := t.TempDir()
	ctxDir := filepath.Join(root, ".ctx")
	if err := os.MkdirAll(ctxDir, 0o755); err != nil {
		t.Fatalf("mkdir .ctx: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "openspec", "changes", "demo", "specs", "harness-daemon-and-hooks"), 0o755); err != nil {
		t.Fatalf("mkdir openspec: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatalf("write config.yaml: %v", err)
	}

	writeSessFile := func(i int) {
		phase := contracts.PhaseImplement
		if i%3 == 0 {
			phase = contracts.PhaseSpec
		} else if i%3 == 1 {
			phase = contracts.PhaseReview
		}
		b := SessionBinding{
			SessionID:      "sess-race",
			ActorID:        fmt.Sprintf("actor-%d", i%4),
			RepoName:       "demo-repo",
			WorktreeRoot:   root,
			Branch:         fmt.Sprintf("feat/race-%d", i%2),
			Phase:          phase,
			SpecID:         fmt.Sprintf("spec-%d", i%3),
			SpecSlug:       "demo",
			SpecSHA256:     fmt.Sprintf("%064x", i+1),
			SpecApproved:   true,
			PinnedSpecPath: "openspec/changes/demo/specs/harness-daemon-and-hooks/spec.md",
			SpecDrifted:    i%2 == 0,
			MaxStopRetries: 2 + (i % 3),
		}
		raw, _ := json.Marshal(b)
		tmp := filepath.Join(ctxDir, fmt.Sprintf("session.json.tmp.%d", i))
		if err := os.WriteFile(tmp, raw, 0o600); err == nil {
			_ = os.Rename(tmp, filepath.Join(ctxDir, "session.json"))
		}
	}
	writeSessFile(0)

	spool, err := OpenAuditSpool(t.TempDir(), "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}
	eng, err := NewEngine(EngineCallbacks{
		AuditSpool: spool,
		OnCheckHubUpdates: func(_ context.Context, _ SessionBinding) (*HubSnapshot, error) {
			return &HubSnapshot{
				Specs: []HubSpecDigest{
					{Slug: "demo", Status: "approved", Revision: 2, ApprovedSHA256: "deadbeef"},
				},
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	sess := eng.resolveSession(root, "sess-race")

	var wg sync.WaitGroup
	const iters = 40

	// Concurrent PreTool / PostTool (triggers handlePreTool, handlePostTool, CheckFileOverlapConflict, matchPendingMarkerOnDisk).
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range iters {
			eng.Handle(context.Background(), hookwire.Request{
				Agent:      hookwire.AgentAgy,
				Event:      hookwire.EventPreTool,
				SessionID:  "sess-race",
				CWD:        root,
				ToolName:   "write_file",
				ToolCallID: fmt.Sprintf("call-%d", i),
				ToolArgs:   map[string]any{"path": filepath.Join(root, "openspec", "changes", "demo", "proposal.md")},
			})
			eng.Handle(context.Background(), hookwire.Request{
				Agent:      hookwire.AgentAgy,
				Event:      hookwire.EventPostTool,
				SessionID:  "sess-race",
				CWD:        root,
				ToolName:   "write_file",
				ToolCallID: fmt.Sprintf("call-miss-%d", i),
				ToolArgs:   map[string]any{"path": filepath.Join(root, "openspec", "changes", "demo", "proposal.md")},
			})
		}
	}()

	// Concurrent SessionStart / BeforeTurn / Stop (triggers handleSessionStart, handleBeforeTurn, handleStop, engine_guidance.go).
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range iters {
			eng.Handle(context.Background(), hookwire.Request{
				Agent:     hookwire.AgentAgy,
				Event:     hookwire.EventSessionStart,
				SessionID: "sess-race",
				CWD:       root,
			})
			eng.Handle(context.Background(), hookwire.Request{
				Agent:     hookwire.AgentAgy,
				Event:     hookwire.EventBeforeTurn,
				SessionID: "sess-race",
				CWD:       root,
				Prompt:    fmt.Sprintf("turn %d", i),
			})
			eng.Handle(context.Background(), hookwire.Request{
				Agent:     hookwire.AgentAgy,
				Event:     hookwire.EventStop,
				SessionID: "sess-race",
				CWD:       root,
			})
		}
	}()

	// Concurrent disk session mutations, MarkContextDelta, SetDefaultActorID, and direct CheckFileOverlapConflict.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range iters {
			writeSessFile(i)
			eng.MarkContextDelta(root, int64(i+1), fmt.Sprintf("delta-%d", i), i%2 == 0)
			eng.SetDefaultActorID(fmt.Sprintf("default-actor-%d", i%3))
			eng.CheckFileOverlapConflict(sess, hookwire.Request{
				ToolName: "write_file",
				ToolArgs: map[string]any{"path": filepath.Join(root, "internal", "app.go")},
			})
		}
	}()

	wg.Wait()
}
