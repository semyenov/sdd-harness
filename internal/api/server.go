// Пакет api строит HTTP-роутер control-plane на базе Huma v2 (humachi + huma/v2/sse)
// с OpenAPI 3.1, RBAC, постоянным воспроизведением SSE и Streamable HTTP MCP (/mcp).
package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/sdd-harness/sdd-harness/internal/backup"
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
	WorkflowReviewerKeys    map[string]string // Reviewer ID to base64 Ed25519 public key of the trusted chat client.
	Repo                    store.Repository
	OV                      openviking.Publisher
	OVWatchdog              WatchdogStatusProvider
	Backups                 *backup.Manager
	Scanner                 *security.Scanner
	Enqueue                 SyncEnqueuer
	ConnectorRuntime        *jobs.ConnectorRuntime
	ConnectorIngestEnqueuer func(ctx context.Context, trigger contracts.ConnectorIngestTrigger) (string, error)
	NotifyDispatcher        *notify.Dispatcher
	NotifyEnqueuer          func(ctx context.Context, ev contracts.NotificationEvent) error
	WavePlanProvider        func(ctx context.Context) (openspec.WavePlanReport, error)
	Version                 string
	PublicBaseURL           string
	RecoveryPageSize        int
	RecoveryLeaseTTL        time.Duration
	RecoveryMaxLeaseTTL     time.Duration
	WebSessionTTL           time.Duration
	SecureCookies           bool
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
		hCtx = huma.WithValue(hCtx, activeRepoCtxKey{}, resolveActiveRepoFromHuma(ctx))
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
	registerADRRoutes(humaAPI, deps)
	registerADRUIRoutes(r, deps)
	registerSourceRoutes(humaAPI, deps)
	registerConnectorRoutes(humaAPI, deps)
	registerOpenVikingOpsRoutes(humaAPI, deps)
	registerOpenVikingACLBackupRoutes(humaAPI, deps)
	registerBackupRoutes(humaAPI, deps)
	registerAdmissionAndAuditRoutes(humaAPI, deps)
	registerAuditV1Route(r, deps)
	registerRecoveryAndSSERoutes(r, deps, sseHub)

	// Монтируем Streamable HTTP MCP на /mcp с той же токен-аутентификацией.
	mcpHandler := sddmcp.NewHandlerWithOptions(deps.Repo, deps.OV, deps.Scanner, sddmcp.Options{
		PublicBaseURL: deps.PublicBaseURL,
	})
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
		mCtx = openviking.WithActorIdentity(mCtx, "default", actor.ID, "user")
		mCtx = store.WithProposalExecutor(mCtx, exec.Kind, exec.AgentKind, exec.SessionID)
		mcpHandler.ServeHTTP(w, req.WithContext(mCtx))
	}))

	// Иерархические маршруты SDD-101 регистрируются строго после статических системных префиксов.
	registerUnifiedURLRoutes(r, deps)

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
