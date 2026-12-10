package cursor

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Checkpoint -- надежный курсор SSE и состояние восстановления, сохраняемые на томе состояния демона.
type Checkpoint struct {
	ControlPlaneURL   string            `json:"control_plane_url"`
	Epoch             string            `json:"epoch"`
	Cursor            int64             `json:"cursor"`
	RecoveryPending   bool              `json:"recovery_pending"`
	PendingSnapshotID string            `json:"pending_snapshot_id,omitempty"`
	PendingLeaseToken string            `json:"pending_lease_token,omitempty"`
	PendingWork       map[string]string `json:"pending_work,omitempty"` // worktreeRoot -> ожидающая сводка
}

// InstalledSnapshot представляет полное локально установленное состояние recovery.v1.
type InstalledSnapshot struct {
	Version     string                    `json:"version"`
	SnapshotID  string                    `json:"snapshot_id"`
	Epoch       string                    `json:"epoch"`
	Cursor      int64                     `json:"cursor"`
	Items       map[string]map[string]any `json:"items"` // "kind::uri" -> авторитетное значение
	InstalledAt time.Time                 `json:"installed_at"`
}

// RecoveryError отражает явные ошибки протокола (426, 409 replay_gap, stream_reset, recovery_expired).
type RecoveryError struct {
	StatusCode int
	Code       string
	Epoch      string
	Boundary   string
}

func (e *RecoveryError) Error() string {
	return fmt.Sprintf("recovery.v1 HTTP %d (%s epoch=%s boundary=%s)", e.StatusCode, e.Code, e.Epoch, e.Boundary)
}

// LoadCheckpoint загружает надежную контрольную точку курсора, привязанную к control-plane.
func LoadCheckpoint(path, controlPlaneURL string) (Checkpoint, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Checkpoint{
				ControlPlaneURL: strings.TrimRight(controlPlaneURL, "/"),
				PendingWork:     make(map[string]string),
			}, nil
		}
		return Checkpoint{}, err
	}
	var cp Checkpoint
	if err := json.Unmarshal(raw, &cp); err != nil {
		return Checkpoint{}, fmt.Errorf("corrupt cursor checkpoint: %w", err)
	}
	if cp.PendingWork == nil {
		cp.PendingWork = make(map[string]string)
	}
	return cp, nil
}

// SaveCheckpoint атомарно записывает и вызывает fsync для контрольной точки курсора с правами 0600.
func SaveCheckpoint(path string, cp Checkpoint) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(path, append(raw, '\n'), 0o600)
}

// LoadInstalledSnapshot возвращает последнее атомарно установленное состояние снимка recovery.v1.
func LoadInstalledSnapshot(path string) (*InstalledSnapshot, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var snap InstalledSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, err
	}
	return &snap, nil
}

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".cursor-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
