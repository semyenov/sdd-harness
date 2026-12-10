package ctxclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/sdd-harness/sdd-harness/internal/backup"
)

// BackupListResponse отражает ответ GET /api/v1/backups.
type BackupListResponse struct {
	Status  backup.StatusSnapshot `json:"status"`
	Backups []backup.BackupEntry  `json:"backups"`
}

// BackupCreateResponse отражает ответ POST /api/v1/backups.
type BackupCreateResponse struct {
	Manifest     *backup.Manifest `json:"manifest"`
	ManifestPath string           `json:"manifest_path"`
}

// BackupPruneRequest отправляется в POST /api/v1/backups/prune.
type BackupPruneRequest struct {
	KeepLast      int  `json:"keep_last,omitempty"`
	RetentionDays int  `json:"retention_days,omitempty"`
	DryRun        bool `json:"dry_run,omitempty"`
}

// ListBackups запрашивает список резервных копий PostgreSQL у ctx-serve (admin only).
func (c *Client) ListBackups(ctx context.Context) (*BackupListResponse, error) {
	raw, err := c.DoJSON(ctx, http.MethodGet, "/api/v1/backups", nil)
	if err != nil {
		return nil, err
	}
	var out BackupListResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode backups list: %w", err)
	}
	return &out, nil
}

// CreateBackup запускает немедленное создание резервной копии PostgreSQL на ctx-serve (admin only).
func (c *Client) CreateBackup(ctx context.Context) (*BackupCreateResponse, error) {
	raw, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/backups", nil)
	if err != nil {
		return nil, err
	}
	var out BackupCreateResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode backup create response: %w", err)
	}
	return &out, nil
}

// PruneBackups запускает ротацию резервных копий PostgreSQL на ctx-serve (admin only).
func (c *Client) PruneBackups(ctx context.Context, req BackupPruneRequest) (*backup.PruneResult, error) {
	raw, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/backups/prune", req)
	if err != nil {
		return nil, err
	}
	var out backup.PruneResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode backup prune response: %w", err)
	}
	return &out, nil
}
