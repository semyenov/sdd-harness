// Пакет api строит HTTP-роутер control-plane на базе Huma v2 (humachi + huma/v2/sse)
// с OpenAPI 3.1, RBAC, постоянным воспроизведением SSE и Streamable HTTP MCP (/mcp).
package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/sdd-harness/sdd-harness/internal/backup"
	"github.com/sdd-harness/sdd-harness/internal/contextpack"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/jobs"
	sddmcp "github.com/sdd-harness/sdd-harness/internal/mcp"
	"github.com/sdd-harness/sdd-harness/internal/notify"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// SyncEnqueuer позволяет control-plane запускать уникальные задачи River (или прямую синхронизацию в тестах).
type SyncEnqueuer func(ctx context.Context, sourceName string) error

// WatchdogStatusProvider предоставляет потокобезопасный снимок состояния Auto-Heal Watchdog.
type WatchdogStatusProvider interface {
	Status() openviking.WatchdogStatus
}

// Dependencies хранит подключенные зависимости для HTTP-сервера control-plane.
type Dependencies struct {
	WorkflowReviewerKeys map[string]string // Reviewer ID to base64 Ed25519 public key of the trusted chat client.
	Repo                 store.Repository
	OV                   openviking.Publisher
	OVWatchdog           WatchdogStatusProvider
	Backups              *backup.Manager
	Scanner              *security.Scanner
	Enqueue                 SyncEnqueuer
	ConnectorRuntime        *jobs.ConnectorRuntime
	ConnectorIngestEnqueuer func(ctx context.Context, trigger contracts.ConnectorIngestTrigger) (string, error)
	NotifyDispatcher        *notify.Dispatcher
	NotifyEnqueuer          func(ctx context.Context, ev contracts.NotificationEvent) error
	WavePlanProvider        func(ctx context.Context) (openspec.WavePlanReport, error)
	Version                 string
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
	r.Use(middleware.RequestID)
	crossOriginProtection := http.NewCrossOriginProtection()
	r.Use(crossOriginProtection.Handler)
	serverVersion := firstNonEmpty(deps.Version, "0.1.0")
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("X-SDD-Version", serverVersion)
			// Никогда не доверяем клиентским заголовкам X-OpenViking-* (анти-спуфинг).
			for k := range req.Header {
				if strings.HasPrefix(strings.ToLower(k), "x-openviking-") {
					req.Header.Del(k)
				}
			}
			reqID := strings.TrimSpace(req.Header.Get("X-Request-ID"))
			if reqID == "" {
				reqID = middleware.GetReqID(req.Context())
			}
			if reqID != "" {
				req = req.WithContext(openviking.WithRequestID(req.Context(), reqID))
			}
			next.ServeHTTP(w, req)
		})
	})
	registerStaticAssetRoutes(r)

	cfg := huma.DefaultConfig("CTX Hub API", firstNonEmpty(deps.Version, "0.1.0"))
	cfg.Info.Description = "Shared Team Context Hub (CTX Hub)"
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
		body := HealthBody{
			Status:       status,
			PostgresOK:   pgOK,
			OpenVikingOK: ovOK,
		}
		if deps.Backups != nil {
			st := deps.Backups.Status()
			body.BackupEnabled = st.Enabled
			body.BackupStatus = st.Status
			body.LastBackupAt = st.LastBackupAt
			body.LastBackupSHA256 = st.LastBackupSHA256
		}
		if deps.OVWatchdog != nil {
			wst := deps.OVWatchdog.Status()
			body.OpenVikingWatchdog = &wst
		}
		return &HealthOutput{Body: body}, nil
	})

	// Middleware аутентификации, CSRF и RBAC для операций Huma под /api/.
	humaAPI.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		path := ctx.URL().Path
		method := ctx.Method()
		if !strings.HasPrefix(path, "/api/") {
			next(ctx)
			return
		}
		if strings.HasPrefix(path, "/api/v1/actors") || path == "/api/v1/ui/search" || strings.HasPrefix(path, "/api/v1/ui/notifications") {
			ctx.SetHeader("Cache-Control", "no-store")
		}
		// Обмен bearer-токена на браузерную cookie-сессию -- публичный эндпоинт, но запрещен для executor != human.
		if path == "/api/v1/auth/session" && method == http.MethodPost {
			execVals, agentVals, _ := collectIdentityHeadersFromHuma(ctx)
			if resolveExecutorFromHeaders("token", nil, execVals, agentVals, nil, false).Kind != contracts.ExecutorHuman {
				_ = huma.WriteErr(humaAPI, ctx, http.StatusForbidden, "agent executor cannot create human browser session")
				return
			}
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
		if err != nil || res == nil || res.Actor == nil || !res.Actor.Active {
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
			!strings.HasPrefix(path, "/api/v1/ui/notifications") &&
			!(path == "/api/v1/auth/session" && method == http.MethodDelete) {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusForbidden, "viewer role is read-only")
			return
		}
		hCtx := huma.WithValue(ctx, actorCtxKey{}, res.Actor)
		hCtx = huma.WithValue(hCtx, authModeCtxKey{}, res.AuthMode)
		hCtx = huma.WithContext(hCtx, openviking.WithActorIdentity(hCtx.Context(), "default", res.Actor.ID, "user"))
		if res.Session != nil {
			hCtx = huma.WithValue(hCtx, sessionCtxKey{}, res.Session)
		}
		execVals, agentVals, sessionVals := collectIdentityHeadersFromHuma(ctx)
		exec := resolveExecutorFromHeaders(
			res.AuthMode,
			res.Session,
			execVals,
			agentVals,
			sessionVals,
			false,
		)
		hCtx = huma.WithValue(hCtx, executorCtxKey{}, exec)
		next(hCtx)
	})

	sseHub := newSSEActorHub()
	registerActorRoutes(humaAPI)
	registerWebAuthAndActorsRoutes(humaAPI, deps)
	registerActorLifecycleRoutes(humaAPI, deps, sseHub)
	registerTeamPageRoutes(r, deps, sseHub)
	registerTaskRoutes(humaAPI, deps)
	registerProjectTaskRoutes(humaAPI, deps)
	registerWorkflowRoutes(humaAPI, deps)
	registerWorkflowDecisions(humaAPI, deps)
	registerActionPageRoutes(r, humaAPI, deps)
	registerAgentLeaseRoutes(r, humaAPI, deps)
	registerRepoRoutes(r, humaAPI, deps)
	registerTaskHandoffRoutes(r, humaAPI, deps)
	registerReviewPageRoute(r, deps)
	registerTaskMailRoutes(humaAPI, deps)
	registerTaskSubscriptionRoutes(humaAPI, deps)
	registerInboxAndThreadHTMLRoutes(r, deps)
	registerDecisionActionRoutes(humaAPI, deps)
	registerProposalHTMLRoutes(r, deps)
	registerSpecRoutes(humaAPI, deps)
	registerSearchRoutes(humaAPI, deps)
	registerUISearchRoutes(humaAPI, deps)
	registerUINotificationRoutes(humaAPI, deps, newUINotificationReadStore())
	registerPinRoutes(humaAPI, deps)
	registerContextPackRoutes(humaAPI, deps)
	registerOwnershipRoutes(humaAPI, deps)
	registerProposalRoutes(humaAPI, deps)
	registerSourceRoutes(humaAPI, deps)
	registerConnectorRoutes(humaAPI, deps)
	registerOpenVikingOpsRoutes(humaAPI, deps)
	registerOpenVikingACLBackupRoutes(humaAPI, deps)
	registerBackupRoutes(humaAPI, deps)
	registerAdmissionAndAuditRoutes(humaAPI, deps)
	registerAuditV1Route(r, deps)
	registerRecoveryAndSSERoutes(r, deps, sseHub)

	// Монтируем Streamable HTTP MCP на /mcp с той же токен-аутентификацией.
	mcpHandler := sddmcp.NewHandler(deps.Repo, deps.OV, deps.Scanner)
	r.Handle("/mcp", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		actor, err := authenticateRequest(req.Context(), deps.Repo, req.Header.Get("Authorization"), req.Header.Get("X-Workspace-Token"))
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		exec := resolveExecutorFromHeaders(
			"token",
			nil,
			req.Header.Values(HeaderExecutorKind),
			req.Header.Values(HeaderAgentKind),
			req.Header.Values(HeaderAgentSession),
			true,
		)
		mCtx := sddmcp.WithActor(req.Context(), actor)
		mCtx = store.WithProposalExecutor(mCtx, exec.Kind, exec.AgentKind, exec.SessionID)
		mcpHandler.ServeHTTP(w, req.WithContext(mCtx))
	}))

	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		renderErrorPage(w, req, deps, http.StatusNotFound, "")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, req *http.Request) {
		renderErrorPage(w, req, deps, http.StatusMethodNotAllowed, "")
	})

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
	Status             string                     `json:"status"`
	PostgresOK         bool                       `json:"postgres_ok"`
	OpenVikingOK       bool                       `json:"openviking_ok"`
	BackupEnabled      bool                       `json:"backup_enabled,omitempty"`
	BackupStatus       string                     `json:"backup_status,omitempty"`
	LastBackupAt       *time.Time                 `json:"last_backup_at,omitempty"`
	LastBackupSHA256   string                     `json:"last_backup_sha256,omitempty"`
	OpenVikingWatchdog *openviking.WatchdogStatus `json:"openviking_watchdog,omitempty"`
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
		if err := requireHumanExecutor(ctx); err != nil {
			return nil, err
		}
		sp, status, msg := approveSpecCore(ctx, deps, actorFromCtx(ctx), in.Slug, in.Body.ExpectedSHA256, in.Body.ExpectedRevision)
		if status != http.StatusOK {
			return nil, huma.NewError(status, msg)
		}
		return &SpecOutput{Body: *sp}, nil
	})
}

type SearchInput struct {
	Q              string  `query:"q" required:"true"`
	RepoName       string  `query:"repo_name"`
	Repo           string  `query:"repo"`
	Zone           string  `query:"zone"`
	Source         string  `query:"source"`
	Mode           string  `query:"mode" default:"hybrid"`
	TargetURI      string  `query:"target_uri"`
	ScoreThreshold float64 `query:"score_threshold"`
	Limit          int     `query:"limit" default:"20"`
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
		repoName := strings.TrimSpace(in.RepoName)
		if repoName == "" {
			repoName = strings.TrimSpace(in.Repo)
		}
		hits, _, err := contextpack.HybridSearch(ctx, deps.Repo, deps.OV, contextpack.SearchOptions{
			Query:          in.Q,
			RepoName:       repoName,
			Zone:           contracts.ContextZone(in.Zone),
			SourceKind:     in.Source,
			Mode:           in.Mode,
			TargetURI:      in.TargetURI,
			ScoreThreshold: in.ScoreThreshold,
			Limit:          in.Limit,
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
		exec := executorFromCtx(ctx)
		propAgent := ""
		if exec.Kind == contracts.ExecutorAgent {
			propAgent = exec.AgentKind
		}
		pr, err := deps.Repo.CreateProposal(store.WithProposalExecutor(ctx, exec.Kind, propAgent, exec.SessionID), in.Body.SpecID, a.ID, kind, title, sanitized, in.Body.TaskUUID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("referenced task or spec not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("create proposal failed", err)
		}
		auditAgent, auditSession := auditAgentAndSession(ctx)
		_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
			OccurredAt: time.Now().UTC(),
			ActorID:    a.ID,
			AgentKind:  auditAgent,
			SessionID:  auditSession,
			Phase:      contracts.PhaseSpec,
			HookEvent:  "proposal.created",
			Decision:   "allow",
			Audience:   store.AudienceTeam,
			Reason:     "proposal_id=" + pr.ID,
		}})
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
		OperationID: "get-proposal",
		Method:      http.MethodGet,
		Path:        "/api/v1/proposals/{id}",
		Summary:     "Get a single team proposal by ID",
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*ProposalOutput, error) {
		pr, err := deps.Repo.GetProposal(ctx, strings.TrimSpace(in.ID))
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("proposal not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("get proposal failed", err)
		}
		return &ProposalOutput{Body: *pr}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "approve-proposal",
		Method:      http.MethodPost,
		Path:        "/api/v1/proposals/{id}/approve",
		Summary:     "Approve a pending proposal by exact SHA-256 and publish to viking://resources/team/ (admin only)",
	}, func(ctx context.Context, in *ApproveProposalInput) (*ProposalOutput, error) {
		if err := requireHumanExecutor(ctx); err != nil {
			return nil, err
		}
		approved, status, msg := approveProposalCore(ctx, deps, actorFromCtx(ctx), in.ID, in.Body.ExpectedSHA256)
		if status != http.StatusOK {
			return nil, huma.NewError(status, msg)
		}
		return &ProposalOutput{Body: *approved}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "reject-proposal",
		Method:      http.MethodPost,
		Path:        "/api/v1/proposals/{id}/reject",
		Summary:     "Reject a pending proposal by exact SHA-256 without publishing to OpenViking (admin only)",
	}, func(ctx context.Context, in *RejectProposalInput) (*ProposalOutput, error) {
		if err := requireHumanExecutor(ctx); err != nil {
			return nil, err
		}
		rejected, status, msg := rejectProposalCore(ctx, deps, actorFromCtx(ctx), in.ID, in.Body.ExpectedSHA256, in.Body.Reason)
		if status != http.StatusOK {
			return nil, huma.NewError(status, msg)
		}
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
				if m.Exposure != contracts.ExposureActive {
					continue
				}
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
			batchItems := make([]openviking.BatchResource, 0, len(uris))
			for _, uri := range uris {
				m := byURI[uri]
				batchItems = append(batchItems, openviking.BatchResource{
					URI:      m.VikingURI,
					Title:    sanitizedTitles[uri],
					Markdown: sanitizedBodies[uri],
					Meta:     m.Provenance,
				})
				entries = append(entries, openviking.DirectoryEntry{
					URI: m.VikingURI, Title: sanitizedTitles[uri], Zone: string(m.Zone), SourceVersion: m.SourceVersion,
				})
			}
			if batchPub, ok := deps.OV.(openviking.BatchPublisher); ok {
				if err := batchPub.BatchPutResources(ctx, "viking://resources", batchItems); err != nil {
					return nil, huma.Error502BadGateway("republish to openviking failed")
				}
				out.Body.Republished = len(batchItems)
			} else {
				for _, item := range batchItems {
					if err := deps.OV.PutResource(ctx, item.URI, item.Title, item.Markdown, item.Meta); err != nil {
						return nil, huma.Error502BadGateway("republish to openviking failed")
					}
					out.Body.Republished++
				}
			}
			if deleter, ok := deps.OV.(openviking.Deleter); ok {
				if owners, err := deps.Repo.ListURIOwnership(ctx); err == nil {
					for _, own := range owners {
						if _, active := byURI[own.VikingURI]; active {
							continue
						}
						if own.PublicationStatus == store.PublicationPendingDelete || own.PublicationStatus == store.PublicationDegraded {
							if mat, err := deps.Repo.GetMaterial(ctx, own.MaterialID); err == nil && mat.Exposure == contracts.ExposureRevoked {
								_ = deleter.Rm(ctx, own.VikingURI, false)
							}
						}
					}
				}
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
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		items, err := deps.Repo.ListAuditEvents(ctx, store.AuditFilter{
			SessionID:     in.SessionID,
			Decision:      in.Decision,
			ViewerActorID: actor.ID,
			ViewerIsAdmin: actor.Role == contracts.RoleAdmin,
			EnforceACL:    true,
			Limit:         in.Limit,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("list audit events failed", err)
		}
		out := &ListAuditOutput{}
		out.Body.Events = items
		return out, nil
	})

	registerAuditExportRoute(api, deps)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
