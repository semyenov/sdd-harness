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

type getSpecIn struct {
	Slug string `json:"slug" jsonschema:"OpenSpec capability slug"`
}

type getSpecOut struct {
	ID             string `json:"id"`
	Slug           string `json:"slug"`
	Title          string `json:"title"`
	Status         string `json:"status"`
	CurrentSHA256  string `json:"current_sha256"`
	ApprovedSHA256 string `json:"approved_sha256,omitempty"`
	Revision       int64  `json:"revision"`
	Body           string `json:"body"`
}

type searchIn struct {
	Query          string  `json:"query" jsonschema:"Search query (exact ticket ID or Russian/English terms)"`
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
	Limit int `json:"limit,omitempty" jsonschema:"Max decisions to return"`
}

type listDecisionsOut struct {
	Decisions []store.MaterialRecord `json:"decisions"`
}

type proposeNoteIn struct {
	SpecID string `json:"spec_id,omitempty" jsonschema:"Optional spec ID this note relates to"`
	Kind   string `json:"kind,omitempty" jsonschema:"Proposal kind: decision, note, or spec_delta"`
	Title  string `json:"title" jsonschema:"Concise title for the proposed team note"`
	Body   string `json:"body" jsonschema:"Markdown body of the proposal"`
}

type proposeNoteOut struct {
	ProposalID string `json:"proposal_id"`
	Status     string `json:"status"`
	BlobSHA256 string `json:"blob_sha256"`
	Message    string `json:"message"`
}

// NewHandler создает обработчик Streamable HTTP MCP поверх Repository и опционального OpenViking.
// Агенты могут читать утвержденный контекст и подавать предложения, но НИКОГДА не публикуют напрямую в общие ресурсы.
func NewHandler(repo store.Repository, ov openviking.Publisher, scanner *security.Scanner) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "sdd-harness-control-plane",
		Version: "0.1.0",
	}, nil)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "sdd_get_spec",
		Description: "Fetch a canonical OpenSpec specification, approval status, SHA-256, and Markdown body by slug.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getSpecIn) (*mcp.CallToolResult, getSpecOut, error) {
		sp, err := repo.GetSpecBySlug(ctx, strings.TrimSpace(in.Slug))
		if err != nil {
			return nil, getSpecOut{}, err
		}
		return nil, getSpecOut{
			ID:             sp.ID,
			Slug:           sp.Slug,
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
			RepoName:       in.RepoName,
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
		if in.Limit > 0 && len(mats) > in.Limit {
			mats = mats[:in.Limit]
		}
		return nil, listDecisionsOut{Decisions: mats}, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "sdd_get_context_pack",
		Description: "Assemble a budgeted hybrid context pack for a task (pinned URIs, team decisions, Postgres FTS, and OpenViking semantic search).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in contextpack.Request) (*mcp.CallToolResult, contextpack.Response, error) {
		pack, err := contextpack.Assemble(ctx, repo, ov, in)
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
		pr, err := repo.CreateProposal(ctx, in.SpecID, actor.ID, kind, sanitizedTitle, sanitized)
		if err != nil {
			return nil, proposeNoteOut{}, err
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
			Reason:     "proposal_id=" + pr.ID,
		}})
		_, _ = repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventProposalCreated,
			EntityID: pr.ID,
			SpecID:   pr.SpecID,
			Summary:  fmt.Sprintf("Proposal %q submitted by %s", pr.Title, actor.Name),
			Payload:  map[string]any{"proposal_id": pr.ID, "sha256": pr.BlobSHA256},
		})
		return nil, proposeNoteOut{
			ProposalID: pr.ID,
			Status:     string(pr.Status),
			BlobSHA256: pr.BlobSHA256,
			Message:    "Proposal stored as pending; requires admin SHA-256 approval before publishing to viking://resources/team/.",
		}, nil
	})

	return mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return server
	}, &mcp.StreamableHTTPOptions{Stateless: true})
}
