package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	SessionCookieName    = "sdd_session"
	defaultWebSessionTTL = 12 * time.Hour
)

type sessionCtxKey struct{}
type authModeCtxKey struct{}

type authResult struct {
	Actor    *store.Actor
	Session  *contracts.WebSession
	AuthMode string // "token" | "cookie"
}

func sessionFromCtx(ctx context.Context) *contracts.WebSession {
	s, _ := ctx.Value(sessionCtxKey{}).(*contracts.WebSession)
	return s
}

func authModeFromCtx(ctx context.Context) string {
	m, _ := ctx.Value(authModeCtxKey{}).(string)
	if m == "" {
		return "token"
	}
	return m
}

func authenticateWithHeaders(ctx context.Context, repo store.Repository, authHeader, wsToken, cookieHeader string) (*authResult, error) {
	token := strings.TrimSpace(wsToken)
	if token == "" && strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
		token = strings.TrimSpace(authHeader[7:])
	}
	if token != "" {
		actor, err := repo.GetActorByTokenHash(ctx, store.HashToken(token))
		if err != nil {
			return nil, err
		}
		return &authResult{Actor: actor, AuthMode: "token"}, nil
	}

	rawCookie := extractCookieValue(cookieHeader, SessionCookieName)
	if rawCookie == "" {
		return nil, errors.New("missing credentials")
	}
	sess, actor, err := repo.GetWebSessionByTokenHash(ctx, store.HashToken(rawCookie))
	if err != nil {
		return nil, err
	}
	_ = repo.TouchWebSession(ctx, sess.ID, time.Now().UTC())
	return &authResult{Actor: actor, Session: sess, AuthMode: "cookie"}, nil
}

func authenticateHTTPRequest(ctx context.Context, repo store.Repository, req *http.Request) (*authResult, error) {
	return authenticateWithHeaders(
		ctx,
		repo,
		req.Header.Get("Authorization"),
		req.Header.Get("X-Workspace-Token"),
		req.Header.Get("Cookie"),
	)
}

func extractCookieValue(cookieHeader, name string) string {
	if strings.TrimSpace(cookieHeader) == "" {
		return ""
	}
	h := http.Header{"Cookie": []string{cookieHeader}}
	r := &http.Request{Header: h}
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(c.Value)
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func constantTimeEqual(a, b string) bool {
	if a == "" || b == "" || len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func randomHexToken(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

type CreateWebSessionInput struct {
	ForwardedProto string `header:"X-Forwarded-Proto"`
	Body           struct {
		Token string `json:"token" minLength:"1"`
	}
}

type CreateWebSessionOutput struct {
	SetCookie string `header:"Set-Cookie"`
	Body      struct {
		Actor     contracts.PublicActor `json:"actor"`
		CSRFToken string                `json:"csrf_token"`
		ExpiresAt time.Time             `json:"expires_at"`
	}
}

type DeleteWebSessionInput struct {
	ForwardedProto string `header:"X-Forwarded-Proto"`
}

type DeleteWebSessionOutput struct {
	SetCookie string `header:"Set-Cookie"`
	Body      struct {
		Status string `json:"status"`
	}
}

type ListActorsOutput struct {
	Body struct {
		Actors []contracts.PublicActor `json:"actors"`
	}
}

func registerWebAuthAndActorsRoutes(api huma.API, deps Dependencies) {
	ttl := deps.WebSessionTTL
	if ttl <= 0 {
		ttl = defaultWebSessionTTL
	}

	huma.Register(api, huma.Operation{
		OperationID: "create-web-session",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/session",
		Summary:     "Exchange an actor token for an HttpOnly browser session cookie and CSRF token",
	}, func(ctx context.Context, in *CreateWebSessionInput) (*CreateWebSessionOutput, error) {
		rawToken := strings.TrimSpace(in.Body.Token)
		if rawToken == "" {
			return nil, huma.Error401Unauthorized("invalid token")
		}
		actor, err := deps.Repo.GetActorByTokenHash(ctx, store.HashToken(rawToken))
		if err != nil || actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("invalid token")
		}

		rawSession, err := randomHexToken(32)
		if err != nil {
			return nil, huma.Error500InternalServerError("generate session token failed", err)
		}
		csrfToken, err := randomHexToken(32)
		if err != nil {
			return nil, huma.Error500InternalServerError("generate csrf token failed", err)
		}

		now := time.Now().UTC()
		sess := contracts.WebSession{
			ID:         uuid.NewString(),
			ActorID:    actor.ID,
			CSRFToken:  csrfToken,
			ExpiresAt:  now.Add(ttl),
			CreatedAt:  now,
			LastSeenAt: now,
		}
		if err := deps.Repo.CreateWebSession(ctx, sess, store.HashToken(rawSession)); err != nil {
			return nil, huma.Error500InternalServerError("create web session failed", err)
		}
		_ = deps.Repo.DeleteExpiredWebSessions(ctx, now)

		secure := deps.SecureCookies || strings.EqualFold(strings.TrimSpace(in.ForwardedProto), "https")
		cookie := &http.Cookie{
			Name:     SessionCookieName,
			Value:    rawSession,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   secure,
			MaxAge:   int(ttl.Seconds()),
			Expires:  sess.ExpiresAt,
		}

		out := &CreateWebSessionOutput{SetCookie: cookie.String()}
		out.Body.Actor = contracts.PublicActor{
			ID:     actor.ID,
			Name:   actor.Name,
			Role:   actor.Role,
			Active: actor.Active,
		}
		out.Body.CSRFToken = csrfToken
		out.Body.ExpiresAt = sess.ExpiresAt
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-web-session",
		Method:      http.MethodDelete,
		Path:        "/api/v1/auth/session",
		Summary:     "Revoke the current browser session and clear the HttpOnly cookie",
	}, func(ctx context.Context, in *DeleteWebSessionInput) (*DeleteWebSessionOutput, error) {
		if sess := sessionFromCtx(ctx); sess != nil {
			if err := deps.Repo.DeleteWebSession(ctx, sess.ID); err != nil {
				return nil, huma.Error500InternalServerError("delete web session failed", err)
			}
		}
		secure := deps.SecureCookies || strings.EqualFold(strings.TrimSpace(in.ForwardedProto), "https")
		cookie := &http.Cookie{
			Name:     SessionCookieName,
			Value:    "",
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   secure,
			MaxAge:   -1,
			Expires:  time.Unix(0, 0).UTC(),
		}
		out := &DeleteWebSessionOutput{SetCookie: cookie.String()}
		out.Body.Status = "logged_out"
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-actors",
		Method:      http.MethodGet,
		Path:        "/api/v1/actors",
		Summary:     "List active team actors (public profile without token hashes)",
	}, func(ctx context.Context, _ *struct{}) (*ListActorsOutput, error) {
		actors, err := deps.Repo.ListActors(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("list actors failed", err)
		}
		pub := make([]contracts.PublicActor, 0, len(actors))
		for _, a := range actors {
			pub = append(pub, contracts.PublicActor{
				ID:     a.ID,
				Name:   a.Name,
				Role:   a.Role,
				Active: a.Active,
			})
		}
		out := &ListActorsOutput{}
		out.Body.Actors = pub
		return out, nil
	})
}
