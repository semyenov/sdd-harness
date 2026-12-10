// Пакет ctxclient предоставляет общие REST/SSE-клиенты control-plane, нативные операции git,
// вспомогательные функции рабочего процесса OpenSpec, управление worktree и запуск агентов,
// используемые разовыми командами ctx CLI и интерактивной средой ctx tui.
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

// APIError представляет HTTP-ответ со статусом >= 400 от control-plane.
type APIError struct {
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, strings.TrimSpace(e.Body))
}

// IsStatus сообщает, оборачивает ли err ошибку APIError с указанным кодом статуса HTTP.
func IsStatus(err error, code int) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.StatusCode == code
}

// Client -- типизированный HTTP-клиент для REST и SSE эндпоинтов control-plane.
type Client struct {
	BaseURL      string
	Token        string
	ExecutorKind string
	AgentKind    string
	SessionID    string
	RepoID       string
	HTTP         *http.Client
}

func (c *Client) applyIdentityHeaders(req *http.Request) {
	execKind := strings.ToLower(strings.TrimSpace(c.ExecutorKind))
	rawAgent := strings.TrimSpace(c.AgentKind)
	cleanAgent := contracts.SanitizeAgentKind(rawAgent)
	if execKind == contracts.ExecutorAgent || rawAgent != "" {
		req.Header.Set("X-Executor-Kind", contracts.ExecutorAgent)
		if cleanAgent == "" {
			cleanAgent = "agent"
		}
		req.Header.Set("X-Agent-Kind", cleanAgent)
	} else if execKind == contracts.ExecutorHuman {
		req.Header.Set("X-Executor-Kind", contracts.ExecutorHuman)
	}
	if cleanSess := contracts.SanitizeAgentSession(c.SessionID); cleanSess != "" {
		req.Header.Set("X-Agent-Session", cleanSess)
	}
	if repoID := SanitizeRepoID(c.RepoID); repoID != "" {
		req.Header.Set(HeaderRepoID, repoID)
	}
}

// New создает Client с разумным таймаутом по умолчанию.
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

// DoJSON выполняет JSON-запрос к control-plane и возвращает обрезанное от пробелов тело ответа.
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
	c.applyIdentityHeaders(req)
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

// HealthStatus отражает ответ GET /health.
type HealthStatus struct {
	Status           string     `json:"status"`
	PostgresOK       bool       `json:"postgres_ok"`
	OpenVikingOK     bool       `json:"openviking_ok"`
	BackupEnabled    bool       `json:"backup_enabled,omitempty"`
	BackupStatus     string     `json:"backup_status,omitempty"`
	LastBackupAt     *time.Time `json:"last_backup_at,omitempty"`
	LastBackupSHA256 string     `json:"last_backup_sha256,omitempty"`
}

// ActorInfo отражает ответ GET /api/v1/me.
type ActorInfo struct {
	ID   string         `json:"id"`
	Name string         `json:"name"`
	Role contracts.Role `json:"role"`
}

// CreateProposalRequest отправляется в POST /api/v1/proposals.
type CreateProposalRequest struct {
	TaskUUID string                 `json:"task_uuid,omitempty"`
	SpecID   string                 `json:"spec_id,omitempty"`
	RepoID   string                 `json:"repo_id,omitempty"`
	Kind     contracts.ProposalKind `json:"kind"`
	Title    string                 `json:"title"`
	Body     string                 `json:"body"`
}

// SyncSourcesRequest отправляется в POST /api/v1/sources/sync.
type SyncSourcesRequest struct {
	SourceName          string `json:"source_name,omitempty"`
	RepublishOpenViking bool   `json:"republish_openviking,omitempty"`
}

// SyncSourcesResult отражает ответ POST /api/v1/sources/sync.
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

func (c *Client) GetProposal(ctx context.Context, id string) (*store.ProposalRecord, error) {
	raw, err := c.DoJSON(ctx, http.MethodGet, "/api/v1/proposals/"+url.PathEscape(strings.TrimSpace(id)), nil)
	if err != nil {
		return nil, err
	}
	var out store.ProposalRecord
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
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

// BuildContextPack запрашивает гибридный дедуплицированный пакет контекста у control-plane.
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
	return c.SearchWithOptions(ctx, SearchParams{
		Query:  query,
		Zone:   zone,
		Source: source,
		Limit:  limit,
	})
}

type SearchParams struct {
	Query          string
	RepoName       string
	Zone           string
	Source         string
	Mode           string
	TargetURI      string
	ScoreThreshold float64
	Limit          int
}

func (c *Client) SearchWithOptions(ctx context.Context, p SearchParams) ([]store.SearchHit, error) {
	q := url.Values{}
	q.Set("q", p.Query)
	if repoName := SanitizeRepoID(p.RepoName); repoName != "" {
		q.Set("repo_name", repoName)
	}
	if p.Zone != "" && p.Zone != "all" {
		q.Set("zone", p.Zone)
	}
	if p.Source != "" {
		q.Set("source", p.Source)
	}
	if p.Mode != "" {
		q.Set("mode", p.Mode)
	}
	if p.TargetURI != "" {
		q.Set("target_uri", p.TargetURI)
	}
	if p.ScoreThreshold > 0 {
		q.Set("score_threshold", strconv.FormatFloat(p.ScoreThreshold, 'f', 3, 64))
	}
	if p.Limit > 0 {
		q.Set("limit", strconv.Itoa(p.Limit))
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

type CreateTaskRequest struct {
	TicketKey       string               `json:"ticket_key,omitempty"`
	ChangeSlug      string               `json:"change_slug,omitempty"`
	Title           string               `json:"title"`
	Description     string               `json:"description,omitempty"`
	Status          contracts.TaskStatus `json:"status,omitempty"`
	Phase           contracts.SDDPhase   `json:"phase,omitempty"`
	AssigneeActorID string               `json:"assignee_actor_id,omitempty"`
	SpecID          string               `json:"spec_id,omitempty"`
}

type PatchTaskRequest struct {
	ExpectedRevision int64                 `json:"expected_revision"`
	TicketKey        *string               `json:"ticket_key,omitempty"`
	ChangeSlug       *string               `json:"change_slug,omitempty"`
	Title            *string               `json:"title,omitempty"`
	Description      *string               `json:"description,omitempty"`
	Status           *contracts.TaskStatus `json:"status,omitempty"`
	Phase            *contracts.SDDPhase   `json:"phase,omitempty"`
	AssigneeActorID  *string               `json:"assignee_actor_id,omitempty"`
	SpecID           *string               `json:"spec_id,omitempty"`
}

func (c *Client) CreateTask(ctx context.Context, req CreateTaskRequest) (*contracts.Task, error) {
	raw, err := c.DoJSON(ctx, http.MethodPost, "/api/v1/tasks", req)
	if err != nil {
		return nil, err
	}
	var out contracts.Task
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetTask(ctx context.Context, id string) (*contracts.Task, error) {
	raw, err := c.DoJSON(ctx, http.MethodGet, "/api/v1/tasks/"+url.PathEscape(strings.TrimSpace(id)), nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Task contracts.Task `json:"task"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out.Task, nil
}

func (c *Client) ListTasksByChangeSlug(ctx context.Context, slug string) ([]contracts.Task, error) {
	q := url.Values{}
	q.Set("change_slug", strings.TrimSpace(slug))
	raw, err := c.DoJSON(ctx, http.MethodGet, "/api/v1/tasks?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Tasks []contracts.Task `json:"tasks"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Tasks, nil
}

func (c *Client) PatchTask(ctx context.Context, id string, req PatchTaskRequest) (*contracts.Task, error) {
	raw, err := c.DoJSON(ctx, http.MethodPatch, "/api/v1/tasks/"+url.PathEscape(strings.TrimSpace(id)), req)
	if err != nil {
		return nil, err
	}
	var out contracts.Task
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ResolveProjectTask создает или находит задачу проекта по (project, ticket).
func (c *Client) ResolveProjectTask(ctx context.Context, project, ticket, title string) (string, error) {
	path := fmt.Sprintf("/api/v1/projects/%s/tickets/%s", url.PathEscape(strings.TrimSpace(project)), url.PathEscape(strings.TrimSpace(ticket)))
	raw, err := c.DoJSON(ctx, http.MethodPut, path, map[string]string{"title": strings.TrimSpace(title)})
	if err != nil {
		return "", err
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	return strings.TrimSpace(out.ID), nil
}

// SyncTaskStage best-effort обновляет этап/статус/slug серверной задачи с оптимистичной ревизией (1 повтор при 409).
func (c *Client) SyncTaskStage(ctx context.Context, taskID string, phase contracts.SDDPhase, status contracts.TaskStatus, specID, changeSlug string) error {
	if c == nil || strings.TrimSpace(c.BaseURL) == "" || strings.TrimSpace(taskID) == "" {
		return nil
	}
	var lastErr error
	for range 2 {
		cur, err := c.GetTask(ctx, taskID)
		if err != nil {
			return err
		}
		patch := PatchTaskRequest{ExpectedRevision: cur.Revision}
		if phase != "" {
			p := phase
			patch.Phase = &p
		}
		if status != "" {
			st := status
			patch.Status = &st
		}
		if strings.TrimSpace(specID) != "" {
			sid := strings.TrimSpace(specID)
			patch.SpecID = &sid
		}
		if strings.TrimSpace(changeSlug) != "" {
			cs := strings.TrimSpace(changeSlug)
			patch.ChangeSlug = &cs
		}
		_, err = c.PatchTask(ctx, taskID, patch)
		if err == nil {
			return nil
		}
		lastErr = err
		if !IsStatus(err, http.StatusConflict) {
			return err
		}
	}
	return lastErr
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
