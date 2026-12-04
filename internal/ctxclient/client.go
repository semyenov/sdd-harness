// Package ctxclient provides shared control-plane REST/SSE clients, native git
// operations, OpenSpec workflow helpers, worktree management, and agent launch wiring
// shared by one-shot ctx CLI commands and the interactive ctx tui workbench.
package ctxclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contextpack"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// APIError represents an HTTP >= 400 response from control-plane.
type APIError struct {
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, strings.TrimSpace(e.Body))
}

// IsStatus reports whether err wraps an APIError with the given HTTP status code.
func IsStatus(err error, code int) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.StatusCode == code
}

// Client is a typed HTTP client for control-plane REST and SSE endpoints.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// New creates a Client with a sensible default timeout.
func New(baseURL, token string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Token:   strings.TrimSpace(token),
		HTTP:    &http.Client{Timeout: 20 * time.Second},
	}
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

// DoJSON executes a JSON request against control-plane and returns the trimmed raw response body.
func (c *Client) DoJSON(ctx context.Context, method, path string, body any) ([]byte, error) {
	if strings.TrimSpace(c.BaseURL) == "" {
		return nil, errors.New("control-plane URL is empty")
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, &APIError{
			StatusCode: resp.StatusCode,
			Body:       strings.TrimSpace(string(out)),
		}
	}
	return bytes.TrimSpace(out), nil
}

// HealthStatus mirrors GET /health.
type HealthStatus struct {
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

// CreateProposalRequest is sent to POST /api/v1/proposals.
type CreateProposalRequest struct {
	TaskUUID string                 `json:"task_uuid,omitempty"`
	SpecID   string                 `json:"spec_id,omitempty"`
	Kind     contracts.ProposalKind `json:"kind"`
	Title    string                 `json:"title"`
	Body     string                 `json:"body"`
}

// SyncSourcesRequest is sent to POST /api/v1/sources/sync.
type SyncSourcesRequest struct {
	SourceName          string `json:"source_name,omitempty"`
	RepublishOpenViking bool   `json:"republish_openviking,omitempty"`
}

// SyncSourcesResult mirrors POST /api/v1/sources/sync.
type SyncSourcesResult struct {
	Queued      bool `json:"queued"`
	Republished int  `json:"republished,omitempty"`
}

func (c *Client) Health(ctx context.Context) (*HealthStatus, error) {
	raw, err := c.DoJSON(ctx, http.MethodGet, "/health", nil)
	if err != nil {
		return nil, err
	}
	var out HealthStatus
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Me(ctx context.Context) (*ActorInfo, error) {
	raw, err := c.DoJSON(ctx, http.MethodGet, "/api/v1/me", nil)
	if err != nil {
		return nil, err
	}
	var out ActorInfo
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListSpecs(ctx context.Context) ([]store.SpecRecord, error) {
	raw, err := c.DoJSON(ctx, http.MethodGet, "/api/v1/specs", nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Specs []store.SpecRecord `json:"specs"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Specs, nil
}

func (c *Client) GetSpec(ctx context.Context, slug string) (*store.SpecRecord, error) {
	raw, err := c.DoJSON(ctx, http.MethodGet, "/api/v1/specs/"+url.PathEscape(slug), nil)
	if err != nil {
		return nil, err
	}
	var out store.SpecRecord
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ApproveSpec(ctx context.Context, slug, expectedSHA256 string, expectedRevision int64) (*store.SpecRecord, error) {
	raw, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/specs/"+url.PathEscape(slug)+"/approve", map[string]any{
		"expected_sha256":   expectedSHA256,
		"expected_revision": expectedRevision,
	})
	if err != nil {
		return nil, err
	}
	var out store.SpecRecord
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListProposals(ctx context.Context, status contracts.ProposalStatus) ([]store.ProposalRecord, error) {
	path := "/api/v1/proposals"
	if status != "" && status != "all" {
		path += "?status=" + url.QueryEscape(string(status))
	}
	raw, err := c.DoJSON(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Proposals []store.ProposalRecord `json:"proposals"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Proposals, nil
}

func (c *Client) CreateProposal(ctx context.Context, req CreateProposalRequest) (*store.ProposalRecord, error) {
	raw, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/proposals", req)
	if err != nil {
		return nil, err
	}
	var out store.ProposalRecord
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ApproveProposal(ctx context.Context, id, expectedSHA256 string) (*store.ProposalRecord, error) {
	raw, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/proposals/"+url.PathEscape(id)+"/approve", map[string]any{
		"expected_sha256": expectedSHA256,
	})
	if err != nil {
		return nil, err
	}
	var out store.ProposalRecord
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) RejectProposal(ctx context.Context, id, expectedSHA256, reason string) (*store.ProposalRecord, error) {
	payload := map[string]any{
		"expected_sha256": expectedSHA256,
	}
	if strings.TrimSpace(reason) != "" {
		payload["reason"] = strings.TrimSpace(reason)
	}
	raw, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/proposals/"+url.PathEscape(id)+"/reject", payload)
	if err != nil {
		return nil, err
	}
	var out store.ProposalRecord
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// BuildContextPack requests a hybrid deduplicated context pack from control-plane.
func (c *Client) BuildContextPack(ctx context.Context, req contextpack.Request) (*contextpack.Response, error) {
	raw, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/context/pack", req)
	if err != nil {
		return nil, err
	}
	var out contextpack.Response
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Search(ctx context.Context, query, zone, source string, limit int) ([]store.SearchHit, error) {
	q := url.Values{}
	q.Set("q", query)
	if zone != "" && zone != "all" {
		q.Set("zone", zone)
	}
	if source != "" {
		q.Set("source", source)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	raw, err := c.DoJSON(ctx, http.MethodGet, "/api/v1/search?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Hits []store.SearchHit `json:"hits"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Hits, nil
}

func (c *Client) ListSources(ctx context.Context) ([]store.Source, error) {
	raw, err := c.DoJSON(ctx, http.MethodGet, "/api/v1/sources", nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Sources []store.Source `json:"sources"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Sources, nil
}

func (c *Client) SyncSources(ctx context.Context, req SyncSourcesRequest) (*SyncSourcesResult, error) {
	raw, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/sources/sync", req)
	if err != nil {
		return nil, err
	}
	var out SyncSourcesResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListAdmissions(ctx context.Context, specID string, limit int) ([]contracts.Admission, error) {
	q := url.Values{}
	if specID != "" {
		q.Set("spec_id", specID)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := "/api/v1/admissions"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	raw, err := c.DoJSON(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Admissions []contracts.Admission `json:"admissions"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Admissions, nil
}

func (c *Client) RecordAdmission(ctx context.Context, adm contracts.Admission) (*contracts.Admission, error) {
	raw, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/admissions", adm)
	if err != nil {
		return nil, err
	}
	var out contracts.Admission
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListAuditEvents(ctx context.Context, sessionID, decision string, limit int) ([]contracts.AuditEvent, error) {
	q := url.Values{}
	if sessionID != "" {
		q.Set("session_id", sessionID)
	}
	if decision != "" && decision != "all" {
		q.Set("decision", decision)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := "/api/v1/audit"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	raw, err := c.DoJSON(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Events []contracts.AuditEvent `json:"events"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Events, nil
}
