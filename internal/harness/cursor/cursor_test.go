package cursor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadAndSaveCheckpoint(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "state", "sse_cursor.json")

	// Missing file returns default checkpoint with trimmed URL and initialized map.
	cp, err := LoadCheckpoint(path, "http://127.0.0.1:8799/")
	if err != nil {
		t.Fatalf("LoadCheckpoint(missing): %v", err)
	}
	if cp.ControlPlaneURL != "http://127.0.0.1:8799" {
		t.Fatalf("unexpected ControlPlaneURL: %q", cp.ControlPlaneURL)
	}
	if cp.PendingWork == nil {
		t.Fatalf("expected non-nil PendingWork map")
	}

	cp.Epoch = "ep-1"
	cp.Cursor = 42
	cp.PendingWork["/tmp/wt"] = "pending"
	if err := SaveCheckpoint(path, cp); err != nil {
		t.Fatalf("SaveCheckpoint: %v", err)
	}

	got, err := LoadCheckpoint(path, "http://127.0.0.1:8799/")
	if err != nil {
		t.Fatalf("LoadCheckpoint(saved): %v", err)
	}
	if got.Epoch != "ep-1" || got.Cursor != 42 || got.PendingWork["/tmp/wt"] != "pending" {
		t.Fatalf("unexpected loaded checkpoint: %+v", got)
	}
}

func TestLoadCheckpointCorrupt(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "sse_cursor.json")
	if err := os.WriteFile(path, []byte("{bad-json"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := LoadCheckpoint(path, "http://127.0.0.1:8799"); err == nil || !strings.Contains(err.Error(), "corrupt cursor checkpoint") {
		t.Fatalf("expected corrupt checkpoint error, got %v", err)
	}
}

func TestLoadInstalledSnapshotAndRecoveryError(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "recovery_snapshot.json")
	want := InstalledSnapshot{
		Version:     "recovery.v1",
		SnapshotID:  "snap-1",
		Epoch:       "ep-2",
		Cursor:      100,
		Items:       map[string]map[string]any{"spec::s1": {"rev": float64(1)}},
		InstalledAt: time.Now().UTC().Truncate(time.Second),
	}
	raw, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	got, err := LoadInstalledSnapshot(path)
	if err != nil {
		t.Fatalf("LoadInstalledSnapshot: %v", err)
	}
	if got.SnapshotID != want.SnapshotID || got.Epoch != want.Epoch || got.Cursor != want.Cursor {
		t.Fatalf("unexpected snapshot: %+v", got)
	}

	rerr := &RecoveryError{StatusCode: 409, Code: "replay_gap", Epoch: "ep-2", Boundary: "100"}
	if !strings.Contains(rerr.Error(), "409") || !strings.Contains(rerr.Error(), "replay_gap") {
		t.Fatalf("unexpected RecoveryError.Error(): %q", rerr.Error())
	}
}
