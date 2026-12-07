package openviking

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

// ErrIdentityForbidden возвращается при попытке выполнить операцию OpenViking с недопустимой или
// неавторизованной идентичностью актора.
var ErrIdentityForbidden = errors.New("openviking actor identity forbidden")

// ActorIdentity задает серверную идентичность для заголовков X-OpenViking-*.
type ActorIdentity struct {
	Account         string
	User            string
	Role            string
	SystemPublisher bool
}

type actorIdentityCtxKey struct{}

// WithActorIdentity прикрепляет верифицированную пользовательскую идентичность к контексту.
// Для пользовательских запросов роль принудительно понижается до "user" (никогда "admin").
func WithActorIdentity(ctx context.Context, account, user, _ string) context.Context {
	cleanUser := sanitizeHeaderToken(user)
	if cleanUser == "" {
		return ctx
	}
	cleanAccount := sanitizeHeaderToken(account)
	if cleanAccount == "" {
		cleanAccount = "default"
	}
	return context.WithValue(ctx, actorIdentityCtxKey{}, ActorIdentity{
		Account:         cleanAccount,
		User:            cleanUser,
		Role:            "user",
		SystemPublisher: false,
	})
}

// WithSystemPublisher помечает контекст как системного публикатора control-plane (роль admin).
func WithSystemPublisher(ctx context.Context) context.Context {
	return context.WithValue(ctx, actorIdentityCtxKey{}, ActorIdentity{
		Account:         "default",
		User:            "control-plane",
		Role:            "admin",
		SystemPublisher: true,
	})
}

// ActorIdentityFromContext извлекает серверную идентичность актора из контекста.
func ActorIdentityFromContext(ctx context.Context) (ActorIdentity, bool) {
	if ctx == nil {
		return ActorIdentity{}, false
	}
	id, ok := ctx.Value(actorIdentityCtxKey{}).(ActorIdentity)
	if !ok || strings.TrimSpace(id.User) == "" {
		return ActorIdentity{}, false
	}
	return id, true
}

// ValidateActorForRead проверяет fail-closed, что пользовательская идентичность активна.
func ValidateActorForRead(active bool, actorID string) error {
	if !active || sanitizeHeaderToken(actorID) == "" {
		return ErrIdentityForbidden
	}
	return nil
}

func sanitizeHeaderToken(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 128 {
		return ""
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b <= 0x20 || b >= 0x7f {
			return ""
		}
	}
	return s
}

// identityRoundTripper подставляет X-OpenViking-* заголовки из контекста запроса поверх базового транспорта SDK.
type identityRoundTripper struct {
	base http.RoundTripper
}

func (rt *identityRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	base := rt.base
	if base == nil {
		base = http.DefaultTransport
	}
	if id, ok := ActorIdentityFromContext(req.Context()); ok {
		cloned := req.Clone(req.Context())
		if id.Account != "" {
			cloned.Header.Set("X-OpenViking-Account", id.Account)
		}
		cloned.Header.Set("X-OpenViking-User", id.User)
		if id.SystemPublisher {
			cloned.Header.Set("X-OpenViking-Role", "admin")
		} else {
			cloned.Header.Set("X-OpenViking-Role", "user")
		}
		return base.RoundTrip(cloned)
	}
	return base.RoundTrip(req)
}
