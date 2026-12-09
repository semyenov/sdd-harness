package ctxclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/store"
)

// SubscribeTask подписывает текущую сессию/адрес на тред задачи.
func (c *Client) SubscribeTask(ctx context.Context, taskID, subscriberAddress, worktreeKey string) (*store.TaskSubscription, error) {
	body := map[string]any{}
	if v := strings.TrimSpace(subscriberAddress); v != "" {
		body["subscriber_address"] = v
	}
	if v := strings.TrimSpace(worktreeKey); v != "" {
		body["worktree_key"] = v
	}
	raw, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/tasks/"+url.PathEscape(strings.TrimSpace(taskID))+"/subscriptions", body)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Subscription store.TaskSubscription `json:"subscription"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	return &resp.Subscription, nil
}

// UnsubscribeTask отписывает текущую сессию/адрес от треда задачи.
func (c *Client) UnsubscribeTask(ctx context.Context, taskID, subscriberAddress string) error {
	path := "/api/v1/tasks/" + url.PathEscape(strings.TrimSpace(taskID)) + "/subscriptions"
	if v := strings.TrimSpace(subscriberAddress); v != "" {
		path += "?address=" + url.QueryEscape(v)
	}
	_, err := c.DoJSON(ctx, http.MethodDelete, path, nil)
	return err
}

// ListTaskSubscriptions возвращает список подписчиков задачи.
func (c *Client) ListTaskSubscriptions(ctx context.Context, taskID string) ([]store.TaskSubscription, error) {
	raw, err := c.DoJSON(ctx, http.MethodGet, "/api/v1/tasks/"+url.PathEscape(strings.TrimSpace(taskID))+"/subscriptions", nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Subscriptions []store.TaskSubscription `json:"subscriptions"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	return resp.Subscriptions, nil
}
