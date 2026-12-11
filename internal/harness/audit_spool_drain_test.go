package harness

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func newStrictAuditV1TestServer(t *testing.T, expectedActor string, received *atomic.Int64, forceStatus int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/me":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":   expectedActor,
				"name": "Test Admin",
				"role": "admin",
			})
			return
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/audit/batch":
			if forceStatus != 0 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(forceStatus)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status": forceStatus,
					"detail": "producer unbound, revoked, or unauthorized for actor",
				})
				return
			}
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			parsed, err := contracts.ParseAndValidateAuditV1Request(raw)
			if err != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"detail": err.Error()})
				return
			}
			acks := make([]contracts.AuditV1AckEvent, 0, len(parsed.Events))
			for _, ev := range parsed.Events {
				if ev.Event.ActorID != expectedActor {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusForbidden)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"status": http.StatusForbidden,
						"detail": "producer unbound, revoked, or unauthorized for actor",
					})
					return
				}
				acks = append(acks, contracts.AuditV1AckEvent{
					EventID:     ev.EventID,
					PayloadHash: ev.PayloadHash,
				})
			}
			if received != nil {
				received.Add(int64(len(acks)))
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(contracts.AuditV1AckResponse{
				Version:    contracts.AuditV1Version,
				ProducerID: parsed.ProducerID,
				BatchID:    parsed.BatchID,
				Events:     acks,
			})
			return
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestAuditSpoolFlushRebindsPlaceholderActorAndQuarantinesCorrupt(t *testing.T) {
	t.Parallel()

	stateDir := t.TempDir()
	spool, err := OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}

	// 1. Corrupt JSON file at head of queue.
	corruptPath := filepath.Join(stateDir, "audit_spool", "events", "00000000000000000001_corrupt.json")
	if err := os.WriteFile(corruptPath, []byte("{not valid json"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 2. Placeholder actor_id records ("dev", "unknown") + foreign actor ("other-user") + valid ("admin").
	for _, actor := range []string{"dev", "unknown", "other-user", "admin"} {
		if _, err := spool.EnqueueEvent(contracts.AuditEvent{
			OccurredAt: time.Now().UTC().Truncate(time.Millisecond),
			ActorID:    actor,
			AgentKind:  "agy",
			SessionID:  "sess-1",
			Phase:      contracts.PhaseSpec,
			HookEvent:  "pre_tool",
			ToolName:   "read_file",
			Decision:   "allow",
			DurationMS: 2,
		}); err != nil {
			t.Fatalf("EnqueueEvent(%s): %v", actor, err)
		}
	}

	var received atomic.Int64
	srv := newStrictAuditV1TestServer(t, "admin", &received, 0)
	defer srv.Close()

	flushed, err := spool.FlushOnceForActor(context.Background(), srv.Client(), srv.URL, "tok", "admin", 20)
	if err != nil {
		t.Fatalf("FlushOnceForActor: %v", err)
	}
	if flushed != 3 || received.Load() != 3 {
		t.Fatalf("expected 3 flushed/received events (dev+unknown+admin), got flushed=%d received=%d", flushed, received.Load())
	}
	if got := spool.PendingCount(); got != 0 {
		t.Fatalf("expected PendingCount=0, got %d", got)
	}
	if got := spool.QuarantinedCount(); got != 2 {
		t.Fatalf("expected QuarantinedCount=2 (corrupt + other-user), got %d", got)
	}
}

func TestAuditSpoolFlushRetainsValidBatchOnProducerRevoked403(t *testing.T) {
	t.Parallel()

	stateDir := t.TempDir()
	spool, err := OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}
	for range 2 {
		if _, err := spool.EnqueueEvent(contracts.AuditEvent{
			OccurredAt: time.Now().UTC().Truncate(time.Millisecond),
			ActorID:    "admin",
			AgentKind:  "agy",
			SessionID:  "sess-revoked",
			Phase:      contracts.PhaseImplement,
			HookEvent:  "post_tool",
			Decision:   "allow",
			DurationMS: 3,
		}); err != nil {
			t.Fatal(err)
		}
	}

	srv := newStrictAuditV1TestServer(t, "admin", nil, http.StatusForbidden)
	defer srv.Close()

	flushed, err := spool.FlushOnceForActor(context.Background(), srv.Client(), srv.URL, "tok", "admin", 20)
	if err == nil {
		t.Fatal("expected HTTP 403 error on revoked producer")
	}
	if flushed != 0 {
		t.Fatalf("expected flushed=0, got %d", flushed)
	}
	if got := spool.PendingCount(); got != 2 {
		t.Fatalf("expected PendingCount=2 retained fail-closed, got %d", got)
	}
	if got := spool.QuarantinedCount(); got != 0 {
		t.Fatalf("expected QuarantinedCount=0 on producer revocation, got %d", got)
	}
}

func TestRefreshSessionFromDiskPreservesRealActorAgainstPlaceholder(t *testing.T) {
	t.Parallel()

	wtDir := t.TempDir()
	ctxDir := filepath.Join(wtDir, ".ctx")
	if err := os.MkdirAll(ctxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(SessionBinding{
		SessionID: "s-disk",
		ActorID:   "dev",
		Phase:     contracts.PhaseImplement,
	})
	if err := os.WriteFile(filepath.Join(ctxDir, "session.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	s := &SessionBinding{
		SessionID:    "s-disk",
		WorktreeRoot: wtDir,
		ActorID:      "admin",
		Phase:        contracts.PhaseSpec,
	}
	refreshSessionFromDisk(s)
	if s.ActorID != "admin" {
		t.Fatalf("expected real ActorID=admin preserved against disk placeholder dev, got %q", s.ActorID)
	}
	if s.Phase != contracts.PhaseImplement {
		t.Fatalf("expected phase updated to implement, got %q", s.Phase)
	}

	// Non-placeholder disk actor replaces placeholder in-memory actor.
	rawAlice, _ := json.Marshal(SessionBinding{
		SessionID: "s-disk",
		ActorID:   "alice",
		Phase:     contracts.PhaseReview,
	})
	if err := os.WriteFile(filepath.Join(ctxDir, "session.json"), rawAlice, 0o644); err != nil {
		t.Fatal(err)
	}
	sPlaceholder := &SessionBinding{
		SessionID:    "s-disk",
		WorktreeRoot: wtDir,
		ActorID:      "unknown",
	}
	refreshSessionFromDisk(sPlaceholder)
	if sPlaceholder.ActorID != "alice" {
		t.Fatalf("expected placeholder replaced by alice, got %q", sPlaceholder.ActorID)
	}
}

func TestDaemonAuditLoopFastDrainsBacklog(t *testing.T) {
	t.Parallel()

	stateDir := t.TempDir()
	var received atomic.Int64
	srv := newStrictAuditV1TestServer(t, "admin", &received, 0)
	defer srv.Close()

	d, err := NewDaemon(DaemonConfig{
		SocketPath:      filepath.Join(stateDir, "d.sock"),
		StateDir:        stateDir,
		ControlPlaneURL: srv.URL,
		Token:           "tok-admin",
		ActorID:         "agent-host",
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}

	const total = 250
	for range total {
		if _, err := d.spool.EnqueueEvent(contracts.AuditEvent{
			OccurredAt: time.Now().UTC().Truncate(time.Millisecond),
			ActorID:    "dev",
			AgentKind:  "agy",
			SessionID:  "sess-backlog",
			Phase:      contracts.PhaseSpec,
			HookEvent:  "pre_tool",
			Decision:   "allow",
			DurationMS: 1,
		}); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		d.auditLoop(ctx)
		close(done)
	}()

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if d.spool.PendingCount() == 0 && received.Load() == total {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done

	if got := d.spool.PendingCount(); got != 0 {
		t.Fatalf("expected backlog fully drained within 8s, still pending=%d (received=%d)", got, received.Load())
	}
	if got := received.Load(); got != total {
		t.Fatalf("expected received=%d, got %d", total, got)
	}
}
