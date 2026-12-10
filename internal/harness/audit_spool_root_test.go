package harness

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestAuditSpoolRootRejectsPathTraversal(t *testing.T) {
	stateDir := t.TempDir()
	sp, err := OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}

	err = sp.WritePendingMarker(PendingActionMarker{
		ActionID:  "../escape",
		SessionID: "sess-1",
		ActorID:   "actor-1",
		AgentKind: "codex",
		Phase:     contracts.PhaseImplement,
		HookEvent: "pre_tool_use",
	})
	if err == nil {
		t.Fatal("expected WritePendingMarker to reject path traversal ActionID")
	}

	escapedPath := filepath.Join(sp.rootDir, "escape.json")
	if _, statErr := os.Stat(escapedPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected no file outside markersDir at %s, stat err=%v", escapedPath, statErr)
	}
}

func TestAuditSpoolRootRejectsMarkerSymlinkEscape(t *testing.T) {
	stateDir := t.TempDir()
	sp, err := OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}

	outsideFile := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outsideFile, []byte(`{"action_id":"a1","session_id":"sess-1"}`+"\n"), 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	symlinkPath := filepath.Join(sp.markersDir, "evil.json")
	if err := os.Symlink(outsideFile, symlinkPath); err != nil {
		t.Fatalf("create symlink: %v", err)
	}

	if _, err := sp.UnresolvedMarkers(); err == nil {
		t.Fatal("expected UnresolvedMarkers to reject symlink escaping markersDir")
	}

	sp.ScanUnresolvedMarkers()
	blocked, reason := sp.CheckGateBlocked("sess-1")
	if !blocked {
		t.Fatalf("expected ScanUnresolvedMarkers to fail closed on symlink escape, got blocked=false")
	}
	if reason == "" {
		t.Fatal("expected non-empty fail-closed block reason")
	}
}

func TestAuditSpoolRootRejectsEventSymlinkEscape(t *testing.T) {
	stateDir := t.TempDir()
	sp, err := OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}

	outsideFile := filepath.Join(t.TempDir(), "outside_event.json")
	if err := os.WriteFile(outsideFile, []byte(`{"event_id":"e1","payload_hash":"h1","payload":{}}`+"\n"), 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	symlinkPath := filepath.Join(sp.eventsDir, "00000000000000000001_evil.json")
	if err := os.Symlink(outsideFile, symlinkPath); err != nil {
		t.Fatalf("create symlink: %v", err)
	}

	flushed, err := sp.FlushOnce(context.Background(), nil, "http://127.0.0.1:1", "tok", 10)
	if err == nil {
		t.Fatalf("expected FlushOnce to reject symlink escaping eventsDir, got flushed=%d", flushed)
	}
}
