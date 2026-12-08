package ctxclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/openviking"
)

func (c *Client) OpenVikingListSkills(ctx context.Context, query string, limit int) ([]openviking.SkillSummary, error) {
	path := "/api/v1/openviking/skills"
	if q := strings.TrimSpace(query); q != "" {
		if limit <= 0 {
			limit = 10
		}
		path = fmt.Sprintf("%s?q=%s&limit=%d", path, url.QueryEscape(q), limit)
	}
	raw, err := c.DoJSON(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Skills []openviking.SkillSummary `json:"skills"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Skills, nil
}

func (c *Client) OpenVikingGetSkill(ctx context.Context, name string) (map[string]any, error) {
	raw, err := c.DoJSON(ctx, http.MethodGet, "/api/v1/openviking/skills/"+url.PathEscape(strings.TrimSpace(name)), nil)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) OpenVikingUpdateSkill(ctx context.Context, name, markdown string) error {
	_, err := c.DoJSON(ctx, http.MethodPut, "/api/v1/openviking/skills/"+url.PathEscape(strings.TrimSpace(name)), map[string]string{
		"markdown": markdown,
	})
	return err
}

func (c *Client) OpenVikingDeleteSkill(ctx context.Context, name string) error {
	_, err := c.DoJSON(ctx, http.MethodDelete, "/api/v1/openviking/skills/"+url.PathEscape(strings.TrimSpace(name)), nil)
	return err
}
