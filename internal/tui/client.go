// Package tui implements the Bubble Tea terminal interface for sdd-harness.
package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
	"github.com/tmaxmax/go-sse"
)

// HealthInfo mirrors GET /health.
type HealthInfo struct {
	Status       string `json:"status"`
	PostgresOK   bool   `json:"postgres_ok"`
	OpenVikingOK bool   `json:"openviking_ok"`
}

// ActorInfo mirrors GET /api/v1/me.
type ActorInfo struct {
	ID   string         `json:"id"`
	Name string         `json:"name"`
	Role contracts.Role `json:"role"`
}

// WorktreeInfo represents a discovered local SDD worktree.
type WorktreeInfo struct {
	Name        string
	Path        string
	Phase       contracts.SDDPhase
	SpecSlug    string
	SpecSHA256  string
	SpecDrifted bool
	HasSession  bool
}

// Client communicates with control-plane over HTTP and SSE.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// NewClient constructs a control-plane client for the TUI.
func NewClient(baseURL, token string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Token:   strings.TrimSpace(token),
		HTTP:    &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *Client) Health(ctx context.Context) (*HealthInfo, error) {
	var out HealthInfo
	if err := c.doJSON(ctx, http.MethodGet, "/health", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Me(ctx context.Context) (*ActorInfo, error) {
	var out ActorInfo
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/me", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListSpecs(ctx context.Context) ([]store.SpecRecord, error) {
	var out struct {
		Specs []store.SpecRecord `json:"specs"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/specs", nil, &out); err != nil {
		return nil, err
	}
	return out.Specs, nil
}

func (c *Client) GetSpec(ctx context.Context, slug string) (*store.SpecRecord, error) {
	var out store.SpecRecord
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/specs/"+url.PathEscape(slug), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ApproveSpec(ctx context.Context, slug, sha string, rev int64) (*store.SpecRecord, error) {
	var out store.SpecRecord
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/specs/"+url.PathEscape(slug)+"/approve", map[string]any{
		"expected_sha256":   sha,
		"expected_revision": rev,
	}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListProposals(ctx context.Context) ([]store.ProposalRecord, error) {
	var out struct {
		Proposals []store.ProposalRecord `json:"proposals"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/proposals", nil, &out); err != nil {
		return nil, err
	}
	return out.Proposals, nil
}

func (c *Client) CreateProposal(ctx context.Context, title, body string) (*store.ProposalRecord, error) {
	var out store.ProposalRecord
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/proposals", map[string]any{
		"kind":  "decision",
		"title": title,
		"body":  body,
	}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ApproveProposal(ctx context.Context, id, sha string) (*store.ProposalRecord, error) {
	var out store.ProposalRecord
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/proposals/"+url.PathEscape(id)+"/approve", map[string]any{
		"expected_sha256": sha,
	}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Search(ctx context.Context, query string) ([]store.SearchHit, error) {
	var out struct {
		Hits []store.SearchHit `json:"hits"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/search?q="+url.QueryEscape(query)+"&limit=25", nil, &out); err != nil {
		return nil, err
	}
	return out.Hits, nil
}

func (c *Client) TriggerSync(ctx context.Context) error {
	return c.doJSON(ctx, http.MethodPost, "/api/v1/sources/sync", map[string]any{}, nil)
}

// StreamEvents listens to GET /api/v1/events with reconnect backoff and emits events onto ch.
func (c *Client) StreamEvents(ctx context.Context, ch chan<- contracts.Event) {
	if c.BaseURL == "" || c.Token == "" {
		return
	}
	backoff := 500 * time.Millisecond
	var lastSeq int64
	for {
		if ctx.Err() != nil {
			return
		}
		err := c.readSSEOnce(ctx, &lastSeq, ch)
		if ctx.Err() != nil {
			return
		}
		_ = err
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 10*time.Second {
			backoff *= 2
		}
	}
}

func (c *Client) readSSEOnce(ctx context.Context, lastSeq *int64, ch chan<- contracts.Event) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/v1/events", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if *lastSeq > 0 {
		req.Header.Set("Last-Event-ID", fmt.Sprintf("%d", *lastSeq))
	}
	streamHTTP := &http.Client{Timeout: 0}
	resp, err := streamHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("SSE HTTP %d", resp.StatusCode)
	}
	for ev, err := range sse.Read(resp.Body, &sse.ReadConfig{MaxEventSize: 2 << 20}) {
		if err != nil {
			return err
		}
		var ce contracts.Event
		if err := json.Unmarshal([]byte(ev.Data), &ce); err != nil {
			continue
		}
		if ce.Seq > *lastSeq {
			*lastSeq = ce.Seq
		}
		select {
		case ch <- ce:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, body any, dst any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if dst != nil && len(bytes.TrimSpace(raw)) > 0 {
		return json.Unmarshal(raw, dst)
	}
	return nil
}

// DiscoverWorktrees scans <worktreesDir>/* and includes repoDir as a fallback entry.
func DiscoverWorktrees(worktreesDir, repoDir string) []WorktreeInfo {
	var out []WorktreeInfo
	if entries, err := os.ReadDir(worktreesDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			p := filepath.Join(worktreesDir, e.Name())
			out = append(out, inspectWorktree(e.Name(), p))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if repoDir != "" {
		out = append(out, inspectWorktree(filepath.Base(repoDir)+" (root)", repoDir))
	}
	return out
}

func inspectWorktree(name, dir string) WorktreeInfo {
	info := WorktreeInfo{
		Name:  name,
		Path:  dir,
		Phase: contracts.PhaseReview,
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".context", "session.json"))
	if err != nil {
		return info
	}
	var b harness.SessionBinding
	if err := json.Unmarshal(raw, &b); err == nil {
		info.HasSession = true
		if b.Phase != "" {
			info.Phase = b.Phase
		}
		info.SpecSlug = b.SpecSlug
		info.SpecSHA256 = b.SpecSHA256
		info.SpecDrifted = b.SpecDrifted
	}
	return info
}
