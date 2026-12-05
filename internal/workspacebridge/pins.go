package workspacebridge

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func pinSnapshot(id string) string { return filepath.Join(harness.StateDirName, "tasks", id, "pins.json") }

// refreshPins публикует единый согласованный снимок, чтобы читатели не смешивали разные ревизии.
func (s *Server) refreshPins(ctx context.Context, task ctxclient.WorkspaceTaskItem, id string) ([]store.PinnedMaterial, error) {
	raw, err := s.client.DoJSON(ctx, "GET", "/api/v1/tasks/"+id+"/pins", nil)
	if err != nil {
		return nil, err
	}
	var pins []store.PinnedMaterial
	if err = json.Unmarshal(raw, &pins); err != nil {
		return nil, err
	}
	for _, p := range pins {
		if store.HashBytes([]byte(p.Body)) != p.SHA {
			return nil, fmt.Errorf("контрольная сумма материала не совпадает")
		}
	}
	if err = harness.EnsureGitExclude(task.WorkDir, harness.StateDirName+"/"); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(task.WorkDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dst := pinSnapshot(id)
	if err = root.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return nil, err
	}
	tmp := dst + "." + uuid.NewString()
	if err = root.WriteFile(tmp, raw, 0600); err != nil {
		return nil, err
	}
	defer root.Remove(tmp)
	if err = root.Rename(tmp, dst); err != nil {
		return nil, err
	}
	return pins, nil
}
