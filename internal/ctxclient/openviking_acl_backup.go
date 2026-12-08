package ctxclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

func (c *Client) OpenVikingSyncActors(ctx context.Context) (int, int, error) {
	raw, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/openviking/acl/sync-actors", nil)
	if err != nil {
		return 0, 0, err
	}
	var out struct {
		Synced   int `json:"synced"`
		Deactive int `json:"deactivated"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return 0, 0, err
	}
	return out.Synced, out.Deactive, nil
}

func (c *Client) OpenVikingGetACL(ctx context.Context, uri string) (map[string]any, error) {
	path := "/api/v1/openviking/acl"
	if u := strings.TrimSpace(uri); u != "" {
		path += "?uri=" + url.QueryEscape(u)
	}
	raw, err := c.DoJSON(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) OpenVikingGrantACL(ctx context.Context, uri, principal, level string) error {
	_, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/openviking/acl/grant", map[string]string{
		"uri": uri, "principal": principal, "level": level,
	})
	return err
}

func (c *Client) OpenVikingRevokeACL(ctx context.Context, uri, principal string) error {
	_, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/openviking/acl/revoke", map[string]string{
		"uri": uri, "principal": principal,
	})
	return err
}

func (c *Client) OpenVikingBackup(ctx context.Context, filename string, includeVectors bool) error {
	_, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/openviking/backup", map[string]any{
		"filename": filename, "include_vectors": includeVectors,
	})
	return err
}

func (c *Client) OpenVikingRestore(ctx context.Context, filename, onConflict, vectorMode string) error {
	_, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/openviking/restore", map[string]any{
		"filename": filename, "on_conflict": onConflict, "vector_mode": vectorMode,
	})
	return err
}
