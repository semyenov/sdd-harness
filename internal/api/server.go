// Пакет api строит HTTP-роутер control-plane на базе Huma v2 (humachi + huma/v2/sse)
// с OpenAPI 3.1, RBAC, постоянным воспроизведением SSE и Streamable HTTP MCP (/mcp).
package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/danielgtaylor/huma/v2/sse"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/sdd-harness/sdd-harness/internal/contextpack"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/jobs"
	sddmcp "github.com/sdd-harness/sdd-harness/internal/mcp"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// SyncEnqueuer позволяет control-plane запускать уникальные задачи River (или прямую синхронизацию в тестах).
type SyncEnqueuer func(ctx context.Context, sourceName string) error

// Dependencies хранит подключенные зависимости для HTTP-сервера control-plane.
type Dependencies struct {
	WorkflowReviewerKeys map[string]string // Reviewer ID to base64 Ed25519 public key of the trusted chat client.
	Repo                 store.Repository
	OV                   openviking.Publisher
	Scanner              *harness.Scanner
	Enqueue              SyncEnqueuer
	Version              string
	RecoveryPageSize     int
	RecoveryLeaseTTL     time.Duration
	RecoveryMaxLeaseTTL  time.Duration
	WebSessionTTL        time.Duration
	SecureCookies        bool
}

type actorCtxKey struct{}

// NewRouter собирает полный chi.Router с Huma v2 OpenAPI 3.1, SSE и /mcp.
func NewRouter(deps Dependencies) (chi.Router, huma.API) {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)

	cfg := huma.DefaultConfig("sdd-harness control-plane", firstNonEmpty(deps.Version, "0.1.0"))
	cfg.Info.Description = "Shared Team Context Hub and Remote SDD Harness Control Plane"
	humaAPI := humachi.New(r, cfg)

	// Публичная проверка работоспособности.
	huma.Register(humaAPI, huma.Operation{
		OperationID: "health",
		Method:      http.MethodGet,
		Path:        "/health",
		Summary:     "Liveness and readiness check",
	}, func(ctx context.Context, _ *struct{}) (*HealthOutput, error) {
		pgOK := deps.Repo.Ping(ctx) == nil
		ovOK := deps.OV == nil || deps.OV.Health(ctx) == nil
		status := "ok"
		if !pgOK || !ovOK {
			status = "degraded"
		}
		return &HealthOutput{Body: HealthBody{
			Status:       status,
			PostgresOK:   pgOK,
			OpenVikingOK: ovOK,
		}}, nil
	})

	// Middleware аутентификации, CSRF и RBAC для операций Huma под /api/.
	humaAPI.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		path := ctx.URL().Path
		method := ctx.Method()
		if !strings.HasPrefix(path, "/api/") {
			next(ctx)
			return
		}
		// Обмен bearer-токена на браузерную cookie-сессию -- публичный эндпоинт.
		if path == "/api/v1/auth/session" && method == http.MethodPost {
			next(ctx)
			return
		}
		res, err := authenticateWithHeaders(
			ctx.Context(),
			deps.Repo,
			ctx.Header("Authorization"),
			ctx.Header("X-Workspace-Token"),
			ctx.Header("Cookie"),
		)
		if err != nil || res == nil || res.Actor == nil {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusUnauthorized, "unauthorized")
			return
		}
		if res.AuthMode == "cookie" && isMutatingMethod(method) {
			if res.Session == nil || !constantTimeEqual(ctx.Header("X-CSRF-Token"), res.Session.CSRFToken) {
				_ = huma.WriteErr(humaAPI, ctx, http.StatusForbidden, "invalid or missing csrf token")
				return
			}
		}
		if res.Actor.Role == contracts.RoleViewer &&
			method != http.MethodGet &&
			method != http.MethodHead &&
			path != "/api/v1/context/pack" &&
			!(path == "/api/v1/auth/session" && method == http.MethodDelete) {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusForbidden, "viewer role is read-only")
			return
		}
		hCtx := huma.WithValue(ctx, actorCtxKey{}, res.Actor)
		hCtx = huma.WithValue(hCtx, authModeCtxKey{}, res.AuthMode)
		if res.Session != nil {
			hCtx = huma.WithValue(hCtx, sessionCtxKey{}, res.Session)
		}
		next(hCtx)
	})

	registerActorRoutes(humaAPI)
	registerWebAuthAndActorsRoutes(humaAPI, deps)
	registerTaskRoutes(humaAPI, deps)
	registerProjectTaskRoutes(humaAPI, deps)
	registerWorkflowRoutes(humaAPI, deps)
	registerWorkflowDecisions(humaAPI, deps)
	registerActionPageRoutes(r, humaAPI, deps)
	registerReviewPageRoute(r, deps)
	registerTaskMailRoutes(humaAPI, deps)
	registerInboxAndThreadHTMLRoutes(r, deps)
	registerSpecRoutes(humaAPI, deps)
	registerSearchRoutes(humaAPI, deps)
	registerPinRoutes(humaAPI, deps)
	registerContextPackRoutes(humaAPI, deps)
	registerContextExplorerRoutes(humaAPI, deps)
	registerOwnershipRoutes(humaAPI, deps)
	registerProposalRoutes(humaAPI, deps)
	registerSourceRoutes(humaAPI, deps)
	registerAdmissionAndAuditRoutes(humaAPI, deps)
	if _, ok := deps.Repo.(store.ReliabilityRepository); ok {
		registerAuditV1Route(r, deps)
		registerRecoveryAndSSERoutes(r, deps)
	} else {
		registerSSERoutes(humaAPI, deps)
	}

	// Монтируем Streamable HTTP MCP на /mcp с той же токен-аутентификацией.
	mcpHandler := sddmcp.NewHandler(deps.Repo, deps.OV, deps.Scanner)
	r.Handle("/mcp", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		actor, err := authenticateRequest(req.Context(), deps.Repo, req.Header.Get("Authorization"), req.Header.Get("X-Workspace-Token"))
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mcpHandler.ServeHTTP(w, req.WithContext(sddmcp.WithActor(req.Context(), actor)))
	}))

	return r, humaAPI
}

func authenticateRequest(ctx context.Context, repo store.Repository, authHeader, wsToken string) (*store.Actor, error) {
	token := strings.TrimSpace(wsToken)
	if token == "" && strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
		token = strings.TrimSpace(authHeader[7:])
	}
	if token == "" {
		return nil, errors.New("missing token")
	}
	return repo.GetActorByTokenHash(ctx, store.HashToken(token))
}

func actorFromCtx(ctx context.Context) *store.Actor {
	a, _ := ctx.Value(actorCtxKey{}).(*store.Actor)
	return a
}

// ActorFromContext извлекает аутентифицированного актора, помещенного middleware аутентификации Huma или HTTP.
func ActorFromContext(ctx context.Context) *store.Actor {
	return actorFromCtx(ctx)
}

// --- DTO и маршруты ---

type HealthBody struct {
	Status       string `json:"status"`
	PostgresOK   bool   `json:"postgres_ok"`
	OpenVikingOK bool   `json:"openviking_ok"`
}

type HealthOutput struct {
	Body HealthBody
}

type MeOutput struct {
	Body struct {
		ID        string         `json:"id"`
		Name      string         `json:"name"`
		Role      contracts.Role `json:"role"`
		AuthMode  string         `json:"auth_mode,omitempty"`
		CSRFToken string         `json:"csrf_token,omitempty"`
	}
}

func registerActorRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "get-me",
		Method:      http.MethodGet,
		Path:        "/api/v1/me",
		Summary:     "Return current authenticated actor and role",
	}, func(ctx context.Context, _ *struct{}) (*MeOutput, error) {
		a := actorFromCtx(ctx)
		if a == nil {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		out := &MeOutput{}
		out.Body.ID = a.ID
		out.Body.Name = a.Name
		out.Body.Role = a.Role
		out.Body.AuthMode = authModeFromCtx(ctx)
		if sess := sessionFromCtx(ctx); sess != nil {
			out.Body.CSRFToken = sess.CSRFToken
		}
		return out, nil
	})
}

type ListSpecsOutput struct {
	Body struct {
		Specs []store.SpecRecord `json:"specs"`
	}
}

type GetSpecInput struct {
	Slug string `path:"slug"`
}

type SpecOutput struct {
	Body store.SpecRecord
}

type ApproveSpecInput struct {
	Slug string `path:"slug"`
	Body struct {
		ExpectedSHA256   string `json:"expected_sha256" minLength:"8"`
		ExpectedRevision int64  `json:"expected_revision" minimum:"1"`
	}
}

func registerSpecRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "list-specs",
		Method:      http.MethodGet,
		Path:        "/api/v1/specs",
		Summary:     "List registered OpenSpec specifications",
	}, func(ctx context.Context, _ *struct{}) (*ListSpecsOutput, error) {
		specs, err := deps.Repo.ListSpecs(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("list specs failed", err)
		}
		out := &ListSpecsOutput{}
		out.Body.Specs = specs
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-spec",
		Method:      http.MethodGet,
		Path:        "/api/v1/specs/{slug}",
		Summary:     "Get a specification and its current Markdown body",
	}, func(ctx context.Context, in *GetSpecInput) (*SpecOutput, error) {
		sp, err := deps.Repo.GetSpecBySlug(ctx, in.Slug)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("spec not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("get spec failed", err)
		}
		return &SpecOutput{Body: *sp}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "approve-spec",
		Method:      http.MethodPost,
		Path:        "/api/v1/specs/{slug}/approve",
		Summary:     "Approve a specification at an exact SHA-256 and revision (admin only)",
	}, func(ctx context.Context, in *ApproveSpecInput) (*SpecOutput, error) {
		a := actorFromCtx(ctx)
		if a == nil || a.Role != contracts.RoleAdmin {
			return nil, huma.Error403Forbidden("admin role required to approve specs")
		}
		sp, err := deps.Repo.ApproveSpec(ctx, in.Slug, in.Body.ExpectedSHA256, in.Body.ExpectedRevision, a.ID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("spec not found")
		}
		if errors.Is(err, store.ErrConflict) {
			return nil, huma.Error409Conflict("spec revision or sha256 mismatch")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("approve spec failed", err)
		}
		_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventSpecUpdated,
			EntityID: sp.ID,
			SpecID:   sp.ID,
			Revision: sp.Revision,
			Summary:  fmt.Sprintf("Spec %q approved by %s", sp.Slug, a.Name),
			Payload:  map[string]any{"slug": sp.Slug, "approved_sha256": sp.ApprovedSHA256},
		})
		return &SpecOutput{Body: *sp}, nil
	})
}

type SearchInput struct {
	Q      string `query:"q" required:"true"`
	Zone   string `query:"zone"`
	Source string `query:"source"`
	Limit  int    `query:"limit" default:"20"`
}

type SearchOutput struct {
	Body struct {
		Hits []store.SearchHit `json:"hits"`
	}
}

type MaterialReadInput struct {
	ID  string `path:"id"`
	SHA string `query:"sha256" required:"true" minLength:"64" maxLength:"64"`
}
type MaterialReadOutput struct {
	Body struct {
		Title string `json:"title"`
		Text  string `json:"text"`
	}
}

func registerSearchRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{OperationID: "read-search-material", Method: http.MethodGet, Path: "/api/v1/materials/{id}", Summary: "Read the selected active material revision"}, func(ctx context.Context, in *MaterialReadInput) (*MaterialReadOutput, error) {
		m, err := deps.Repo.GetMaterial(ctx, in.ID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("material unavailable")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("material read failed")
		}
		if m.Exposure != contracts.ExposureActive || (m.Zone != contracts.ZoneTeam && m.Zone != contracts.ZoneConfirmed) {
			return nil, huma.Error404NotFound("material unavailable")
		}
		if m.BlobSHA256 != in.SHA {
			return nil, huma.Error409Conflict("material revision changed")
		}
		out := &MaterialReadOutput{}
		out.Body.Title = m.Title
		out.Body.Text = m.BodyText
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "search-context",
		Method:      http.MethodGet,
		Path:        "/api/v1/search",
		Summary:     "Search active confirmed and team materials",
	}, func(ctx context.Context, in *SearchInput) (*SearchOutput, error) {
		hits, err := deps.Repo.SearchMaterials(ctx, store.SearchQuery{
			Query:      in.Q,
			Zone:       contracts.ContextZone(in.Zone),
			SourceKind: in.Source,
			Limit:      in.Limit,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("search failed", err)
		}
		out := &SearchOutput{}
		out.Body.Hits = hits
		return out, nil
	})
}

type ContextPackInput struct {
	Body contextpack.Request
}

type ContextPackOutput struct {
	Body contextpack.Response
}

func registerContextPackRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "assemble-context-pack",
		Method:      http.MethodPost,
		Path:        "/api/v1/context/pack",
		Summary:     "Assemble a deduplicated, budgeted task context pack (pinned + team decisions + FTS + OpenViking semantic)",
	}, func(ctx context.Context, in *ContextPackInput) (*ContextPackOutput, error) {
		pack, err := contextpack.Assemble(ctx, deps.Repo, deps.OV, in.Body)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("task not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("assemble context pack failed", err)
		}
		return &ContextPackOutput{Body: *pack}, nil
	})
}

type CreateProposalInput struct {
	Body struct {
		TaskUUID string                 `json:"task_uuid,omitempty" format:"uuid"`
		SpecID   string                 `json:"spec_id,omitempty"`
		Kind     contracts.ProposalKind `json:"kind" default:"note"`
		Title    string                 `json:"title" minLength:"1"`
		Body     string                 `json:"body" minLength:"1"`
	}
}

type ProposalOutput struct {
	Body store.ProposalRecord
}

type ListProposalsInput struct {
	Status string `query:"status"`
}

type ListProposalsOutput struct {
	Body struct {
		Proposals []store.ProposalRecord `json:"proposals"`
	}
}

type ApproveProposalInput struct {
	ID   string `path:"id"`
	Body struct {
		ExpectedSHA256 string `json:"expected_sha256" minLength:"8"`
	}
}

type RejectProposalInput struct {
	ID   string `path:"id"`
	Body struct {
		ExpectedSHA256 string `json:"expected_sha256" minLength:"8"`
		Reason         string `json:"reason,omitempty"`
	}
}

func registerProposalRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "create-proposal",
		Method:      http.MethodPost,
		Path:        "/api/v1/proposals",
		Summary:     "Submit a pending team decision, note, or spec_delta proposal",
	}, func(ctx context.Context, in *CreateProposalInput) (*ProposalOutput, error) {
		a := actorFromCtx(ctx)
		if deps.Scanner == nil {
			return nil, huma.Error503ServiceUnavailable("secret scanner unavailable")
		}
		title, findTitle := deps.Scanner.SanitizeForIngestion(in.Body.Title)
		if len(findTitle) > 0 {
			return nil, huma.Error422UnprocessableEntity("secret detected in proposal title")
		}
		sanitized, findings := deps.Scanner.SanitizeForIngestion(in.Body.Body)
		if len(findings) > 0 {
			return nil, huma.Error422UnprocessableEntity(fmt.Sprintf("secret detected (%s); proposal rejected", findings[0].RuleID))
		}
		kind := in.Body.Kind
		if kind == "" {
			kind = contracts.ProposalNote
		}
		pr, err := deps.Repo.CreateProposal(ctx, in.Body.SpecID, a.ID, kind, title, sanitized, in.Body.TaskUUID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("referenced task or spec not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("create proposal failed", err)
		}
		_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventProposalCreated,
			EntityID: pr.ID,
			SpecID:   pr.SpecID,
			Summary:  fmt.Sprintf("Proposal %q submitted by %s", pr.Title, a.Name),
			Payload:  map[string]any{"proposal_id": pr.ID, "sha256": pr.BlobSHA256},
		})
		return &ProposalOutput{Body: *pr}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-proposals",
		Method:      http.MethodGet,
		Path:        "/api/v1/proposals",
		Summary:     "List team proposals",
	}, func(ctx context.Context, in *ListProposalsInput) (*ListProposalsOutput, error) {
		items, err := deps.Repo.ListProposals(ctx, contracts.ProposalStatus(in.Status))
		if err != nil {
			return nil, huma.Error500InternalServerError("list proposals failed", err)
		}
		out := &ListProposalsOutput{}
		out.Body.Proposals = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "approve-proposal",
		Method:      http.MethodPost,
		Path:        "/api/v1/proposals/{id}/approve",
		Summary:     "Approve a pending proposal by exact SHA-256 and publish to viking://resources/team/ (admin only)",
	}, func(ctx context.Context, in *ApproveProposalInput) (*ProposalOutput, error) {
		a := actorFromCtx(ctx)
		if a == nil || a.Role != contracts.RoleAdmin {
			return nil, huma.Error403Forbidden("admin role required to approve proposals")
		}
		pr, err := deps.Repo.BeginPublication(ctx, in.ID, in.Body.ExpectedSHA256, a.ID)
		if errors.Is(err, store.ErrConflict) {
			if done, e := deps.Repo.GetProposal(ctx, in.ID); e == nil && done.Status == contracts.ProposalApproved && done.BlobSHA256 == in.Body.ExpectedSHA256 {
				return &ProposalOutput{Body: *done}, nil
			}
			return nil, huma.Error409Conflict("proposal status or sha256 mismatch")
		}
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("proposal not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("get proposal failed", err)
		}
		if pr.Status != contracts.ProposalPublishing || pr.BlobSHA256 != in.Body.ExpectedSHA256 {
			return nil, huma.Error409Conflict("proposal status or sha256 mismatch")
		}

		if deps.OV == nil {
			return nil, huma.Error503ServiceUnavailable("publisher unavailable; retry the reviewed revision")
		}
		if deps.Scanner == nil {
			return nil, huma.Error503ServiceUnavailable("secret scanner unavailable; approve rejected fail-closed")
		}
		sanitizedTitle, titleFindings := deps.Scanner.SanitizeForIngestion(pr.Title)
		if len(titleFindings) > 0 {
			return nil, huma.Error422UnprocessableEntity("approve blocked: secret detected in proposal title")
		}
		sanitizedBody, bodyFindings := deps.Scanner.SanitizeForIngestion(pr.BodyText)
		if len(bodyFindings) > 0 {
			return nil, huma.Error422UnprocessableEntity("approve blocked: secret detected in proposal body")
		}
		shortID := pr.ID[:min(8, len(pr.ID))]
		vikingURI := fmt.Sprintf("viking://resources/team/decisions/%s-%s.md", openviking.Slugify(sanitizedTitle), shortID)
		prov := map[string]any{
			"kind":        "team_proposal",
			"proposal_id": pr.ID,
			"author":      pr.AuthorActorID,
			"approved_by": pr.ReviewedBy,
		}
		// Публикуем в OpenViking ДО записи активного материала, чтобы ошибка 502
		// никогда не привела к попаданию неутвержденного предложения в поиск Postgres.
		if err := deps.OV.PutResource(ctx, vikingURI, sanitizedTitle, sanitizedBody, prov); err != nil {
			return nil, huma.Error502BadGateway("publish to openviking failed")
		}
		matIn := store.UpsertMaterialInput{
			ExternalKey:   "team:proposal:" + pr.ID,
			Zone:          contracts.ZoneTeam,
			VikingURI:     vikingURI,
			Title:         sanitizedTitle,
			BodyText:      sanitizedBody,
			Provenance:    prov,
			SourceVersion: pr.BlobSHA256[:min(12, len(pr.BlobSHA256))],
			TOC:           harness.ExtractMarkdownTOC(sanitizedBody),
		}
		var mat *store.MaterialRecord
		if rel, ok := deps.Repo.(store.ReliabilityRepository); ok {
			res, cErr := rel.CommitSourceVersion(ctx, store.AtomicIngestInput{
				TransitionKey: "team:proposal:" + pr.ID + ":" + pr.BlobSHA256,
				Material:      matIn,
				EventSpecID:   pr.SpecID,
				EventSummary:  fmt.Sprintf("Approved team %s: %s", pr.Kind, sanitizedTitle),
				EventPayload:  map[string]any{"proposal_id": pr.ID, "viking_uri": vikingURI, "sha256": pr.BlobSHA256},
			})
			if cErr != nil {
				if errors.Is(cErr, store.ErrOwnershipConflict) {
					return nil, huma.Error409Conflict("canonical URI ownership conflict")
				}
				return nil, huma.Error500InternalServerError("publish team material failed")
			}
			if res.Intent != nil {
				_ = rel.MarkPublicationIntentResult(ctx, res.Intent.ID, store.PublicationConfirmed, "")
			}
			mat = res.Material
		} else {
			var uErr error
			mat, _, uErr = deps.Repo.UpsertMaterial(ctx, matIn)
			if uErr != nil {
				return nil, huma.Error500InternalServerError("publish team material failed")
			}
		}

		approved, err := deps.Repo.ApproveProposal(ctx, pr.ID, in.Body.ExpectedSHA256, pr.ReviewedBy, mat.ID)
		if errors.Is(err, store.ErrConflict) {
			return nil, huma.Error409Conflict("proposal concurrently modified")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("approve proposal failed", err)
		}

		if deps.OV != nil {
			if teamMats, lErr := deps.Repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneTeam}); lErr == nil {
				entries := make([]openviking.DirectoryEntry, 0, len(teamMats))
				for _, m := range teamMats {
					entries = append(entries, openviking.DirectoryEntry{
						URI: m.VikingURI, Title: m.Title, Zone: string(m.Zone), SourceVersion: m.SourceVersion,
					})
				}
				_ = openviking.PublishDirectoryOverviews(ctx, deps.OV, entries)
			}
		}

		if _, ok := deps.Repo.(store.ReliabilityRepository); !ok {
			_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
				Kind:     contracts.EventContextUpdated,
				EntityID: mat.ID,
				SpecID:   pr.SpecID,
				Revision: mat.Revision,
				Summary:  fmt.Sprintf("Approved team %s: %s", pr.Kind, pr.Title),
				Payload:  map[string]any{"material_id": mat.ID, "viking_uri": vikingURI, "sha256": pr.BlobSHA256},
			})
		}
		return &ProposalOutput{Body: *approved}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "reject-proposal",
		Method:      http.MethodPost,
		Path:        "/api/v1/proposals/{id}/reject",
		Summary:     "Reject a pending proposal by exact SHA-256 without publishing to OpenViking (admin only)",
	}, func(ctx context.Context, in *RejectProposalInput) (*ProposalOutput, error) {
		a := actorFromCtx(ctx)
		if a == nil || a.Role != contracts.RoleAdmin {
			return nil, huma.Error403Forbidden("admin role required to reject proposals")
		}
		safeReason := ""
		if reason := strings.TrimSpace(in.Body.Reason); reason != "" {
			if deps.Scanner != nil {
				sanitized, findings := deps.Scanner.SanitizeForIngestion(reason)
				if len(findings) == 0 {
					reason = sanitized
				} else {
					reason = "[REDACTED]"
				}
			}
			if len(reason) > 160 {
				reason = reason[:160] + "..."
			}
			safeReason = reason

		}
		rejected, err := deps.Repo.RejectProposal(ctx, in.ID, in.Body.ExpectedSHA256, a.ID, safeReason)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("proposal not found")
		}
		if errors.Is(err, store.ErrConflict) {
			return nil, huma.Error409Conflict("proposal status or sha256 mismatch")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("reject proposal failed", err)
		}
		summary := fmt.Sprintf("Proposal %q rejected by %s", rejected.Title, a.Name)
		_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventProposalRejected,
			EntityID: rejected.ID,
			SpecID:   rejected.SpecID,
			Summary:  summary,
			Payload: map[string]any{
				"proposal_id": rejected.ID,
				"sha256":      rejected.BlobSHA256,
				"reason":      safeReason,
				"reviewed_by": a.ID,
			},
		})
		return &ProposalOutput{Body: *rejected}, nil
	})
}

type UpsertSourceInput struct {
	Body struct {
		Name    string         `json:"name" minLength:"1"`
		Kind    string         `json:"kind" enum:"git,confluence_dc"`
		Config  map[string]any `json:"config"`
		Enabled *bool          `json:"enabled,omitempty"`
		SyncNow bool           `json:"sync_now,omitempty"`
	}
}

type SourceOutput struct {
	Body store.Source
}

type SyncSourceInput struct {
	Body struct {
		SourceName          string `json:"source_name,omitempty"`
		RepublishOpenViking bool   `json:"republish_openviking,omitempty"`
	}
}

type SyncSourceOutput struct {
	Body struct {
		Queued      bool `json:"queued"`
		Republished int  `json:"republished,omitempty"`
	}
}

type ListSourcesOutput struct {
	Body struct {
		Sources []store.Source `json:"sources"`
	}
}

func registerSourceRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "list-sources",
		Method:      http.MethodGet,
		Path:        "/api/v1/sources",
		Summary:     "List registered Git and Confluence Data Center sources",
	}, func(ctx context.Context, _ *struct{}) (*ListSourcesOutput, error) {
		srcs, err := deps.Repo.ListSources(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("list sources failed", err)
		}
		out := &ListSourcesOutput{}
		out.Body.Sources = srcs
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "upsert-source",
		Method:      http.MethodPost,
		Path:        "/api/v1/sources",
		Summary:     "Register or update a Git or Confluence Data Center source (admin only)",
	}, func(ctx context.Context, in *UpsertSourceInput) (*SourceOutput, error) {
		a := actorFromCtx(ctx)
		if a == nil || a.Role != contracts.RoleAdmin {
			return nil, huma.Error403Forbidden("admin role required to manage sources")
		}
		enabled := true
		if in.Body.Enabled != nil {
			enabled = *in.Body.Enabled
		}
		src := store.Source{
			Name:    strings.TrimSpace(in.Body.Name),
			Kind:    in.Body.Kind,
			Config:  in.Body.Config,
			Enabled: enabled,
		}
		if src.Name == "" {
			return nil, huma.Error400BadRequest("source name is required")
		}
		if err := deps.Repo.UpsertSource(ctx, src); err != nil {
			return nil, huma.Error500InternalServerError("upsert source failed", err)
		}
		saved, err := deps.Repo.GetSourceByName(ctx, src.Name)
		if err != nil {
			return nil, huma.Error500InternalServerError("load saved source failed", err)
		}
		if in.Body.SyncNow && saved.Enabled {
			enqueue := deps.Enqueue
			if enqueue == nil {
				enqueue = func(c context.Context, name string) error {
					return jobs.RunSourceSyncByName(c, deps.Repo, deps.OV, deps.Scanner, name)
				}
			}
			if err := enqueue(ctx, saved.Name); err != nil {
				return nil, huma.Error500InternalServerError("source may already be saved; immediate sync failed; retry the named sync")
			}
		}
		return &SourceOutput{Body: *saved}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "sync-sources",
		Method:      http.MethodPost,
		Path:        "/api/v1/sources/sync",
		Summary:     "Trigger Git/Confluence sync or rebuild OpenViking projection from Postgres",
	}, func(ctx context.Context, in *SyncSourceInput) (*SyncSourceOutput, error) {
		out := &SyncSourceOutput{}
		if in.Body.RepublishOpenViking {
			if deps.Scanner == nil {
				return nil, huma.Error503ServiceUnavailable("secret scanner unavailable; republish rejected fail-closed")
			}
			if deps.OV == nil {
				return nil, huma.Error503ServiceUnavailable("openviking publisher unavailable")
			}
			mats, err := deps.Repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam})
			if err != nil {
				return nil, huma.Error500InternalServerError("list active materials failed")
			}
			// Дедуплицируем по VikingURI (отдавая приоритет каноническому openspec/specs/ и самому свежему UpdatedAt),
			// чтобы OpenViking никогда не получал последовательные перезаписи одного и того же URI.
			byURI := make(map[string]store.MaterialRecord, len(mats))
			for _, m := range mats {
				prev, exists := byURI[m.VikingURI]
				if !exists {
					byURI[m.VikingURI] = m
					continue
				}
				curCanonical := strings.Contains(m.ExternalKey, ":openspec/specs/")
				prevCanonical := strings.Contains(prev.ExternalKey, ":openspec/specs/")
				if (curCanonical && !prevCanonical) || (curCanonical == prevCanonical && m.UpdatedAt.After(prev.UpdatedAt)) {
					byURI[m.VikingURI] = m
				}
			}
			uris := make([]string, 0, len(byURI))
			for uri := range byURI {
				uris = append(uris, uri)
			}
			sort.Strings(uris)
			// Fail-closed сканирование заголовков и тел всех материалов ДО отправки в OpenViking.
			sanitizedTitles := make(map[string]string, len(uris))
			sanitizedBodies := make(map[string]string, len(uris))
			for _, uri := range uris {
				m := byURI[uri]
				cleanTitle, titleFindings := deps.Scanner.SanitizeForIngestion(m.Title)
				if len(titleFindings) > 0 {
					return nil, huma.Error422UnprocessableEntity("republish blocked: secret detected in material title")
				}
				cleanBody, bodyFindings := deps.Scanner.SanitizeForIngestion(m.BodyText)
				if len(bodyFindings) > 0 {
					return nil, huma.Error422UnprocessableEntity("republish blocked: secret detected in active material")
				}
				sanitizedTitles[uri] = cleanTitle
				sanitizedBodies[uri] = cleanBody
			}
			entries := make([]openviking.DirectoryEntry, 0, len(uris))
			for _, uri := range uris {
				m := byURI[uri]
				if err := deps.OV.PutResource(ctx, m.VikingURI, sanitizedTitles[uri], sanitizedBodies[uri], m.Provenance); err != nil {
					return nil, huma.Error502BadGateway("republish to openviking failed")
				}
				entries = append(entries, openviking.DirectoryEntry{
					URI: m.VikingURI, Title: sanitizedTitles[uri], Zone: string(m.Zone), SourceVersion: m.SourceVersion,
				})
				out.Body.Republished++
			}
			_ = openviking.PublishDirectoryOverviews(ctx, deps.OV, entries)
			_ = openviking.PublishBuiltinSkills(ctx, deps.OV)
			return out, nil
		}

		enqueue := deps.Enqueue
		if enqueue == nil {
			enqueue = func(c context.Context, name string) error {
				return jobs.RunSourceSyncByName(c, deps.Repo, deps.OV, deps.Scanner, name)
			}
		}
		if in.Body.SourceName != "" {
			if err := enqueue(ctx, in.Body.SourceName); err != nil {
				return nil, huma.Error500InternalServerError("sync source failed")
			}
		} else {
			srcs, err := deps.Repo.ListSources(ctx)
			if err != nil {
				return nil, huma.Error500InternalServerError("list sources failed", err)
			}
			failed := false
			for _, s := range srcs {
				if !s.Enabled {
					continue
				}
				if err := enqueue(ctx, s.Name); err != nil {
					failed = true
				}
			}
			if failed {
				return nil, huma.Error500InternalServerError("one or more source syncs failed; retry sync")
			}
		}
		out.Body.Queued = true
		return out, nil
	})
}

type RecordAdmissionInput struct {
	Body contracts.Admission
}

type AdmissionOutput struct {
	Body contracts.Admission
}

type ListAdmissionsInput struct {
	SpecID string `query:"spec_id"`
	Limit  int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

type ListAdmissionsOutput struct {
	Body struct {
		Admissions []contracts.Admission `json:"admissions"`
	}
}

type AuditBatchInput struct {
	Body struct {
		Events []contracts.AuditEvent `json:"events"`
	}
}

type AuditBatchOutput struct {
	Body struct {
		Accepted int `json:"accepted"`
	}
}

type ListAuditInput struct {
	SessionID string `query:"session_id"`
	Decision  string `query:"decision"`
	Limit     int    `query:"limit" default:"100" minimum:"1" maximum:"500"`
}

type ListAuditOutput struct {
	Body struct {
		Events []contracts.AuditEvent `json:"events"`
	}
}

func registerAdmissionAndAuditRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "list-admissions",
		Method:      http.MethodGet,
		Path:        "/api/v1/admissions",
		Summary:     "List recent deterministic Stop-gate admissions ordered newest-first",
	}, func(ctx context.Context, in *ListAdmissionsInput) (*ListAdmissionsOutput, error) {
		items, err := deps.Repo.ListAdmissions(ctx, strings.TrimSpace(in.SpecID), in.Limit)
		if err != nil {
			return nil, huma.Error500InternalServerError("list admissions failed", err)
		}
		out := &ListAdmissionsOutput{}
		out.Body.Admissions = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "record-admission",
		Method:      http.MethodPost,
		Path:        "/api/v1/admissions",
		Summary:     "Record deterministic Stop gate admission bound to (spec_id, spec_sha256, commit_sha)",
	}, func(ctx context.Context, in *RecordAdmissionInput) (*AdmissionOutput, error) {
		a := actorFromCtx(ctx)
		adm := in.Body
		if adm.ActorID == "" && a != nil {
			adm.ActorID = a.ID
		}
		saved, err := deps.Repo.RecordAdmission(ctx, adm)
		if err != nil {
			return nil, huma.Error500InternalServerError("record admission failed", err)
		}
		_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventAdmissionRecorded,
			EntityID: saved.ID,
			SpecID:   saved.SpecID,
			Summary:  fmt.Sprintf("Admission recorded for %s@%s (passed=%v)", saved.RepoName, saved.CommitSHA[:min(12, len(saved.CommitSHA))], saved.ChecksPassed),
			Payload:  map[string]any{"commit_sha": saved.CommitSHA, "spec_sha256": saved.SpecSHA256, "passed": saved.ChecksPassed},
		})
		return &AdmissionOutput{Body: *saved}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-audit-events",
		Method:      http.MethodGet,
		Path:        "/api/v1/audit",
		Summary:     "List redacted hook audit telemetry ordered newest-first",
	}, func(ctx context.Context, in *ListAuditInput) (*ListAuditOutput, error) {
		fetchLimit := 200
		if in.Limit > fetchLimit {
			fetchLimit = in.Limit
		}
		items, err := deps.Repo.ListAuditEvents(ctx, store.AuditFilter{
			SessionID: in.SessionID,
			Decision:  in.Decision,
			Limit:     fetchLimit,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("list audit events failed", err)
		}
		actor := actorFromCtx(ctx)
		visible := make([]contracts.AuditEvent, 0, len(items))
		for _, ev := range items {
			if strings.Contains(ev.Reason, "audience=restricted") {
				if actor == nil || (actor.Role != contracts.RoleAdmin && ev.ActorID != actor.ID) {
					continue
				}
			}
			visible = append(visible, ev)
			if in.Limit > 0 && len(visible) >= in.Limit {
				break
			}
		}
		out := &ListAuditOutput{}
		out.Body.Events = visible
		return out, nil
	})

	if _, ok := deps.Repo.(store.ReliabilityRepository); !ok {
		huma.Register(api, huma.Operation{
			OperationID: "ingest-audit-batch",
			Method:      http.MethodPost,
			Path:        "/api/v1/audit/batch",
			Summary:     "Ingest redacted hook audit telemetry from harnessd",
		}, func(ctx context.Context, in *AuditBatchInput) (*AuditBatchOutput, error) {
			if err := deps.Repo.InsertAuditEvents(ctx, in.Body.Events); err != nil {
				return nil, huma.Error500InternalServerError("insert audit events failed", err)
			}
			out := &AuditBatchOutput{}
			out.Body.Accepted = len(in.Body.Events)
			return out, nil
		})
	}
}

type EventsStreamInput struct {
	Since       int64  `query:"since"`
	LastEventID string `header:"Last-Event-ID"`
	Once        bool   `query:"once"` // вспомогательный флаг для тестов: закрыть поток после воспроизведения накопленных событий
}

func registerSSERoutes(api huma.API, deps Dependencies) {
	sse.Register(api, huma.Operation{
		OperationID: "stream-events",
		Method:      http.MethodGet,
		Path:        "/api/v1/events",
		Summary:     "Persistent SSE stream with Last-Event-ID replay and Postgres LISTEN/NOTIFY",
	}, map[string]any{
		"sdd": contracts.Event{},
	}, func(ctx context.Context, in *EventsStreamInput, send sse.Sender) {
		since := in.Since
		if in.LastEventID != "" {
			if parsed, err := strconv.ParseInt(strings.TrimSpace(in.LastEventID), 10, 64); err == nil && parsed > since {
				since = parsed
			}
		}

		subCh, cancelSub, err := deps.Repo.SubscribeEvents(ctx)
		if err == nil {
			defer cancelSub()
		}

		// Сбрасываем заголовки HTTP 200 SSE немедленно, чтобы клиенты не блокировались на пустом списке событий.
		if !in.Once {
			if err := send(sse.Message{Comment: "connected"}); err != nil {
				return
			}
		}

		actor := actorFromCtx(ctx)
		sendPending := func() bool {
			events, listErr := deps.Repo.ListEventsSince(ctx, since, 200)
			if listErr != nil {
				return false
			}
			for _, ev := range events {
				if !canActorSeeEvent(ctx, deps.Repo, actor, ev) {
					since = ev.Seq
					continue
				}
				if err := send(sse.Message{
					IDString: strconv.FormatInt(ev.Seq, 10),
					Data:     ev,
				}); err != nil {
					return false
				}
				since = ev.Seq
			}
			return true
		}

		if !sendPending() || in.Once {
			return
		}

		heartbeat := time.NewTicker(25 * time.Second)
		defer heartbeat.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-subCh:
				if !ok {
					return
				}
				if !sendPending() {
					return
				}
			case <-heartbeat.C:
				if err := send(sse.Message{Comment: "ping"}); err != nil {
					return
				}
			}
		}
	})
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
