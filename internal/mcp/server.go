// Package sddmcp предоставляет SDD-возможности control-plane через Streamable HTTP MCP (/mcp).
package sddmcp

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sdd-harness/sdd-harness/internal/contextpack"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/service"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type actorContextKey struct{}
type repoIDContextKey struct{}

const (
	// HeaderRepoID -- HTTP-заголовок для передачи идентификатора репозитория в MCP.
	HeaderRepoID        = "X-CTX-Repo-ID"
	defaultMCPListLimit = 20
	maxMCPListLimit     = 100
)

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

func explicitRepoID(candidates ...string) string {
	for _, c := range candidates {
		if id := sanitizeRepoID(c); id != "" {
			return id
		}
	}
	return ""
}

func effectiveRepoID(ctx context.Context, candidates ...string) string {
	if id := explicitRepoID(candidates...); id != "" {
		return id
	}
	return repoIDFromContext(ctx)
}

func clampMCPLimit(limit, def, maxLimit int) int {
	if limit <= 0 {
		return def
	}
	if limit > maxLimit {
		return maxLimit
	}
	return limit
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

// Options configures optional behavior of the Streamable HTTP MCP handler.
type Options struct {
	PublicBaseURL string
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
	WebURL         string `json:"web_url,omitempty"`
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

type listADRsIn struct {
	ProjectID string `json:"project_id"`
	Scope     string `json:"scope,omitempty"`
	RepoID    string `json:"repo_id,omitempty"`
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

type getADRIn struct {
	ID         string `json:"id,omitempty"`
	ProjectID  string `json:"project_id,omitempty"`
	RepoID     string `json:"repo_id,omitempty"`
	RepoName   string `json:"repo_name,omitempty"`
	SourcePath string `json:"source_path,omitempty"`
}

type getADROut struct {
	ADR    contracts.ADR `json:"adr"`
	WebURL string        `json:"web_url,omitempty"`
}

// NewHandler создает обработчик Streamable HTTP MCP поверх Repository и опционального OpenViking.
// Агенты могут читать утвержденный контекст и подавать предложения, но НИКОГДА не публикуют напрямую в общие ресурсы.
func NewHandler(repo store.Repository, ov openviking.Publisher, scanner *security.Scanner) http.Handler {
	return NewHandlerWithOptions(repo, ov, scanner, Options{})
}

// NewHandlerWithOptions создает обработчик Streamable HTTP MCP с дополнительными опциями (включая PublicBaseURL).
func NewHandlerWithOptions(repo store.Repository, ov openviking.Publisher, scanner *security.Scanner, opts Options) http.Handler {
	cleanBaseURL, err := contracts.ValidatePublicBaseURL(opts.PublicBaseURL)
	if err != nil {
		// Fail-closed: never join an invalid public base URL with canonical paths.
		cleanBaseURL = ""
	}
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "ctx-hub",
		Version: "0.1.0",
	}, nil)
	proposalSvc := service.NewProposalService(repo, repo, repo, scanner)

	registerGetSpecTool(server, repo, cleanBaseURL)
	registerSearchContextTool(server, repo, ov, cleanBaseURL)
	registerListDecisionsTool(server, repo)
	registerListADRsTool(server, repo, cleanBaseURL)
	registerGetADRTool(server, repo, cleanBaseURL)
	registerGetContextPackTool(server, repo, ov, cleanBaseURL)
	registerProposeNoteTool(server, proposalSvc)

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

func resolveMCPRepoProjectAndSlug(ctx context.Context, repo store.Repository, repoRef, fallbackProject string) (string, string) {
	ref := strings.ToLower(strings.TrimSpace(repoRef))
	if ref != "" && repo != nil {
		if rec, err := repo.GetRepository(ctx, ref); err == nil && rec != nil {
			proj := strings.ToLower(strings.TrimSpace(rec.ProjectID))
			if proj == "" {
				if idx := strings.Index(rec.RepoID, "/"); idx > 0 {
					proj = strings.ToLower(strings.TrimSpace(rec.RepoID[:idx]))
				}
			}
			slug := strings.ToLower(strings.TrimSpace(rec.RepoSlug))
			if slug == "" {
				slug = contracts.DeriveRepoSlug(rec.RepoID)
			}
			return proj, slug
		}
	}
	proj := strings.ToLower(strings.TrimSpace(fallbackProject))
	if proj == "" && ref != "" {
		if idx := strings.Index(ref, "/"); idx > 0 {
			proj = ref[:idx]
		}
	}
	return proj, contracts.DeriveRepoSlug(ref)
}

func resolveMCPSpecWebURL(ctx context.Context, repo store.Repository, baseURL string, sp *store.SpecRecord) string {
	if sp == nil {
		return ""
	}
	repoRef := strings.TrimSpace(sp.RepoName)
	if repoRef == "" {
		repoRef = strings.TrimSpace(sp.RepoID)
	}
	var canon string
	var err error
	if repoRef == "" {
		canon, err = contracts.URLGlobalSpec(sp.Slug)
	} else {
		proj, repoSlug := resolveMCPRepoProjectAndSlug(ctx, repo, repoRef, sp.ProjectID)
		canon, err = contracts.URLSpec(proj, repoSlug, sp.Slug)
		if err != nil {
			canon, err = contracts.URLGlobalSpec(sp.Slug)
		}
	}
	if err != nil || canon == "" {
		return ""
	}
	full, err := contracts.JoinBaseURL(baseURL, canon)
	if err != nil {
		return ""
	}
	return full
}

func resolveMCPADRWebURL(ctx context.Context, repo store.Repository, baseURL string, rec *contracts.ADR) string {
	if rec == nil {
		return ""
	}
	proj := strings.ToLower(strings.TrimSpace(rec.ProjectID))
	var canon string
	var err error
	if rec.Scope == contracts.ADRScopeService {
		rp, slug := resolveMCPRepoProjectAndSlug(ctx, repo, rec.RepoName, proj)
		if rp != "" {
			proj = rp
		}
		canon, err = contracts.URLADR(proj, slug, contracts.ADRScopeService, rec.ID)
		if err != nil && proj != "" {
			canon, err = contracts.URLProjectADR(proj, rec.ID)
		}
	} else {
		canon, err = contracts.URLADR(proj, "", contracts.ADRScopePlatform, rec.ID)
	}
	if err != nil || canon == "" {
		if cleanID, idErr := contracts.ValidateURLLeafIdentifier(strings.TrimSpace(rec.ID)); idErr == nil {
			canon = "/adrs/" + cleanID
		} else {
			return ""
		}
	}
	full, err := contracts.JoinBaseURL(baseURL, canon)
	if err != nil {
		return ""
	}
	return full
}

func buildMCPMaterialWebURLIndex(ctx context.Context, repo store.Repository, baseURL string) (byMatID map[string]string, bySpecSlug map[string]string) {
	byMatID = make(map[string]string)
	bySpecSlug = make(map[string]string)
	if repo == nil {
		return byMatID, bySpecSlug
	}
	if specs, err := repo.ListAllSpecs(ctx); err == nil {
		for i := range specs {
			u := resolveMCPSpecWebURL(ctx, repo, baseURL, &specs[i])
			if u == "" {
				continue
			}
			if mid := strings.TrimSpace(specs[i].SourceMaterialID); mid != "" {
				byMatID[mid] = u
			}
			if slug := strings.TrimSpace(specs[i].Slug); slug != "" {
				if _, exists := bySpecSlug[slug]; !exists {
					bySpecSlug[slug] = u
				}
			}
		}
	}
	if adrs, err := repo.ListADRs(ctx, contracts.ADRFilter{Limit: 500}); err == nil {
		for i := range adrs {
			if mid := strings.TrimSpace(adrs[i].SourceMaterialID); mid != "" {
				if u := resolveMCPADRWebURL(ctx, repo, baseURL, &adrs[i]); u != "" {
					byMatID[mid] = u
				}
			}
		}
	}
	return byMatID, bySpecSlug
}

func resolveMCPURIWebURL(matID, vikingURI string, byMatID, bySpecSlug map[string]string) string {
	if u := byMatID[strings.TrimSpace(matID)]; u != "" {
		return u
	}
	rel := strings.TrimPrefix(strings.TrimSpace(vikingURI), "viking://resources/")
	parts := strings.Split(rel, "/")
	if len(parts) >= 2 && parts[0] == "specs" {
		if u := bySpecSlug[strings.TrimSpace(parts[1])]; u != "" {
			return u
		}
	}
	return ""
}

func registerGetSpecTool(server *mcp.Server, repo store.Repository, publicBaseURL string) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "sdd_get_spec",
		Description: "Fetch a canonical OpenSpec specification, approval status, SHA-256, and Markdown body by slug.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getSpecIn) (*mcp.CallToolResult, getSpecOut, error) {
		slug := strings.TrimSpace(in.Slug)
		if slug == "" {
			return nil, getSpecOut{}, errors.New("slug is required")
		}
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
			WebURL:         resolveMCPSpecWebURL(ctx, repo, publicBaseURL, sp),
		}, nil
	})
}

func registerSearchContextTool(server *mcp.Server, repo store.Repository, ov openviking.Publisher, publicBaseURL string) {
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
		if len(hits) > 0 {
			byMatID, bySpecSlug := buildMCPMaterialWebURLIndex(ctx, repo, publicBaseURL)
			for i := range hits {
				if hits[i].WebURL == "" {
					hits[i].WebURL = resolveMCPURIWebURL(hits[i].MaterialID, hits[i].VikingURI, byMatID, bySpecSlug)
				}
			}
		}
		return nil, searchOut{Hits: hits}, nil
	})
}

func registerListDecisionsTool(server *mcp.Server, repo store.Repository) {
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
		limit := clampMCPLimit(in.Limit, defaultMCPListLimit, maxMCPListLimit)
		if len(mats) > limit {
			mats = mats[:limit]
		}
		return nil, listDecisionsOut{Decisions: mats}, nil
	})
}

func registerListADRsTool(server *mcp.Server, repo store.Repository, publicBaseURL string) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "sdd_list_adrs",
		Description: "List first-class Architecture Decision Records (ADRs) scoped by project_id.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listADRsIn) (*mcp.CallToolResult, listADRsOut, error) {
		projectID := strings.TrimSpace(in.ProjectID)
		if projectID == "" {
			return nil, listADRsOut{}, errors.New("project_id is required")
		}
		scope := contracts.ADRScope(strings.ToLower(strings.TrimSpace(in.Scope)))
		repoName := effectiveRepoID(ctx, in.RepoID, in.RepoName)
		if scope == contracts.ADRScopePlatform {
			repoName = explicitRepoID(in.RepoID, in.RepoName)
		}
		items, err := repo.ListADRs(ctx, contracts.ADRFilter{
			ProjectID: projectID,
			Scope:     scope,
			RepoName:  repoName,
			Status:    contracts.ADRStatus(strings.TrimSpace(in.Status)),
			TicketKey: strings.TrimSpace(in.TicketKey),
			C4Ref:     strings.TrimSpace(in.C4Ref),
			Query:     strings.TrimSpace(in.Query),
			Limit:     clampMCPLimit(in.Limit, defaultMCPListLimit, maxMCPListLimit),
		})
		if err != nil {
			return nil, listADRsOut{}, err
		}
		for i := range items {
			items[i].WebURL = resolveMCPADRWebURL(ctx, repo, publicBaseURL, &items[i])
		}
		return nil, listADRsOut{ADRs: items}, nil
	})
}

func registerGetADRTool(server *mcp.Server, repo store.Repository, publicBaseURL string) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "sdd_get_adr",
		Description: "Retrieve a single Architecture Decision Record (ADR) with its links and parse warnings.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getADRIn) (*mcp.CallToolResult, getADROut, error) {
		projectID := strings.TrimSpace(in.ProjectID)
		explicitRepo := explicitRepoID(in.RepoID, in.RepoName)
		headerRepo := repoIDFromContext(ctx)
		if id := strings.TrimSpace(in.ID); id != "" {
			rec, err := repo.GetADR(ctx, id)
			if err != nil {
				return nil, getADROut{}, err
			}
			if projectID != "" && !strings.EqualFold(strings.TrimSpace(rec.ProjectID), projectID) {
				return nil, getADROut{}, store.ErrNotFound
			}
			if explicitRepo != "" {
				if !strings.EqualFold(strings.TrimSpace(rec.RepoName), explicitRepo) {
					return nil, getADROut{}, store.ErrNotFound
				}
			} else if headerRepo != "" {
				isUnboundPlatform := projectID != "" && rec.Scope == contracts.ADRScopePlatform && strings.TrimSpace(rec.RepoName) == ""
				if !isUnboundPlatform && !strings.EqualFold(strings.TrimSpace(rec.RepoName), headerRepo) {
					return nil, getADROut{}, store.ErrNotFound
				}
			}
			webURL := resolveMCPADRWebURL(ctx, repo, publicBaseURL, rec)
			outADR := *rec
			outADR.WebURL = webURL
			return nil, getADROut{ADR: outADR, WebURL: webURL}, nil
		}
		sourcePath := strings.TrimSpace(in.SourcePath)
		if sourcePath == "" {
			return nil, getADROut{}, errors.New("id or source_path is required")
		}
		if projectID == "" {
			return nil, getADROut{}, errors.New("project_id is required when querying ADR by source_path")
		}
		rec, err := repo.GetADRBySource(ctx, projectID, effectiveRepoID(ctx, in.RepoID, in.RepoName), sourcePath)
		if err != nil {
			return nil, getADROut{}, err
		}
		webURL := resolveMCPADRWebURL(ctx, repo, publicBaseURL, rec)
		outADR := *rec
		outADR.WebURL = webURL
		return nil, getADROut{ADR: outADR, WebURL: webURL}, nil
	})
}

func registerGetContextPackTool(server *mcp.Server, repo store.Repository, ov openviking.Publisher, publicBaseURL string) {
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
		if pack.Spec != nil {
			specCopy := *pack.Spec
			specCopy.WebURL = resolveMCPSpecWebURL(ctx, repo, publicBaseURL, &specCopy)
			pack.Spec = &specCopy
		}
		for i := range pack.ADRs {
			pack.ADRs[i].WebURL = resolveMCPADRWebURL(ctx, repo, publicBaseURL, &pack.ADRs[i])
		}
		if len(pack.Materials) > 0 {
			byMatID, bySpecSlug := buildMCPMaterialWebURLIndex(ctx, repo, publicBaseURL)
			for i := range pack.Materials {
				if pack.Materials[i].WebURL == "" {
					pack.Materials[i].WebURL = resolveMCPURIWebURL(pack.Materials[i].MaterialID, pack.Materials[i].VikingURI, byMatID, bySpecSlug)
				}
			}
		}
		return nil, *pack, nil
	})
}

func registerProposeNoteTool(server *mcp.Server, proposalSvc *service.ProposalService) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "sdd_propose_note",
		Description: "Submit a pending team decision, note, or spec_delta proposal for human SHA-256 approval.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in proposeNoteIn) (*mcp.CallToolResult, proposeNoteOut, error) {
		actor := actorFromContext(ctx)
		if actor == nil {
			return nil, proposeNoteOut{}, errors.New("unauthorized")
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
		pr, err := proposalSvc.CreateProposal(ctx, service.CreateProposalInput{
			Actor:     *actor,
			RepoID:    repoID,
			SpecID:    in.SpecID,
			Kind:      contracts.ProposalKind(in.Kind),
			Title:     in.Title,
			Body:      in.Body,
			AgentKind: execAgent,
			SessionID: execSession,
		})
		if err != nil {
			return nil, proposeNoteOut{}, err
		}
		return nil, proposeNoteOut{
			ProposalID: pr.ID,
			RepoID:     repoID,
			Status:     string(pr.Status),
			BlobSHA256: pr.BlobSHA256,
			Message:    "Proposal stored as pending; requires admin SHA-256 approval before publishing to viking://resources/team/.",
		}, nil
	})
}
