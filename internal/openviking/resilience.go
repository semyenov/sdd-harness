package openviking

import (
	"context"
	"errors"
	"fmt"
	"net"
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
	// ErrCircuitOpen возвращается при отказе запроса из-за разомкнутого circuit breaker OpenViking.
	ErrCircuitOpen = errors.New("openviking circuit open")
)

// ErrorKind задает закрытый набор безопасных категорий ошибок взаимодействия с OpenViking.
type ErrorKind string

const (
	ErrorKindHTTP4xx     ErrorKind = "http_4xx"
	ErrorKindHTTP5xx     ErrorKind = "http_5xx"
	ErrorKindConflict409 ErrorKind = "conflict_409"
	ErrorKindCircuitOpen ErrorKind = "circuit_open"
	ErrorKindTimeout     ErrorKind = "timeout"
	ErrorKindCanceled    ErrorKind = "canceled"
	ErrorKindTransport   ErrorKind = "transport"
)

// RemoteError инкапсулирует структурированную безопасную диагностику ошибки OpenViking
// без сырых тел ответов, заголовков авторизации, учетных данных и PII.
type RemoteError struct {
	Op         string
	URI        string
	Kind       ErrorKind
	StatusCode int
	Code       string
	Sentinel   error
	Cause      error
}

// Error форматирует безопасное диагностическое сообщение без сырых payload и секретов.
func (e *RemoteError) Error() string {
	if e == nil {
		return ""
	}
	prefix := "openviking"
	if e.Op != "" && e.URI != "" {
		prefix = fmt.Sprintf("openviking %s %s", e.Op, e.URI)
	} else if e.Op != "" {
		prefix = "openviking " + e.Op
	}
	switch e.Kind {
	case ErrorKindCircuitOpen:
		return fmt.Sprintf("%s: %s (circuit open)", prefix, ErrUnavailable.Error())
	case ErrorKindTimeout:
		if errors.Is(e.Cause, context.DeadlineExceeded) {
			return fmt.Sprintf("%s: %s: %s", prefix, ErrUnavailable.Error(), context.DeadlineExceeded.Error())
		}
		return fmt.Sprintf("%s: %s (timeout)", prefix, ErrUnavailable.Error())
	case ErrorKindCanceled:
		return fmt.Sprintf("%s: %s", prefix, context.Canceled.Error())
	case ErrorKindTransport:
		return fmt.Sprintf("%s: %s (transport)", prefix, ErrUnavailable.Error())
	default:
		httpPart := ""
		if e.StatusCode > 0 {
			if e.Code != "" {
				httpPart = fmt.Sprintf("HTTP %d %s", e.StatusCode, e.Code)
			} else {
				httpPart = fmt.Sprintf("HTTP %d", e.StatusCode)
			}
		}
		if e.Sentinel != nil && httpPart != "" {
			return fmt.Sprintf("%s: %s (%s)", prefix, e.Sentinel.Error(), httpPart)
		}
		if e.Sentinel != nil {
			return fmt.Sprintf("%s: %s", prefix, e.Sentinel.Error())
		}
		if httpPart != "" {
			return fmt.Sprintf("%s: %s", prefix, httpPart)
		}
		return fmt.Sprintf("%s: %s", prefix, ErrUnavailable.Error())
	}
}

// Unwrap возвращает связанные сентинелы и типовые причины для errors.Is и errors.As.
func (e *RemoteError) Unwrap() []error {
	if e == nil {
		return nil
	}
	var errs []error
	if e.Sentinel != nil {
		errs = append(errs, e.Sentinel)
	}
	if e.Cause != nil {
		errs = append(errs, e.Cause)
	}
	return errs
}

func circuitOpenError(op, uri string) error {
	return &RemoteError{
		Op:       op,
		URI:      uri,
		Kind:     ErrorKindCircuitOpen,
		Sentinel: ErrUnavailable,
		Cause:    ErrCircuitOpen,
	}
}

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
	if existing, ok := errors.AsType[*RemoteError](err); ok {
		cp := *existing
		if cp.Op == "" {
			cp.Op = op
		}
		if cp.URI == "" {
			cp.URI = uri
		}
		cp.Code = sanitizeErrorToken(cp.Code)
		return &cp
	}
	if errors.Is(err, ErrCircuitOpen) {
		return circuitOpenError(op, uri)
	}
	if apiErr, ok := errors.AsType[*ovsdk.Error](err); ok {
		code := sanitizeErrorToken(apiErr.Code)
		switch {
		case isPathBusyErr(err):
			var cause error
			if errors.Is(err, context.DeadlineExceeded) {
				cause = context.DeadlineExceeded
			}
			return &RemoteError{
				Op:         op,
				URI:        uri,
				Kind:       ErrorKindConflict409,
				StatusCode: apiErr.StatusCode,
				Code:       code,
				Sentinel:   ErrPathBusy,
				Cause:      cause,
			}
		case apiErr.StatusCode == http.StatusConflict:
			return &RemoteError{
				Op:         op,
				URI:        uri,
				Kind:       ErrorKindConflict409,
				StatusCode: apiErr.StatusCode,
				Code:       code,
			}
		case apiErr.StatusCode == http.StatusNotFound:
			return &RemoteError{
				Op:         op,
				URI:        uri,
				Kind:       ErrorKindHTTP4xx,
				StatusCode: http.StatusNotFound,
				Code:       code,
				Sentinel:   ErrNotFound,
			}
		case apiErr.StatusCode == http.StatusTooManyRequests:
			return &RemoteError{
				Op:         op,
				URI:        uri,
				Kind:       ErrorKindHTTP4xx,
				StatusCode: http.StatusTooManyRequests,
				Code:       code,
				Sentinel:   ErrUnavailable,
			}
		case apiErr.StatusCode >= 500:
			return &RemoteError{
				Op:         op,
				URI:        uri,
				Kind:       ErrorKindHTTP5xx,
				StatusCode: apiErr.StatusCode,
				Code:       code,
				Sentinel:   ErrUnavailable,
			}
		case apiErr.StatusCode >= 400 && apiErr.StatusCode < 500:
			return &RemoteError{
				Op:         op,
				URI:        uri,
				Kind:       ErrorKindHTTP4xx,
				StatusCode: apiErr.StatusCode,
				Code:       code,
			}
		default:
			return &RemoteError{
				Op:         op,
				URI:        uri,
				Kind:       ErrorKindTransport,
				StatusCode: apiErr.StatusCode,
				Code:       code,
				Sentinel:   ErrUnavailable,
			}
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &RemoteError{
			Op:       op,
			URI:      uri,
			Kind:     ErrorKindTimeout,
			Sentinel: ErrUnavailable,
			Cause:    context.DeadlineExceeded,
		}
	}
	if errors.Is(err, context.Canceled) {
		return &RemoteError{
			Op:    op,
			URI:   uri,
			Kind:  ErrorKindCanceled,
			Cause: context.Canceled,
		}
	}
	if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
		return &RemoteError{
			Op:       op,
			URI:      uri,
			Kind:     ErrorKindTimeout,
			Sentinel: ErrUnavailable,
		}
	}
	return &RemoteError{
		Op:       op,
		URI:      uri,
		Kind:     ErrorKindTransport,
		Sentinel: ErrUnavailable,
	}
}

func sanitizeErrorToken(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || len(trimmed) > 64 {
		return ""
	}
	for i := 0; i < len(trimmed); i++ {
		b := trimmed[i]
		isAlpha := (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
		isDigit := b >= '0' && b <= '9'
		isAllowedPunct := b == '_' || b == '.' || b == '-'
		if !isAlpha && !isDigit && !isAllowedPunct {
			return ""
		}
	}
	return trimmed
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
				if !errors.Is(callErr, context.DeadlineExceeded) {
					lastBusyErr = nil
				}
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
		return zero, circuitOpenError(op, uri)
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
		return zero, circuitOpenError(op, uri)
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
