package harness

import (
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestCheckAndClaimWorktreeLeaseIgnoresOwnCLIAndTakeoverLease(t *testing.T) {
	eng, err := NewEngine(EngineCallbacks{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	now := time.Now().UTC()
	sess := &SessionBinding{
		SessionID:    "01a25a85-227f-7330-a88e-cb5ed895df96",
		ActorID:      "dev-1",
		RepoName:     "sdd-harness",
		WorktreeRoot: "/tmp/sdd-harness/.worktrees/feat-demo",
		Phase:        contracts.PhaseImplement,
		LastActiveAt: now,
	}
	wtKey := WorktreeLogicalKey(sess.RepoName, sess.WorktreeRoot, "")

	// 1. Remote synthetic ctx-cli-* lease for same actor must NOT block codex.
	eng.remoteLeases = map[string]RemoteLease{
		wtKey: {
			WorktreeKey: wtKey,
			ActorID:     "dev-1",
			AgentKind:   "agent",
			SessionID:   "ctx-cli-sdd-harness-feat-demo",
			State:       "working",
			ExpiresAt:   now.Add(2 * time.Minute),
		},
	}
	conflict, reason, claimed := eng.CheckAndClaimWorktreeLease(sess, hookwire.Request{
		Agent:     hookwire.AgentCodex,
		SessionID: "codex-real-1",
	})
	if conflict || !claimed {
		t.Fatalf("expected no conflict and claim=true for own ctx-cli-* remote lease, got conflict=%v claimed=%v reason=%q", conflict, claimed, reason)
	}
	if sess.LastAgentKind != hookwire.AgentCodex || sess.LastHookSessionID != "codex-real-1" {
		t.Fatalf("expected ownership claimed by codex-real-1, got agent=%q sess=%q", sess.LastAgentKind, sess.LastHookSessionID)
	}

	// 2. Local generic "agent" takeover lease with worktree SessionID must NOT block codex.
	sess.LastAgentKind = "agent"
	sess.LastHookSessionID = sess.SessionID
	sess.LastActiveAt = now
	conflict, reason, claimed = eng.CheckAndClaimWorktreeLease(sess, hookwire.Request{
		Agent:     hookwire.AgentCodex,
		SessionID: "codex-real-2",
	})
	if conflict || !claimed {
		t.Fatalf("expected no conflict and claim=true for generic agent takeover lease, got conflict=%v claimed=%v reason=%q", conflict, claimed, reason)
	}
	if sess.LastAgentKind != hookwire.AgentCodex || sess.LastHookSessionID != "codex-real-2" {
		t.Fatalf("expected ownership claimed by codex-real-2, got agent=%q sess=%q", sess.LastAgentKind, sess.LastHookSessionID)
	}

	// 3. Real competing IDE agent session (codex-real-2 vs agy-other-1) MUST still block.
	conflict, _, _ = eng.CheckAndClaimWorktreeLease(sess, hookwire.Request{
		Agent:     hookwire.AgentAgy,
		SessionID: "agy-other-1",
	})
	if !conflict {
		t.Fatalf("expected conflict when agy-other-1 tries to use worktree owned by codex-real-2")
	}

	// 4. Remote lease of a DIFFERENT actor (even ctx-cli-*) MUST still block.
	sess.LastAgentKind = ""
	sess.LastHookSessionID = ""
	eng.remoteLeases = map[string]RemoteLease{
		wtKey: {
			WorktreeKey: wtKey,
			ActorID:     "dev-2",
			AgentKind:   "agent",
			SessionID:   "ctx-cli-sdd-harness-feat-demo",
			State:       "working",
			ExpiresAt:   now.Add(2 * time.Minute),
		},
	}
	conflict, _, _ = eng.CheckAndClaimWorktreeLease(sess, hookwire.Request{
		Agent:     hookwire.AgentCodex,
		SessionID: "codex-real-2",
	})
	if !conflict {
		t.Fatalf("expected conflict for remote lease owned by different actor dev-2")
	}
}
