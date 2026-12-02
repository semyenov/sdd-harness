// Package openviking provides an HTTP client for volcengine/OpenViking (:1933)
// managing viking://resources/ publishing and L0/L1/L2 retrieval.
package openviking

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Publisher defines the minimal OpenViking contract required by control-plane.
type Publisher interface {
	Health(ctx context.Context) error
	PutResource(ctx context.Context, vikingURI, title, markdown string, meta map[string]any) error
}

// Client talks to an unmodified OpenViking Docker container over HTTP.
type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

// NewClient creates an OpenViking HTTP client.
func NewClient(baseURL, apiKey string) *Client {
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		apiKey:  strings.TrimSpace(apiKey),
		http:    &http.Client{Timeout: 30 * time.Second},
	}
}

// Health verifies OpenViking HTTP reachability.
func (c *Client) Health(ctx context.Context) error {
	if c.baseURL == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/health", nil)
	if err != nil {
		return err
	}
	c.applyAuth(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("openviking health HTTP %d", resp.StatusCode)
	}
	return nil
}

// PutResource publishes a sanitized Markdown resource into a viking://resources/... URI.
func (c *Client) PutResource(ctx context.Context, vikingURI, title, markdown string, meta map[string]any) error {
	if c.baseURL == "" {
		return nil
	}
	if !strings.HasPrefix(vikingURI, "viking://resources/") {
		return fmt.Errorf("refusing non-resource URI %q", vikingURI)
	}
	payload := map[string]any{
		"uri":      vikingURI,
		"title":    title,
		"content":  markdown,
		"metadata": meta,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/resources", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	c.applyAuth(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("openviking put %s: %w", vikingURI, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("openviking put %s: HTTP %d: %s", vikingURI, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func (c *Client) applyAuth(req *http.Request) {
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
}
