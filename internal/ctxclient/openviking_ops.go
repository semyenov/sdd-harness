package ctxclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/openviking"
)

// OpenVikingStatus отражает ответ GET /api/v1/openviking/status.
type OpenVikingStatus struct {
	Configured        bool                     `json:"configured"`
	ObserverSupported bool                     `json:"observer_supported"`
	Healthy           bool                     `json:"healthy"`
	ModelsOK          *bool                    `json:"models_ok,omitempty"`
	VikingDBOK        *bool                    `json:"vikingdb_ok,omitempty"`
	QueuePending      int                      `json:"queue_pending"`
	QueueErrors       int                      `json:"queue_errors"`
	DegradedReason    string                   `json:"degraded_reason,omitempty"`
	RecentTasks       []openviking.TaskSummary `json:"recent_tasks,omitempty"`
	CheckedAt         time.Time                `json:"checked_at"`
}

// OpenVikingReindexRequest отправляется в POST /api/v1/openviking/reindex.
type OpenVikingReindexRequest struct {
	URI       string `json:"uri,omitempty"`
	Mode      string `json:"mode,omitempty"`
	Force     bool   `json:"force,omitempty"`
	Recursive *bool  `json:"recursive,omitempty"`
	Wait      bool   `json:"wait,omitempty"`
}

// OpenVikingStatus запрашивает read-only статус наблюдателя OpenViking через control-plane.
func (c *Client) OpenVikingStatus(ctx context.Context, includeTasks bool, taskLimit int) (*OpenVikingStatus, error) {
	path := "/api/v1/openviking/status"
	if includeTasks {
		if taskLimit <= 0 {
			taskLimit = 10
		}
		if taskLimit > 20 {
			taskLimit = 20
		}
		path = fmt.Sprintf("%s?include_tasks=true&task_limit=%d", path, taskLimit)
	}
	raw, err := c.DoJSON(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var out OpenVikingStatus
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// OpenVikingConsistency запрашивает read-only проверку консистентности под viking://resources.
func (c *Client) OpenVikingConsistency(ctx context.Context, uri string) (*openviking.ConsistencyReport, error) {
	path := "/api/v1/openviking/consistency"
	if trimmed := strings.TrimSpace(uri); trimmed != "" {
		path += "?uri=" + url.QueryEscape(trimmed)
	}
	raw, err := c.DoJSON(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var out openviking.ConsistencyReport
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// OpenVikingReindex запускает операторскую (admin-only) переиндексацию под viking://resources.
func (c *Client) OpenVikingReindex(ctx context.Context, req OpenVikingReindexRequest) (*openviking.ReindexResult, error) {
	raw, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/openviking/reindex", req)
	if err != nil {
		return nil, err
	}
	var out openviking.ReindexResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
