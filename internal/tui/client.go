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
	"github.com/sdd-harness/sdd-harness/internal/openspec"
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

// LocalSpecFile holds one Markdown file belonging to a local OpenSpec change or baseline spec.
type LocalSpecFile struct {
	RelPath string
	SHA256  string
	Body    string
}

// SpecListItem unifies control-plane synced specs and local/worktree OpenSpec bundles.
type SpecListItem struct {
	Kind         string // "hub" | "change" | "baseline"
	Slug         string
	Title        string
	SourceLabel  string // "hub" | "root" | "wt:<name>"
	WorktreePath string
	Status       string
	SHA256       string
	Revision     int64
	HubSpec      *store.SpecRecord
	Files        []LocalSpecFile
	Issues       []openspec.Issue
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

func (c *Client) CreateProposalWithKind(ctx context.Context, kind contracts.ProposalKind, title, body string) (*store.ProposalRecord, error) {
	if kind == "" {
		kind = contracts.ProposalDecision
	}
	var out store.ProposalRecord
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/proposals", map[string]any{
		"kind":  kind,
		"title": title,
		"body":  body,
	}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) CreateProposal(ctx context.Context, title, body string) (*store.ProposalRecord, error) {
	return c.CreateProposalWithKind(ctx, contracts.ProposalDecision, title, body)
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

// DiscoverLocalSpecs scans repoDir and every worktree under worktreesDir for OpenSpec
// active changes (openspec/changes/<name>/) and baseline specs (openspec/specs/<cap>/spec.md).
// Identical unmodified entries across worktrees are deduplicated while unique or modified
// worktree specs are surfaced first.
func DiscoverLocalSpecs(repoDir, worktreesDir string) []SpecListItem {
	type scanRoot struct {
		label string
		dir   string
		isWT  bool
	}
	var roots []scanRoot
	if entries, err := os.ReadDir(worktreesDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			roots = append(roots, scanRoot{
				label: "wt:" + e.Name(),
				dir:   filepath.Join(worktreesDir, e.Name()),
				isWT:  true,
			})
		}
	}
	sort.Slice(roots, func(i, j int) bool { return roots[i].label < roots[j].label })
	if repoDir != "" {
		roots = append(roots, scanRoot{label: "root", dir: repoDir, isWT: false})
	}

	// Scan root first to know baseline hashes for deduplication, then order worktree-unique items first.
	rootHashes := make(map[string]string) // key: kind+":"+slug -> combinedSHA
	var rootItems []SpecListItem
	var wtItems []SpecListItem

	for _, r := range roots {
		if r.isWT {
			continue
		}
		for _, item := range scanOpenSpecDir(r.dir, r.label) {
			rootHashes[item.Kind+":"+item.Slug] = item.SHA256
			rootItems = append(rootItems, item)
		}
	}

	seenWT := make(map[string]bool)
	for _, r := range roots {
		if !r.isWT {
			continue
		}
		for _, item := range scanOpenSpecDir(r.dir, r.label) {
			key := item.Kind + ":" + item.Slug
			if rootSHA, ok := rootHashes[key]; ok && rootSHA == item.SHA256 {
				continue // identical to repo root; skip duplicate noise
			}
			dedup := r.label + ":" + key
			if seenWT[dedup] {
				continue
			}
			seenWT[dedup] = true
			wtItems = append(wtItems, item)
		}
	}

	return append(wtItems, rootItems...)
}

func scanOpenSpecDir(rootDir, sourceLabel string) []SpecListItem {
	var items []SpecListItem

	// 1. Active changes under openspec/changes/<name> (excluding archive).
	changesDir := filepath.Join(rootDir, "openspec", "changes")
	if entries, err := os.ReadDir(changesDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() || e.Name() == "archive" || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			changeName := e.Name()
			changeDir := filepath.Join(changesDir, changeName)
			files := collectChangeFiles(changeDir)
			if len(files) == 0 {
				continue
			}
			issues := openspec.ValidateChange(rootDir, changeName)
			status := "valid"
			if len(issues) > 0 {
				status = fmt.Sprintf("%d err", len(issues))
			}
			var combined strings.Builder
			for _, f := range files {
				combined.WriteString(f.RelPath)
				combined.WriteString(":")
				combined.WriteString(f.SHA256)
				combined.WriteString("\n")
			}
			items = append(items, SpecListItem{
				Kind:         "change",
				Slug:         changeName,
				Title:        firstMarkdownTitle(files[0].Body, changeName),
				SourceLabel:  sourceLabel,
				WorktreePath: rootDir,
				Status:       status,
				SHA256:       store.HashBytes([]byte(combined.String())),
				Files:        files,
				Issues:       issues,
			})
		}
	}

	// 2. Living baseline specs under openspec/specs/<cap>/spec.md.
	specsDir := filepath.Join(rootDir, "openspec", "specs")
	if entries, err := os.ReadDir(specsDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			specPath := filepath.Join(specsDir, e.Name(), "spec.md")
			raw, err := os.ReadFile(specPath)
			if err != nil {
				continue
			}
			body := string(raw)
			sha := store.HashBytes(raw)
			issues := openspec.ValidateSpecMarkdown("openspec/specs/"+e.Name()+"/spec.md", body, false)
			status := "baseline"
			if len(issues) > 0 {
				status = fmt.Sprintf("%d err", len(issues))
			}
			items = append(items, SpecListItem{
				Kind:         "baseline",
				Slug:         e.Name(),
				Title:        firstMarkdownTitle(body, e.Name()),
				SourceLabel:  sourceLabel,
				WorktreePath: rootDir,
				Status:       status,
				SHA256:       sha,
				Files: []LocalSpecFile{{
					RelPath: "spec.md",
					SHA256:  sha,
					Body:    body,
				}},
				Issues: issues,
			})
		}
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].Kind != items[j].Kind {
			return items[i].Kind < items[j].Kind
		}
		return items[i].Slug < items[j].Slug
	})
	return items
}

func collectChangeFiles(changeDir string) []LocalSpecFile {
	var files []LocalSpecFile
	// Preferred order: proposal.md, design.md, tasks.md, then specs/<cap>/spec.md sorted.
	for _, name := range []string{"proposal.md", "design.md", "tasks.md"} {
		p := filepath.Join(changeDir, name)
		if raw, err := os.ReadFile(p); err == nil {
			files = append(files, LocalSpecFile{
				RelPath: name,
				SHA256:  store.HashBytes(raw),
				Body:    string(raw),
			})
		}
	}
	specsRoot := filepath.Join(changeDir, "specs")
	if entries, err := os.ReadDir(specsRoot); err == nil {
		var caps []string
		for _, e := range entries {
			if e.IsDir() {
				caps = append(caps, e.Name())
			}
		}
		sort.Strings(caps)
		for _, capName := range caps {
			p := filepath.Join(specsRoot, capName, "spec.md")
			if raw, err := os.ReadFile(p); err == nil {
				files = append(files, LocalSpecFile{
					RelPath: filepath.ToSlash(filepath.Join("specs", capName, "spec.md")),
					SHA256:  store.HashBytes(raw),
					Body:    string(raw),
				})
			}
		}
	}
	return files
}

func firstMarkdownTitle(body, fallback string) string {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "# "))
		}
	}
	return fallback
}
