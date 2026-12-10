package openviking

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/cenkalti/backoff/v5"
	"github.com/sony/gobreaker/v2"
	ovsdk "github.com/volcengine/OpenViking/sdk/go"
)

const (
	resourceURIPrefix          = "viking://resources/"
	defaultPathBusyMaxAttempts = 10
	defaultPathBusyMaxInterval = 2 * time.Second
)

var (
	// ErrInvalidURI возвращается при попытке доступа к URI вне viking://resources/ или с path traversal.
	ErrInvalidURI = errors.New("openviking invalid resource uri")
	// ErrPathBusy возвращается, когда OpenViking исчерпал ретраи 409 path_busy.
	ErrPathBusy = errors.New("openviking path busy")
	// ErrNotFound возвращается при HTTP 404 от OpenViking.
	ErrNotFound = errors.New("openviking not found")
	// ErrUnavailable возвращается при недоступности OpenViking или разомкнутом circuit breaker.
	ErrUnavailable = errors.New("openviking unavailable")
)

type requestIDCtxKey struct{}

// sanitizeRequestID проверяет безопасный ASCII-идентификатор запроса (без CRLF/пробелов, <= 128 байт).
func sanitizeRequestID(raw string) string {
	id := strings.TrimSpace(raw)
	if id == "" || len(id) > 128 {
		return ""
	}
	for i := 0; i < len(id); i++ {
		b := id[i]
		if b <= 0x20 || b >= 0x7f {
			return ""
		}
	}
	return id
}

// WithRequestID прикрепляет валидный корреляционный идентификатор запроса к context.Context.
func WithRequestID(ctx context.Context, requestID string) context.Context {
	id := sanitizeRequestID(requestID)
	if id == "" {
		return ctx
	}
	return context.WithValue(ctx, requestIDCtxKey{}, id)
}

// RequestIDFromContext извлекает корреляционный идентификатор запроса из context.Context.
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(requestIDCtxKey{}).(string); ok {
		return sanitizeRequestID(v)
	}
	return ""
}

// validateResourceURI проверяет, что URI лежит строго под viking://resources/ без path traversal.
// При allowRoot=false дополнительно запрещает корень "viking://resources/".
func validateResourceURI(uri string, allowRoot bool) error {
	if uri == "" || !strings.HasPrefix(uri, resourceURIPrefix) {
		return fmt.Errorf("%w: refusing non-resource URI %q", ErrInvalidURI, uri)
	}
	rest := strings.TrimPrefix(uri, resourceURIPrefix)
	if rest == "" {
		if allowRoot {
			return nil
		}
		return fmt.Errorf("%w: refusing root resource URI %q", ErrInvalidURI, uri)
	}
	if strings.TrimSpace(rest) == "" || strings.HasPrefix(rest, "/") {
		return fmt.Errorf("%w: malformed leading slash or empty resource URI %q", ErrInvalidURI, uri)
	}
	if strings.ContainsAny(rest, "?#\\") {
		return fmt.Errorf("%w: forbidden URI character in %q", ErrInvalidURI, uri)
	}
	for _, r := range rest {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w: control character in URI %q", ErrInvalidURI, uri)
		}
	}
	if strings.Contains(rest, "//") {
		return fmt.Errorf("%w: malformed path segments in URI %q", ErrInvalidURI, uri)
	}
	// Проверяем и исходные, и percent-декодированные сегменты против %2e%2e / %2f / %5c / %00.
	checkPath := func(p string) error {
		if strings.ContainsAny(p, `\?#`) || strings.Contains(p, "//") {
			return fmt.Errorf("%w: path traversal in URI %q", ErrInvalidURI, uri)
		}
		for _, r := range p {
			if r < 0x20 || r == 0x7f {
				return fmt.Errorf("%w: control character in URI %q", ErrInvalidURI, uri)
			}
		}
		for seg := range strings.SplitSeq(strings.TrimSuffix(p, "/"), "/") {
			if seg == "" || seg == ".." || seg == "." {
				return fmt.Errorf("%w: path traversal in URI %q", ErrInvalidURI, uri)
			}
		}
		return nil
	}
	if err := checkPath(rest); err != nil {
		return err
	}
	if strings.Contains(rest, "%") {
		unescaped, err := url.PathUnescape(rest)
		if err != nil {
			return fmt.Errorf("%w: invalid percent-encoding in URI %q", ErrInvalidURI, uri)
		}
		if err := checkPath(unescaped); err != nil {
			return err
		}
	}
	return nil
}

func isPathBusyErr(err error) bool {
	if err == nil {
		return false
	}
	if apiErr, ok := errors.AsType[*ovsdk.Error](err); ok {
		if apiErr.StatusCode == http.StatusConflict {
			if strings.EqualFold(strings.TrimSpace(apiErr.Code), "CONFLICT") {
				return true
			}
			low := strings.ToLower(apiErr.Code + " " + apiErr.Message)
			for _, marker := range []string{"path_busy", "busy", "resourcebusy", "locked"} {
				if strings.Contains(low, marker) {
					return true
				}
			}
		}
	}
	lowErr := strings.ToLower(err.Error())
	return strings.Contains(lowErr, "path_busy") || strings.Contains(lowErr, "resourcebusy")
}

func isNotFoundErr(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *ovsdk.Error
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		return true
	}
	return errors.Is(err, ErrNotFound)
}

// shouldRecordBreakerFailure возвращает true только для сбоев самого OpenViking (5xx, 429, timeout, сеть),
// исключая клиентскую отмену context.Canceled и 4xx ошибки запроса.
func shouldRecordBreakerFailure(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	if apiErr, ok := errors.AsType[*ovsdk.Error](err); ok {
		return apiErr.StatusCode >= 500 || apiErr.StatusCode == http.StatusTooManyRequests
	}
	return true
}

func wrapSanitizedError(op, uri string, err error) error {
	if err == nil {
		return nil
	}
	if apiErr, ok := errors.AsType[*ovsdk.Error](err); ok {
		code := sanitizeErrorToken(apiErr.Code)
		switch {
		case isPathBusyErr(err):
			return fmt.Errorf("openviking %s %s: %w (HTTP %d %s)", op, uri, ErrPathBusy, apiErr.StatusCode, code)
		case apiErr.StatusCode == http.StatusNotFound:
			return fmt.Errorf("openviking %s %s: %w (HTTP 404 %s)", op, uri, ErrNotFound, code)
		case apiErr.StatusCode >= 500 || apiErr.StatusCode == http.StatusTooManyRequests:
			return fmt.Errorf("openviking %s %s: %w (HTTP %d %s)", op, uri, ErrUnavailable, apiErr.StatusCode, code)
		default:
			return fmt.Errorf("openviking %s %s: HTTP %d %s", op, uri, apiErr.StatusCode, code)
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("openviking %s %s: %w: %w", op, uri, ErrUnavailable, context.DeadlineExceeded)
	}
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("openviking %s %s: %w", op, uri, context.Canceled)
	}
	return fmt.Errorf("openviking %s %s: %w", op, uri, ErrUnavailable)
}

func sanitizeErrorToken(s string) string {
	var b strings.Builder
	count := 0
	for _, r := range strings.TrimSpace(s) {
		if r < 0x20 || r == 0x7f {
			continue
		}
		if count >= 64 {
			break
		}
		b.WriteRune(r)
		count++
	}
	return b.String()
}

func doWithPathBusyRetry(ctx context.Context, baseDelay time.Duration, maxAttempts int, fn func() error) error {
	if maxAttempts <= 0 {
		maxAttempts = defaultPathBusyMaxAttempts
	}
	if baseDelay <= 0 {
		baseDelay = 150 * time.Millisecond
	}
	baseDelay = min(baseDelay, defaultPathBusyMaxInterval)
	eb := backoff.NewExponentialBackOff()
	eb.InitialInterval = baseDelay
	eb.MaxInterval = defaultPathBusyMaxInterval
	eb.RandomizationFactor = 0.25
	eb.Multiplier = 2
	eb.Reset()

	var lastBusyErr error
	_, err := backoff.Retry(ctx, func() (struct{}, error) {
		if callErr := fn(); callErr != nil {
			if !isPathBusyErr(callErr) {
				lastBusyErr = nil
				return struct{}{}, backoff.Permanent(callErr)
			}
			lastBusyErr = callErr
			return struct{}{}, callErr
		}
		lastBusyErr = nil
		return struct{}{}, nil
	}, backoff.WithBackOff(eb), backoff.WithMaxTries(uint(maxAttempts)))
	if errors.Is(err, context.DeadlineExceeded) && lastBusyErr != nil {
		return fmt.Errorf("%w: %w", lastBusyErr, err)
	}
	return err
}

// circuitBreaker оборачивает gobreaker.TwoStepCircuitBreaker с single-probe half-open состоянием.
type circuitBreaker struct {
	cb *gobreaker.TwoStepCircuitBreaker[struct{}]
}

func newCircuitBreaker(threshold int, cooldown time.Duration) *circuitBreaker {
	if threshold <= 0 {
		threshold = 3
	}
	if cooldown <= 0 {
		cooldown = 15 * time.Second
	}
	return &circuitBreaker{
		cb: gobreaker.NewTwoStepCircuitBreaker[struct{}](gobreaker.Settings{
			Name:        "openviking",
			MaxRequests: 1,
			Timeout:     cooldown,
			ReadyToTrip: func(counts gobreaker.Counts) bool {
				return int(counts.ConsecutiveFailures) >= threshold
			},
		}),
	}
}

func (b *circuitBreaker) allow() (func(bool), bool) {
	if b == nil || b.cb == nil {
		return func(bool) {}, true
	}
	done, err := b.cb.Allow()
	if err != nil {
		return nil, false
	}
	return func(success bool) {
		if success {
			done(nil)
		} else {
			done(ErrUnavailable)
		}
	}, true
}

func (b *circuitBreaker) recordHealth(ok bool) {
	if done, allowed := b.allow(); allowed {
		done(ok)
	}
}

func (c *Client) sdkUnavailableErr(op, uri string) error {
	if c.initErr != nil {
		return wrapSanitizedError(op, uri, c.initErr)
	}
	return fmt.Errorf("openviking %s %s: %w", op, uri, ErrUnavailable)
}

// doSDKCall выполняет read/single-shot запрос к официальному OpenViking Go SDK
// с единой защитой circuit breaker, таймаутом, X-Request-ID и санитизацией ошибок.
func doSDKCall[T any](
	c *Client,
	ctx context.Context,
	op, uri string,
	timeout time.Duration,
	fn func(context.Context, *ovsdk.Client) (T, error),
) (T, error) {
	var zero T
	if c.initErr != nil || c.sdk == nil {
		return zero, c.sdkUnavailableErr(op, uri)
	}
	done, ok := c.breaker.allow()
	if !ok {
		return zero, fmt.Errorf("openviking %s %s: %w (circuit open)", op, uri, ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, timeout)
	defer cancel()

	res, err := fn(opCtx, c.sdkFor(opCtx))
	if err != nil {
		done(!shouldRecordBreakerFailure(err))
		return zero, wrapSanitizedError(op, uri, err)
	}
	done(true)
	return res, nil
}

// doSDKWriteRetry выполняет мутирующий запрос к официальному OpenViking Go SDK
// с защитой circuit breaker, retry на 409 path_busy, таймаутом и санитизацией ошибок.
func doSDKWriteRetry[T any](
	c *Client,
	ctx context.Context,
	op, uri string,
	timeout time.Duration,
	fn func(context.Context, *ovsdk.Client) (T, error),
) (T, error) {
	var zero T
	if c.initErr != nil || c.sdk == nil {
		return zero, c.sdkUnavailableErr(op, uri)
	}
	done, ok := c.breaker.allow()
	if !ok {
		return zero, fmt.Errorf("openviking %s %s: %w (circuit open)", op, uri, ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, timeout)
	defer cancel()

	sdk := c.sdkFor(opCtx)
	var out T
	err := doWithPathBusyRetry(opCtx, c.retryBaseDelay, defaultPathBusyMaxAttempts, func() error {
		var callErr error
		out, callErr = fn(opCtx, sdk)
		return callErr
	})
	if err != nil {
		done(!shouldRecordBreakerFailure(err))
		return zero, wrapSanitizedError(op, uri, err)
	}
	done(true)
	return out, nil
}
