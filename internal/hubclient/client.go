package hubclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultTimeout     = 15 * time.Second
	maxAuditRespBytes  = 4 << 20
	headerExecutorKind = "X-Executor-Kind"
	headerAgentKind    = "X-Agent-Kind"
	headerAgentSession = "X-Agent-Session"
)

// HubClient wraps the generated oapi-codegen ClientWithResponses with Bearer
// authentication, URL validation, no-redirect defaults, and raw audit.v1 transport.
type HubClient struct {
	*ClientWithResponses
	baseURL    string
	token      string
	httpClient *http.Client
}

// New constructs a HubClient bound to baseURL and an optional Bearer token.
// If httpClient is nil, a 15s no-redirect client is used.
func New(baseURL, token string, httpClient *http.Client) (*HubClient, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return nil, errors.New("hubclient: empty base URL")
	}
	parsed, err := url.Parse(base)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("hubclient: invalid base URL")
	}
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout: defaultTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	tok := strings.TrimSpace(token)
	opts := []ClientOption{
		WithHTTPClient(httpClient),
	}
	if tok != "" {
		opts = append(opts, WithRequestEditorFn(func(_ context.Context, req *http.Request) error {
			req.Header.Set("Authorization", "Bearer "+tok)
			return nil
		}))
	}
	c, err := NewClientWithResponses(base, opts...)
	if err != nil {
		return nil, fmt.Errorf("hubclient: init client: %w", err)
	}
	return &HubClient{
		ClientWithResponses: c,
		baseURL:             base,
		token:               tok,
		httpClient:          httpClient,
	}, nil
}

// WithAgentHeaders returns a RequestEditorFn that attaches executor and agent
// identity headers for agent lease operations.
func WithAgentHeaders(executorKind, agentKind, sessionID string) RequestEditorFn {
	return func(_ context.Context, req *http.Request) error {
		if v := strings.TrimSpace(executorKind); v != "" {
			req.Header.Set(headerExecutorKind, v)
		}
		if v := strings.TrimSpace(agentKind); v != "" {
			req.Header.Set(headerAgentKind, v)
		}
		if v := strings.TrimSpace(sessionID); v != "" {
			req.Header.Set(headerAgentSession, v)
		}
		return nil
	}
}

// PostAuditV1BatchRaw sends a raw canonical JSON audit.v1 batch to POST /api/v1/audit/batch
// and returns the HTTP status code and raw response body for byte-exact ack validation.
func (c *HubClient) PostAuditV1BatchRaw(ctx context.Context, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/audit/batch", bytes.NewReader(body))
	if err != nil {
		return 0, nil, fmt.Errorf("hubclient: build audit.v1 request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("hubclient: audit.v1 upload failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxAuditRespBytes))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("hubclient: read audit.v1 response: %w", err)
	}
	return resp.StatusCode, respBytes, nil
}

// Ptr returns a pointer to v.
//
//go:fix inline
func Ptr[T any](v T) *T {
	return new(v)
}

// DerefString returns the string value pointed to by p, or "" if p is nil.
func DerefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
