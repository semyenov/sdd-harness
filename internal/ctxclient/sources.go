package ctxclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/sdd-harness/sdd-harness/internal/store"
)

// UpsertSourceRequest отправляется в POST /api/v1/sources.
type UpsertSourceRequest struct {
	Name    string         `json:"name"`
	Kind    string         `json:"kind"`
	Config  map[string]any `json:"config"`
	Enabled *bool          `json:"enabled,omitempty"`
	SyncNow bool           `json:"sync_now,omitempty"`
}

// UpsertSource регистрирует или обновляет источник через POST /api/v1/sources.
func (c *Client) UpsertSource(ctx context.Context, req UpsertSourceRequest) (*store.Source, error) {
	if c == nil {
		return nil, errors.New("control-plane client is nil")
	}
	raw, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/sources", req)
	if err != nil {
		return nil, err
	}
	var out store.Source
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
