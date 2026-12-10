// Package sddmcp предоставляет SDD-возможности control-plane через Streamable HTTP MCP (/mcp).
package sddmcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sdd-harness/sdd-harness/internal/contextpack"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type actorContextKey struct{}
type repoIDContextKey struct{}

// HeaderRepoID -- HTTP-заголовок для передачи идентификатора репозитория в MCP.
const HeaderRepoID = "X-CTX-Repo-ID"

// WithActor прикрепляет аутентифицированного актора к контексту запроса для вызовов MCP-инструментов.
func WithActor(ctx context.Context, actor *store.Actor) context.Context {
	return context.WithValue(ctx, actorContextKey{}, actor)
}

func actorFromContext(ctx context.Context) *store.Actor {
	if a, ok := ctx.Value(actorContextKey{}).(*store.Actor); ok {
		return a
	}
	return nil
}

// WithRepoID прикрепляет идентификатор репозитория к контексту запроса MCP.
func WithRepoID(ctx context.Context, repoID string) context.Context {
	clean := sanitizeRepoID(repoID)
	if clean == "" {
		return ctx
	}
	return context.WithValue(ctx, repoIDContextKey{}, clean)
}

func repoIDFromContext(ctx context.Context) string {
	if id, ok := ctx.Value(repoIDContextKey{}).(string); ok {
		return sanitizeRepoID(id)
	}
	return ""
}

func sanitizeRepoID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func effectiveRepoID(ctx context.Context, candidates ...string) string {
	for _, c := range candidates {
		if id := sanitizeRepoID(c); id != "" {
			return id
		}
	}
	return repoIDFromContext(ctx)
}

func decisionMatchesRepo(m store.MaterialRecord, repoID string) bool {
	want := sanitizeRepoID(repoID)
	if want == "" {
		return true
	}
	owner := ""
	if m.Provenance != nil {
		for _, key := range []string{"repo_id", "repo_name"} {
			if raw, ok := m.Provenance[key]; ok {
				if s, ok := raw.(string); ok {
					if trimmed := sanitizeRepoID(s); trimmed != "" {
						owner = trimmed
						break
					}
				}
			}
		}
	}
	if owner == "" {
		owner = sanitizeRepoID(openviking.ExtractRepoFromPath(m.VikingURI))
	}
	if owner == "" {
		return false
	}
	return strings.EqualFold(owner, want)
}

type getSpecIn struct {
	Slug   string `json:"slug" jsonschema:"OpenSpec capability slug"`
	RepoID string `json:"repo_id,omitempty" jsonschema:"Optional repository identifier (falls back to X-CTX-Repo-ID header)"`
}

type getSpecOut struct {
	ID             string `json:"id"`
	Slug           string `json:"slug"`
	RepoName       string `json:"repo_name,omitempty"`
	Title          string `json:"title"`
	Status         string `json:"status"`
	CurrentSHA256  string `json:"current_sha256"`
	ApprovedSHA256 string `json:"approved_sha256,omitempty"`
	Revision       int64  `json:"revision"`
	Body           string `json:"body"`
}

type searchIn struct {
	Query          string  `json:"query" jsonschema:"Search query (exact ticket ID or Russian/English terms)"`
	ProjectID      string  `json:"project_id,omitempty" jsonschema:"Optional project identifier for strict project-scoped search"`
	RepoID         string  `json:"repo_id,omitempty" jsonschema:"Optional repository identifier (falls back to X-CTX-Repo-ID header)"`
	RepoName       string  `json:"repo_name,omitempty" jsonschema:"Optional repository name filter (repo_name)"`
	Zone           string  `json:"zone,omitempty" jsonschema:"Optional context zone filter: confirmed or team"`
	Mode           string  `json:"mode,omitempty" jsonschema:"Search mode: hybrid (default), fts, or semantic"`
	TargetURI      string  `json:"target_uri,omitempty" jsonschema:"Optional viking://resources/ subtree prefix filter"`
	ScoreThreshold float64 `json:"score_threshold,omitempty" jsonschema:"Minimum semantic score threshold (default 0.35)"`
	Limit          int     `json:"limit,omitempty" jsonschema:"Max hits (default 10)"`
}

type searchOut struct {
	Hits []store.SearchHit `json:"hits"`
}

type listDecisionsIn struct {
	RepoID string `json:"repo_id,omitempty" jsonschema:"Optional repository identifier (falls back to X-CTX-Repo-ID header)"`
	Limit  int    `json:"limit,omitempty" jsonschema:"Max decisions to return"`
}

type listDecisionsOut struct {
	Decisions []store.MaterialRecord `json:"decisions"`
}

type getContextPackIn struct {
	contextpack.Request
	RepoID string `json:"repo_id,omitempty" jsonschema:"Optional repository identifier (falls back to X-CTX-Repo-ID header)"`
}

type proposeNoteIn struct {
	SpecID string `json:"spec_id,omitempty" jsonschema:"Optional spec ID this note relates to"`
	RepoID string `json:"repo_id,omitempty" jsonschema:"Optional repository identifier (falls back to X-CTX-Repo-ID header)"`
	Kind   string `json:"kind,omitempty" jsonschema:"Proposal kind: decision, note, or spec_delta"`
	Title  string `json:"title" jsonschema:"Concise title for the proposed team note"`
	Body   string `json:"body" jsonschema:"Markdown body of the proposal"`
}

type proposeNoteOut struct {
	ProposalID string `json:"proposal_id"`
	RepoID     string `json:"repo_id,omitempty"`
	Status     string `json:"status"`
	BlobSHA256 string `json:"blob_sha256"`
	Message    string `json:"message"`
}

// NewHandler создает обработчик Streamable HTTP MCP поверх Repository и опционального OpenViking.
// Агенты могут читать утвержденный контекст и подавать предложения, но НИКОГДА не публикуют напрямую в общие ресурсы.
func NewHandler(repo store.Repository, ov openviking.Publisher, scanner *security.Scanner) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "ctx-hub",
		Version: "0.1.0",
	}, nil)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "sdd_get_spec",
		Description: "Fetch a canonical OpenSpec specification, approval status, SHA-256, and Markdown body by slug.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getSpecIn) (*mcp.CallToolResult, getSpecOut, error) {
		slug := strings.TrimSpace(in.Slug)
		repoID := effectiveRepoID(ctx, in.RepoID)
		var (
			sp  *store.SpecRecord
			err error
		)
		if repoID != "" {
			sp, err = repo.GetSpecByRepoSlug(ctx, repoID, slug)
		} else {
			sp, err = repo.GetSpecBySlug(ctx, slug)
		}
		if err != nil {
			return nil, getSpecOut{}, err
		}
		return nil, getSpecOut{
			ID:             sp.ID,
			Slug:           sp.Slug,
			RepoName:       sp.RepoName,
			Title:          sp.Title,
			Status:         string(sp.Status),
			CurrentSHA256:  sp.CurrentSHA256,
			ApprovedSHA256: sp.ApprovedSHA256,
			Revision:       sp.Revision,
			Body:           sp.BodyText,
		}, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "sdd_search_context",
		Description: "Search active confirmed and team materials using exact IDs and Russian full-text search.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, searchOut, error) {
		limit := in.Limit
		if limit <= 0 {
			limit = 10
		}
		hits, _, err := contextpack.HybridSearch(ctx, repo, ov, contextpack.SearchOptions{
			Query:          in.Query,
			ProjectID:      strings.TrimSpace(in.ProjectID),
			RepoName:       effectiveRepoID(ctx, in.RepoID, in.RepoName),
			Zone:           contracts.ContextZone(in.Zone),
			Mode:           in.Mode,
			TargetURI:      in.TargetURI,
			ScoreThreshold: in.ScoreThreshold,
			Limit:          limit,
		})
		if err != nil {
			return nil, searchOut{}, err
		}
		return nil, searchOut{Hits: hits}, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "sdd_list_decisions",
		Description: "List active team-approved decisions and notes published under viking://resources/team/.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listDecisionsIn) (*mcp.CallToolResult, listDecisionsOut, error) {
		mats, err := repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneTeam})
		if err != nil {
			return nil, listDecisionsOut{}, err
		}
		if repoID := effectiveRepoID(ctx, in.RepoID); repoID != "" {
			filtered := make([]store.MaterialRecord, 0, len(mats))
			for _, m := range mats {
				if decisionMatchesRepo(m, repoID) {
					filtered = append(filtered, m)
				}
			}
			mats = filtered
		}
		if in.Limit > 0 && len(mats) > in.Limit {
			mats = mats[:in.Limit]
		}
		return nil, listDecisionsOut{Decisions: mats}, nil
	})

	type listADRsIn struct {
		ProjectID string `json:"project_id"`
		Scope     string `json:"scope,omitempty"`
		RepoName  string `json:"repo_name,omitempty"`
		Status    string `json:"status,omitempty"`
		TicketKey string `json:"ticket_key,omitempty"`
		C4Ref     string `json:"c4_ref,omitempty"`
		Query     string `json:"q,omitempty"`
		Limit     int    `json:"limit,omitempty"`
	}
	type listADRsOut struct {
		ADRs []contracts.ADR `json:"adrs"`
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:        "sdd_list_adrs",
		Description: "List first-class Architecture Decision Records (ADRs) scoped by project_id.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listADRsIn) (*mcp.CallToolResult, listADRsOut, error) {
		items, err := repo.ListADRs(ctx, contracts.ADRFilter{
			ProjectID: strings.TrimSpace(in.ProjectID),
			Scope:     contracts.ADRScope(strings.TrimSpace(in.Scope)),
			RepoName:  strings.TrimSpace(in.RepoName),
			Status:    contracts.ADRStatus(strings.TrimSpace(in.Status)),
			TicketKey: strings.TrimSpace(in.TicketKey),
			C4Ref:     strings.TrimSpace(in.C4Ref),
			Query:     strings.TrimSpace(in.Query),
			Limit:     in.Limit,
		})
		if err != nil {
			return nil, listADRsOut{}, err
		}
		return nil, listADRsOut{ADRs: items}, nil
	})

	type getADRIn struct {
		ID         string `json:"id,omitempty"`
		ProjectID  string `json:"project_id,omitempty"`
		RepoName   string `json:"repo_name,omitempty"`
		SourcePath string `json:"source_path,omitempty"`
	}
	type getADROut struct {
		ADR contracts.ADR `json:"adr"`
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:        "sdd_get_adr",
		Description: "Retrieve a single Architecture Decision Record (ADR) with its links and parse warnings.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getADRIn) (*mcp.CallToolResult, getADROut, error) {
		var (
			rec *contracts.ADR
			err error
		)
		if id := strings.TrimSpace(in.ID); id != "" {
			rec, err = repo.GetADR(ctx, id)
		} else {
			rec, err = repo.GetADRBySource(ctx, strings.TrimSpace(in.ProjectID), strings.TrimSpace(in.RepoName), strings.TrimSpace(in.SourcePath))
		}
		if err != nil {
			return nil, getADROut{}, err
		}
		return nil, getADROut{ADR: *rec}, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "sdd_get_context_pack",
		Description: "Assemble a budgeted hybrid context pack for a task (pinned URIs, team decisions, Postgres FTS, and OpenViking semantic search).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getContextPackIn) (*mcp.CallToolResult, contextpack.Response, error) {
		req := in.Request
		req.RepoName = effectiveRepoID(ctx, in.RepoID, req.RepoName)
		pack, err := contextpack.Assemble(ctx, repo, ov, req)
		if err != nil {
			return nil, contextpack.Response{}, err
		}
		return nil, *pack, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "sdd_propose_note",
		Description: "Submit a pending team decision, note, or spec_delta proposal for human SHA-256 approval.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in proposeNoteIn) (*mcp.CallToolResult, proposeNoteOut, error) {
		actor := actorFromContext(ctx)
		if actor == nil {
			return nil, proposeNoteOut{}, errors.New("unauthorized")
		}
		if actor.Role == contracts.RoleViewer {
			return nil, proposeNoteOut{}, errors.New("viewer role cannot create proposals")
		}
		if scanner == nil {
			return nil, proposeNoteOut{}, errors.New("secret scanner unavailable; proposal rejected fail-closed")
		}
		rawTitle := strings.TrimSpace(in.Title)
		rawBody := strings.TrimSpace(in.Body)
		if rawTitle == "" || rawBody == "" {
			return nil, proposeNoteOut{}, errors.New("title and body are required")
		}
		sanitizedTitle, titleFindings := scanner.SanitizeForIngestion(rawTitle)
		if len(titleFindings) > 0 {
			return nil, proposeNoteOut{}, fmt.Errorf("secret detected in title (%s); proposal rejected fail-closed", titleFindings[0].RuleID)
		}
		sanitized, findings := scanner.SanitizeForIngestion(rawBody)
		if len(findings) > 0 {
			return nil, proposeNoteOut{}, fmt.Errorf("secret detected (%s); proposal rejected fail-closed", findings[0].RuleID)
		}
		kind := contracts.ProposalKind(strings.TrimSpace(in.Kind))
		if kind == "" {
			kind = contracts.ProposalNote
		}
		switch kind {
		case contracts.ProposalDecision, contracts.ProposalNote, contracts.ProposalSpecDelta:
		default:
			return nil, proposeNoteOut{}, fmt.Errorf("unsupported proposal kind %q", kind)
		}
		execKind, execAgent := store.ProposalExecutorFromContext(ctx)
		execSession := store.ProposalExecutorSessionFromContext(ctx)
		if execKind != contracts.ExecutorAgent || strings.TrimSpace(execAgent) == "" {
			execKind = contracts.ExecutorAgent
			if strings.TrimSpace(execAgent) == "" {
				execAgent = "mcp"
			}
			ctx = store.WithProposalExecutor(ctx, execKind, execAgent, execSession)
		}
		repoID := effectiveRepoID(ctx, in.RepoID)
		pr, err := repo.CreateProposalForRepo(ctx, repoID, in.SpecID, actor.ID, kind, sanitizedTitle, sanitized)
		if err != nil {
			return nil, proposeNoteOut{}, err
		}
		reason := "proposal_id=" + pr.ID
		if repoID != "" {
			reason += " repo_id=" + repoID
		}
		_ = repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
			OccurredAt: time.Now().UTC(),
			ActorID:    actor.ID,
			AgentKind:  execAgent,
			SessionID:  execSession,
			Phase:      contracts.PhaseSpec,
			HookEvent:  "proposal.created",
			Decision:   "allow",
			Audience:   store.AudienceTeam,
			Reason:     reason,
		}})
		payload := map[string]any{"proposal_id": pr.ID, "sha256": pr.BlobSHA256}
		if repoID != "" {
			payload["repo_id"] = repoID
		}
		_, _ = repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventProposalCreated,
			EntityID: pr.ID,
			SpecID:   pr.SpecID,
			Summary:  fmt.Sprintf("Proposal %q submitted by %s", pr.Title, actor.Name),
			Payload:  payload,
		})
		return nil, proposeNoteOut{
			ProposalID: pr.ID,
			RepoID:     repoID,
			Status:     string(pr.Status),
			BlobSHA256: pr.BlobSHA256,
			Message:    "Proposal stored as pending; requires admin SHA-256 approval before publishing to viking://resources/team/.",
		}, nil
	})

	streamHandler := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return server
	}, &mcp.StreamableHTTPOptions{Stateless: true})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if headerRepo := sanitizeRepoID(r.Header.Get(HeaderRepoID)); headerRepo != "" && repoIDFromContext(r.Context()) == "" {
			r = r.WithContext(WithRepoID(r.Context(), headerRepo))
		}
		streamHandler.ServeHTTP(w, r)
	})
}
