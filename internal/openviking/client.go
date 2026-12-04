// Package openviking предоставляет HTTP-клиент для volcengine/OpenViking (:1933),
// управляющий публикацией viking://resources/ и выборкой уровней L0/L1/L2.
package openviking

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Publisher определяет минимальный контракт OpenViking, требуемый control-plane.
type Publisher interface {
	Health(ctx context.Context) error
	PutResource(ctx context.Context, vikingURI, title, markdown string, meta map[string]any) error
}

// SemanticHit представляет один ранжированный ресурс, возвращенный семантическим поиском OpenViking.
type SemanticHit struct {
	URI      string  `json:"uri"`
	Score    float64 `json:"score"`
	Abstract string  `json:"abstract,omitempty"`
	Level    int     `json:"level,omitempty"`
}

// Searcher -- опциональная возможность OpenViking для семантического векторного поиска.
type Searcher interface {
	Find(ctx context.Context, query string, limit int) ([]SemanticHit, error)
}

// Client взаимодействует с немодифицированным Docker-контейнером OpenViking по HTTP.
type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

// NewClient создает HTTP-клиент OpenViking.
func NewClient(baseURL, apiKey string) *Client {
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		apiKey:  strings.TrimSpace(apiKey),
		http:    &http.Client{Timeout: 30 * time.Second},
	}
}

// Health проверяет доступность OpenViking по HTTP.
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

// PutResource публикует очищенный Markdown-ресурс по URI viking://resources/...
// через эндпоинт OpenViking POST /api/v1/content/write.
func (c *Client) PutResource(ctx context.Context, vikingURI, title, markdown string, meta map[string]any) error {
	if c.baseURL == "" {
		return nil
	}
	if !strings.HasPrefix(vikingURI, "viking://resources/") {
		return fmt.Errorf("refusing non-resource URI %q", vikingURI)
	}
	content := markdown
	if title != "" && !strings.HasPrefix(strings.TrimSpace(markdown), "#") {
		content = "# " + title + "\n\n" + markdown
	}
	var tags []string
	for k, v := range meta {
		if s, ok := v.(string); ok && isSafeTagToken(k) && isSafeTagToken(s) {
			tags = append(tags, k+"="+s)
		}
	}
	sort.Strings(tags)
	payload := map[string]any{
		"uri":     vikingURI,
		"content": content,
		"mode":    "replace",
		"wait":    false,
	}
	if len(tags) > 0 {
		payload["tags"] = tags
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var lastStatus int
	var lastBody string
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(150*(1<<(attempt-1))) * time.Millisecond):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/content/write", bytes.NewReader(raw))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		c.applyAuth(req)

		resp, err := c.http.Do(req)
		if err != nil {
			return fmt.Errorf("openviking put %s: %w", vikingURI, err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		_ = resp.Body.Close()
		if resp.StatusCode < 400 {
			return nil
		}
		lastStatus = resp.StatusCode
		lastBody = strings.TrimSpace(string(body))
		if resp.StatusCode == http.StatusConflict && strings.Contains(lastBody, "path_busy") {
			continue
		}
		break
	}
	return fmt.Errorf("openviking put %s: HTTP %d: %s", vikingURI, lastStatus, lastBody)
}

// PutSkill устанавливает встроенный документ SKILL.md в viking://agent/skills/.
func (c *Client) PutSkill(ctx context.Context, skillMarkdown string) error {
	if c.baseURL == "" {
		return nil
	}
	payload := map[string]any{
		"data":       skillMarkdown,
		"target_uri": "viking://agent/skills",
		"wait":       false,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/skills", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	c.applyAuth(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("openviking put skill: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("openviking put skill: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

// Find выполняет семантический векторный поиск через OpenViking POST /api/v1/search/find.
func (c *Client) Find(ctx context.Context, query string, limit int) ([]SemanticHit, error) {
	if c.baseURL == "" || strings.TrimSpace(query) == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 25 {
		limit = 10
	}
	payload := map[string]any{
		"query": strings.TrimSpace(query),
		"limit": limit,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/search/find", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	c.applyAuth(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("openviking find: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("openviking find: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var decoded struct {
		Result struct {
			Resources []SemanticHit `json:"resources"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		return nil, fmt.Errorf("decode openviking find: %w", err)
	}
	return decoded.Result.Resources, nil
}

func (c *Client) applyAuth(req *http.Request) {
	if c.apiKey != "" {
		req.Header.Set("X-API-Key", c.apiKey)
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	req.Header.Set("X-OpenViking-Account", "default")
	req.Header.Set("X-OpenViking-User", "control-plane")
	req.Header.Set("X-OpenViking-Role", "admin")
}

func isSafeTagToken(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			continue
		}
		return false
	}
	return true
}
