package harness

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

func TestSynctestRemoteLeaseTTLExpiration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		eng, err := NewEngine(EngineCallbacks{})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}

		const key = "demo:feat/synctest-lease"
		lease := RemoteLease{
			WorktreeKey: key,
			RepoName:    "demo",
			Branch:      "feat/synctest-lease",
			ActorID:     "alice",
			AgentKind:   "codex",
			SessionID:   "sess-remote-1",
			State:       "active",
			ExpiresAt:   time.Now().UTC().Add(5 * time.Minute),
		}

		eng.SyncRemoteLeases([]RemoteLease{lease})
		eng.mu.Lock()
		_, existsBefore := eng.remoteLeases[key]
		eng.mu.Unlock()
		if !existsBefore {
			t.Fatalf("expected remote lease %q to be active before TTL expiration", key)
		}

		// Advance virtual clock past the 5-minute lease TTL without real wall-clock sleep.
		time.Sleep(5*time.Minute + time.Second)

		eng.SyncRemoteLeases([]RemoteLease{lease})
		eng.mu.Lock()
		_, existsAfter := eng.remoteLeases[key]
		eng.mu.Unlock()
		if existsAfter {
			t.Fatalf("expected remote lease %q to be purged after TTL expiration", key)
		}
	})
}

func TestSynctestPeerPresenceTTLExpiration(t *testing.T) {
	wt := t.TempDir()
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: .."), 0o644); err != nil {
		t.Fatal(err)
	}

	synctest.Test(t, func(t *testing.T) {
		eng, err := NewEngine(EngineCallbacks{})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}

		eng.mu.Lock()
		eng.peerPresence["peer-sess-1"] = PeerPresence{
			SessionID:    "peer-sess-1",
			ActorID:      "bob",
			AgentKind:    "agy",
			RepoName:     "demo",
			WorktreeRoot: wt,
			Branch:       "feat/peer",
			LastActiveAt: time.Now().UTC(),
		}
		eng.mu.Unlock()

		if got := eng.PeerPresenceSnapshot(); len(got) != 1 {
			t.Fatalf("expected 1 active peer before TTL, got %d", len(got))
		}

		// Advance virtual clock past peerPresenceTTL (10m) instantaneously.
		time.Sleep(peerPresenceTTL + time.Second)

		if got := eng.PeerPresenceSnapshot(); len(got) != 0 {
			t.Fatalf("expected 0 active peers after TTL expiration, got %d", len(got))
		}
	})
}

func TestSynctestTimerWakeAndCancel(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		fired := make(chan time.Time, 1)
		done := make(chan struct{})
		const wait = 30 * time.Second

		go func() {
			defer close(done)
			timer := time.NewTimer(wait)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return
			case ts := <-timer.C:
				fired <- ts
			}
		}()

		// Wait until the goroutine is durably blocked on timer.C / ctx.Done().
		synctest.Wait()

		select {
		case ts := <-fired:
			t.Fatalf("timer fired prematurely at %v", ts)
		default:
		}

		start := time.Now()
		time.Sleep(wait)
		synctest.Wait()

		select {
		case ts := <-fired:
			if elapsed := ts.Sub(start); elapsed != wait {
				t.Fatalf("expected timer to fire after %v, got %v", wait, elapsed)
			}
		default:
			t.Fatalf("expected timer to fire after virtual sleep of %v", wait)
		}
		<-done
	})
}
