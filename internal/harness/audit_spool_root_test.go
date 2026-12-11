package harness

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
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

func TestReconcileAuditGapSessionDoesNotClearCorruptGlobalLock(t *testing.T) {
	stateDir := t.TempDir()
	sp, err := OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}

	corruptPath := filepath.Join(sp.markersDir, "corrupt.json")
	if err := os.WriteFile(corruptPath, []byte("{not-json"), 0o600); err != nil {
		t.Fatalf("write corrupt marker: %v", err)
	}
	sp.ScanUnresolvedMarkers()

	if blocked, _ := sp.CheckGateBlocked("sess-other"); !blocked {
		t.Fatal("expected globalBlocked after corrupt marker scan")
	}

	if err := sp.ReconcileAuditGap("sess-other", "operator-1", "partial reconcile"); err != nil {
		t.Fatalf("ReconcileAuditGap(session): %v", err)
	}

	if !sp.globalBlocked {
		t.Fatal("expected globalBlocked to remain true while corrupt marker exists on disk")
	}
	if blocked, _ := sp.CheckGateBlocked("sess-other"); !blocked {
		t.Fatal("expected CheckGateBlocked to stay blocked after session-scoped reconcile with corrupt marker")
	}
}

func TestReconcileAuditGapPropagatesRemoveAndStampErrors(t *testing.T) {
	t.Run("stamp_write_failure_preserves_lock", func(t *testing.T) {
		stateDir := t.TempDir()
		sp, err := OpenAuditSpool(stateDir, "")
		if err != nil {
			t.Fatalf("OpenAuditSpool: %v", err)
		}
		if err := sp.WritePendingMarker(PendingActionMarker{
			ActionID:  "act-1",
			SessionID: "sess-1",
			ActorID:   "actor-1",
			AgentKind: "codex",
			Phase:     contracts.PhaseImplement,
			HookEvent: "pre_tool_use",
		}); err != nil {
			t.Fatalf("WritePendingMarker: %v", err)
		}
		sp.ScanUnresolvedMarkers()

		// Place a non-empty directory at the reconciliation stamp path so atomic rename fails deterministically.
		stampDir := sp.reconcileStampPath("")
		if err := os.MkdirAll(stampDir, 0o700); err != nil {
			t.Fatalf("mkdir conflicting stamp dir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(stampDir, "keep"), []byte("x"), 0o600); err != nil {
			t.Fatalf("write keep: %v", err)
		}

		if err := sp.ReconcileAuditGap("", "operator-1", "unlock"); err == nil {
			t.Fatal("expected ReconcileAuditGap to return error when stamp write fails")
		}
		if blocked, _ := sp.CheckGateBlocked("sess-1"); !blocked {
			t.Fatal("expected sess-1 to remain blocked after failed stamp persistence")
		}
		// Marker must still exist on disk because stamp is persisted before marker deletion.
		if _, statErr := os.Stat(filepath.Join(sp.markersDir, "act-1.json")); statErr != nil {
			t.Fatalf("expected marker act-1.json preserved on disk after stamp write failure, stat err=%v", statErr)
		}
	})

	t.Run("marker_remove_failure_preserves_global_lock", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("skipping chmod read-only directory test as root")
		}
		stateDir := t.TempDir()
		sp, err := OpenAuditSpool(stateDir, "")
		if err != nil {
			t.Fatalf("OpenAuditSpool: %v", err)
		}
		if err := os.WriteFile(filepath.Join(sp.markersDir, "corrupt.json"), []byte("{bad"), 0o600); err != nil {
			t.Fatalf("write corrupt marker: %v", err)
		}
		sp.ScanUnresolvedMarkers()
		if !sp.globalBlocked {
			t.Fatal("expected globalBlocked true before chmod")
		}

		if err := os.Chmod(sp.markersDir, 0o500); err != nil {
			t.Fatalf("chmod markersDir 0500: %v", err)
		}
		t.Cleanup(func() {
			_ = os.Chmod(sp.markersDir, 0o700)
		})

		if err := sp.ReconcileAuditGap("", "operator-1", "unlock"); err == nil {
			t.Fatal("expected ReconcileAuditGap to return error when marker removal fails")
		}
		if !sp.globalBlocked {
			t.Fatal("expected globalBlocked to remain true after marker removal error")
		}
		if blocked, _ := sp.CheckGateBlocked("sess-ro"); !blocked {
			t.Fatal("expected sess-ro to remain blocked after marker removal error")
		}
	})
}

func TestReconcileAuditGapWhitespaceAndPureGlobalLockAndStartupCleanup(t *testing.T) {
	t.Run("whitespace_session_id_normalizes_to_global", func(t *testing.T) {
		stateDir := t.TempDir()
		sp, err := OpenAuditSpool(stateDir, "")
		if err != nil {
			t.Fatalf("OpenAuditSpool: %v", err)
		}
		if err := os.WriteFile(filepath.Join(sp.markersDir, "corrupt.json"), []byte("{bad"), 0o600); err != nil {
			t.Fatalf("write corrupt marker: %v", err)
		}
		sp.ScanUnresolvedMarkers()

		if err := sp.ReconcileAuditGap("   ", "operator-1", "whitespace global"); err != nil {
			t.Fatalf("ReconcileAuditGap whitespace: %v", err)
		}
		if sp.globalBlocked {
			t.Fatal("expected whitespace sessionID to normalize to global reconcile and clear globalBlocked")
		}
		entries, err := os.ReadDir(sp.markersDir)
		if err != nil || len(entries) != 0 {
			t.Fatalf("expected all markers removed on whitespace global reconcile, got %d (err=%v)", len(entries), err)
		}
	})

	t.Run("session_reconcile_does_not_clear_pure_global_lock", func(t *testing.T) {
		stateDir := t.TempDir()
		sp, err := OpenAuditSpool(stateDir, "")
		if err != nil {
			t.Fatalf("OpenAuditSpool: %v", err)
		}
		sp.MarkSessionBlocked("", "global post-audit outage")
		if err := sp.ReconcileAuditGap("sess-unrelated", "operator-1", "unrelated session"); err != nil {
			t.Fatalf("ReconcileAuditGap(sess-unrelated): %v", err)
		}
		if !sp.globalBlocked {
			t.Fatal("expected pure globalBlocked lock to remain true after unrelated session reconcile")
		}
		if blocked, _ := sp.CheckGateBlocked("sess-unrelated"); !blocked {
			t.Fatal("expected CheckGateBlocked to stay blocked on pure global lock")
		}
	})

	t.Run("session_reconcile_and_check_gate_clear_startup_marker_blocked", func(t *testing.T) {
		stateDir := t.TempDir()
		sp, err := OpenAuditSpool(stateDir, "")
		if err != nil {
			t.Fatalf("OpenAuditSpool: %v", err)
		}
		if err := sp.WritePendingMarker(PendingActionMarker{
			ActionID:  "act-s1",
			SessionID: "sess-1",
			ActorID:   "actor-1",
			AgentKind: "codex",
			Phase:     contracts.PhaseImplement,
			HookEvent: "pre_tool_use",
		}); err != nil {
			t.Fatalf("WritePendingMarker: %v", err)
		}
		sp.ScanUnresolvedMarkers()
		if !sp.startupMarkerBlocked["sess-1"] {
			t.Fatal("expected startupMarkerBlocked[sess-1] true")
		}
		if err := sp.ReconcileAuditGap("sess-1", "operator-1", "session unlock"); err != nil {
			t.Fatalf("ReconcileAuditGap(sess-1): %v", err)
		}
		if sp.startupMarkerBlocked["sess-1"] {
			t.Fatal("expected startupMarkerBlocked[sess-1] cleared after session reconcile")
		}

		// Also verify CheckGateBlocked global recovery clears startupMarkerBlocked.
		if err := sp.WritePendingMarker(PendingActionMarker{
			ActionID:  "act-s2",
			SessionID: "sess-2",
			ActorID:   "actor-1",
			AgentKind: "codex",
			Phase:     contracts.PhaseImplement,
			HookEvent: "pre_tool_use",
		}); err != nil {
			t.Fatalf("WritePendingMarker s2: %v", err)
		}
		sp.ScanUnresolvedMarkers()
		sp.MarkSessionBlocked("", "global")
		// Simulate external CLI `ctx unlock` reconciling via a separate AuditSpool instance on the same stateDir.
		cliSpool, err := OpenAuditSpool(stateDir, "")
		if err != nil {
			t.Fatalf("OpenAuditSpool cli: %v", err)
		}
		if err := cliSpool.ReconcileAuditGap("", "operator-1", "external unlock"); err != nil {
			t.Fatalf("cli ReconcileAuditGap: %v", err)
		}
		if blocked, reason := sp.CheckGateBlocked("sess-2"); blocked {
			t.Fatalf("expected CheckGateBlocked to recover via global stamp, got reason=%q", reason)
		}
		if len(sp.startupMarkerBlocked) != 0 {
			t.Fatalf("expected startupMarkerBlocked cleared on global CheckGateBlocked recovery, got %v", sp.startupMarkerBlocked)
		}
	})
}

func TestReconcileAuditGapGlobalClearsStartupMarkerBlocked(t *testing.T) {
	stateDir := t.TempDir()
	sp, err := OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}
	if err := sp.WritePendingMarker(PendingActionMarker{
		ActionID:  "act-valid",
		SessionID: "sess-1",
		ActorID:   "actor-1",
		AgentKind: "codex",
		Phase:     contracts.PhaseImplement,
		HookEvent: "pre_tool_use",
	}); err != nil {
		t.Fatalf("WritePendingMarker: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sp.markersDir, "corrupt.json"), []byte("{bad"), 0o600); err != nil {
		t.Fatalf("write corrupt marker: %v", err)
	}
	sp.ScanUnresolvedMarkers()

	if !sp.globalBlocked {
		t.Fatal("expected globalBlocked true after scanning corrupt marker")
	}

	if err := sp.ReconcileAuditGap("", "operator-1", "full operator unlock"); err != nil {
		t.Fatalf("ReconcileAuditGap global: %v", err)
	}

	if sp.globalBlocked {
		t.Fatal("expected globalBlocked to be false after global reconcile")
	}
	if len(sp.startupMarkerBlocked) != 0 {
		t.Fatalf("expected startupMarkerBlocked to be cleared, got %v", sp.startupMarkerBlocked)
	}
	entries, err := os.ReadDir(sp.markersDir)
	if err != nil {
		t.Fatalf("readdir markersDir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected all markers (including corrupt) removed, found %d", len(entries))
	}
	if blocked, reason := sp.CheckGateBlocked("sess-1"); blocked {
		t.Fatalf("expected sess-1 unblocked, got reason=%q", reason)
	}
}

func TestPreToolEnqueueFailureRollsBackExactPendingAction(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("skipping chmod read-only eventsDir test as root")
	}
	stateDir := t.TempDir()
	sp, err := OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}
	wt := t.TempDir()
	eng, err := NewEngine(EngineCallbacks{AuditSpool: sp})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	eng.RegisterSession(SessionBinding{
		SessionID:    "sess-rollback",
		ActorID:      "dev-1",
		RepoName:     "demo",
		WorktreeRoot: wt,
		Branch:       "feat/rollback",
		Phase:        contracts.PhaseImplement,
		SpecSHA256:   "deadbeef",
		SpecApproved: true,
	})

	// First PreTool succeeds and leaves pending action-1 in FIFO queue (empty ToolCallID).
	resp1 := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-rollback",
		CWD:       wt,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": filepath.Join(wt, "a.go")},
	})
	if resp1.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected first PreTool allowed, got %+v", resp1)
	}
	markersBefore, err := sp.UnresolvedMarkers()
	if err != nil || len(markersBefore) != 1 {
		t.Fatalf("expected 1 marker after first PreTool, got %d (err=%v)", len(markersBefore), err)
	}
	action1ID := markersBefore[0].ActionID

	// Make eventsDir read-only so second PreTool writes marker action-2 but fails EnqueueEvent.
	if err := os.Chmod(sp.eventsDir, 0o500); err != nil {
		t.Fatalf("chmod eventsDir 0500: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(sp.eventsDir, 0o700)
	})

	resp2 := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-rollback",
		CWD:       wt,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": filepath.Join(wt, "b.go")},
	})
	if resp2.Decision != hookwire.DecisionDeny || resp2.Status != "audit_unavailable" {
		t.Fatalf("expected second PreTool denied with audit_unavailable, got %+v", resp2)
	}

	// Restore eventsDir and verify action-2 was rolled back while action-1 remains intact on disk and in FIFO queue.
	if err := os.Chmod(sp.eventsDir, 0o700); err != nil {
		t.Fatalf("chmod eventsDir 0700: %v", err)
	}
	markersAfter, err := sp.UnresolvedMarkers()
	if err != nil || len(markersAfter) != 1 || markersAfter[0].ActionID != action1ID {
		t.Fatalf("expected only action-1 (%s) to remain on disk, got %+v (err=%v)", action1ID, markersAfter, err)
	}
	eng.mu.Lock()
	fifoQueue := append([]string(nil), eng.pendingByTool["sess-rollback:tool:edit_file"]...)
	eng.mu.Unlock()
	if len(fifoQueue) != 1 || fifoQueue[0] != action1ID {
		t.Fatalf("expected in-memory FIFO queue to retain only action-1 (%s), got %v", action1ID, fifoQueue)
	}

	// Create a.go as the edit_file tool would before PostTool runs, then verify PostTool resolves action-1.
	if err := os.WriteFile(filepath.Join(wt, "a.go"), []byte("package demo\n"), 0o600); err != nil {
		t.Fatalf("write a.go: %v", err)
	}
	postResp := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPostTool,
		SessionID: "sess-rollback",
		CWD:       wt,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": filepath.Join(wt, "a.go")},
	})
	if postResp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected PostTool to resolve action-1, got %+v", postResp)
	}
	markersFinal, err := sp.UnresolvedMarkers()
	if err != nil || len(markersFinal) != 0 {
		t.Fatalf("expected 0 markers remaining after resolving action-1, got %+v (err=%v)", markersFinal, err)
	}

	// Verify RemovePendingMarker idempotency and traversal rejection directly.
	if err := sp.RemovePendingMarker("nonexistent-action-id"); err != nil {
		t.Fatalf("expected RemovePendingMarker on missing file to be idempotent, got %v", err)
	}
	if err := sp.RemovePendingMarker("../escape"); err == nil {
		t.Fatal("expected RemovePendingMarker to reject traversal actionID")
	}
}

func TestPopPendingForSessionLockedCleansBothMaps(t *testing.T) {
	eng, err := NewEngine(EngineCallbacks{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	// Case 1: pop by toolCallID with empty toolName must also remove from pendingByTool.
	eng.rememberPendingAction("sess-1", "call-1", "edit_file", "act-1")
	eng.mu.Lock()
	got1 := eng.popPendingForSessionLocked("sess-1", "call-1", "")
	remCall1 := len(eng.pendingByCall)
	remTool1 := len(eng.pendingByTool)
	eng.mu.Unlock()
	if got1 != "act-1" || remCall1 != 0 || remTool1 != 0 {
		t.Fatalf("pop by callID(empty toolName): got=%q pendingByCall=%d pendingByTool=%d, want act-1, 0, 0", got1, remCall1, remTool1)
	}

	// Case 2: pop by toolName FIFO with empty toolCallID must also remove from pendingByCall.
	eng.rememberPendingAction("sess-1", "call-2", "edit_file", "act-2")
	eng.mu.Lock()
	got2 := eng.popPendingForSessionLocked("sess-1", "", "edit_file")
	remCall2 := len(eng.pendingByCall)
	remTool2 := len(eng.pendingByTool)
	eng.mu.Unlock()
	if got2 != "act-2" || remCall2 != 0 || remTool2 != 0 {
		t.Fatalf("pop by toolName(empty callID): got=%q pendingByCall=%d pendingByTool=%d, want act-2, 0, 0", got2, remCall2, remTool2)
	}

	// Case 3: unmatched non-empty toolCallID must NOT steal an entry bound to a different toolCallID.
	eng.rememberPendingAction("sess-1", "call-A", "edit_file", "act-A")
	eng.mu.Lock()
	gotMiss := eng.popPendingForSessionLocked("sess-1", "call-UNKNOWN", "edit_file")
	remCallMiss := len(eng.pendingByCall)
	remToolMiss := len(eng.pendingByTool["sess-1:tool:edit_file"])
	eng.mu.Unlock()
	if gotMiss != "" || remCallMiss != 1 || remToolMiss != 1 {
		t.Fatalf("unmatched callID must not steal bound entry: got=%q pendingByCall=%d pendingByTool=%d", gotMiss, remCallMiss, remToolMiss)
	}

	// Case 4: unmatched non-empty toolCallID may still match an unbound FIFO entry without touching call-A.
	eng.rememberPendingAction("sess-1", "", "edit_file", "act-unbound")
	eng.mu.Lock()
	gotUnbound := eng.popPendingForSessionLocked("sess-1", "call-UNKNOWN", "edit_file")
	gotA := eng.popPendingForSessionLocked("sess-1", "call-A", "edit_file")
	remCallFinal := len(eng.pendingByCall)
	remToolFinal := len(eng.pendingByTool)
	eng.mu.Unlock()
	if gotUnbound != "act-unbound" || gotA != "act-A" || remCallFinal != 0 || remToolFinal != 0 {
		t.Fatalf("expected unbound pop then call-A pop: gotUnbound=%q gotA=%q remCall=%d remTool=%d", gotUnbound, gotA, remCallFinal, remToolFinal)
	}
}
