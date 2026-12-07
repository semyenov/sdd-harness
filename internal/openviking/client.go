// Package openviking предоставляет типизированный адаптер поверх официального Go SDK
// github.com/volcengine/OpenViking/sdk/go для публикации viking://resources/ и выборки L0/L1/L2.
package openviking

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	ovsdk "github.com/volcengine/OpenViking/sdk/go"
)

const (
	defaultHealthTimeout = 1 * time.Second
	defaultReadTimeout   = 2 * time.Second
	defaultWriteTimeout  = 15 * time.Second
	defaultWaitTimeout   = 30 * time.Second
)

// ClientConfig задает параметры подключения и устойчивости адаптера OpenViking.
type ClientConfig struct {
	BaseURL          string
	APIKey           string
	Account          string
	User             string
	ActorPeerID      string
	HealthTimeout    time.Duration
	ReadTimeout      time.Duration
	WriteTimeout     time.Duration
	WaitTimeout      time.Duration
	RetryBaseDelay   time.Duration
	BreakerThreshold int
	BreakerCooldown  time.Duration
}

// Client взаимодействует с сервером OpenViking через официальный Go SDK.
type Client struct {
	baseURL        string
	apiKey         string
	account        string
	user           string
	actorPeerID    string
	sdk            *ovsdk.Client
	initErr        error
	http           *http.Client
	healthTimeout  time.Duration
	readTimeout    time.Duration
	writeTimeout   time.Duration
	waitTimeout    time.Duration
	retryBaseDelay time.Duration
	breaker        *circuitBreaker
}

// NewClient создает адаптер OpenViking с настройками по умолчанию.
func NewClient(baseURL, apiKey string) *Client {
	return NewClientWithConfig(ClientConfig{
		BaseURL: baseURL,
		APIKey:  apiKey,
	})
}

// NewClientWithConfig создает адаптер OpenViking с явной конфигурацией идентичности и таймаутов.
func NewClientWithConfig(cfg ClientConfig) *Client {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	apiKey := strings.TrimSpace(cfg.APIKey)
	account := strings.TrimSpace(cfg.Account)
	if account == "" {
		account = "default"
	}
	user := strings.TrimSpace(cfg.User)
	if user == "" {
		user = "control-plane"
	}
	actorPeerID := strings.TrimSpace(cfg.ActorPeerID)

	healthTimeout := cfg.HealthTimeout
	if healthTimeout <= 0 {
		healthTimeout = defaultHealthTimeout
	}
	readTimeout := cfg.ReadTimeout
	if readTimeout <= 0 {
		readTimeout = defaultReadTimeout
	}
	writeTimeout := cfg.WriteTimeout
	if writeTimeout <= 0 {
		writeTimeout = defaultWriteTimeout
	}
	waitTimeout := cfg.WaitTimeout
	if waitTimeout <= 0 {
		waitTimeout = defaultWaitTimeout
	}
	retryBase := cfg.RetryBaseDelay
	if retryBase <= 0 {
		retryBase = 150 * time.Millisecond
	}

	c := &Client{
		baseURL:        baseURL,
		apiKey:         apiKey,
		account:        account,
		user:           user,
		actorPeerID:    actorPeerID,
		http:           &http.Client{Timeout: writeTimeout},
		healthTimeout:  healthTimeout,
		readTimeout:    readTimeout,
		writeTimeout:   writeTimeout,
		waitTimeout:    waitTimeout,
		retryBaseDelay: retryBase,
		breaker:        newCircuitBreaker(cfg.BreakerThreshold, cfg.BreakerCooldown),
	}
	if baseURL != "" {
		extraHeaders := map[string]string{
			"X-OpenViking-Role": "admin",
		}
		if apiKey != "" {
			extraHeaders["Authorization"] = "Bearer " + apiKey
		}
		sdkClient, err := ovsdk.NewClient(ovsdk.Config{
			BaseURL:      baseURL,
			APIKey:       apiKey,
			Account:      account,
			User:         user,
			ActorPeerID:  actorPeerID,
			Timeout:      max(waitTimeout, writeTimeout, readTimeout),
			ExtraHeaders: extraHeaders,
			HTTPClient: &http.Client{
				Timeout:   max(waitTimeout, writeTimeout, readTimeout),
				Transport: &identityRoundTripper{base: http.DefaultTransport},
			},
		})
		if err != nil {
			c.initErr = err
		} else {
			c.sdk = sdkClient
		}
	}
	return c
}

// CloseIdleConnections освобождает простаивающие HTTP-соединения базового SDK-клиента.
func (c *Client) CloseIdleConnections() {
	if c == nil {
		return
	}
	if c.sdk != nil {
		c.sdk.CloseIdleConnections()
	}
	if c.http != nil {
		c.http.CloseIdleConnections()
	}
}

func (c *Client) sdkFor(ctx context.Context) *ovsdk.Client {
	if c == nil || c.sdk == nil {
		return nil
	}
	if reqID := RequestIDFromContext(ctx); reqID != "" {
		return c.sdk.WithOptions(ovsdk.ClientOptions{RequestID: reqID})
	}
	return c.sdk
}

func withOpTimeout(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		return ctx, func() {}
	}
	if dl, ok := ctx.Deadline(); ok && time.Until(dl) <= timeout {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, timeout)
}

// Health проверяет доступность OpenViking по HTTP.
func (c *Client) Health(ctx context.Context) error {
	if c.baseURL == "" {
		return nil
	}
	if c.initErr != nil || c.sdk == nil {
		return wrapSanitizedError("health", c.baseURL, c.initErr)
	}
	opCtx, cancel := withOpTimeout(ctx, c.healthTimeout)
	defer cancel()

	ok, err := c.sdkFor(opCtx).Health(opCtx)
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		}
		return wrapSanitizedError("health", c.baseURL, err)
	}
	if !ok {
		c.breaker.recordFailure()
		return fmt.Errorf("openviking health: %w", ErrUnavailable)
	}
	c.breaker.recordSuccess()
	return nil
}

// PutResource публикует очищенный Markdown-ресурс по URI viking://resources/...
// через официальный SDK Write (POST /api/v1/content/write) с retry на 409 path_busy.
func (c *Client) PutResource(ctx context.Context, vikingURI, title, markdown string, meta map[string]any) error {
	if err := validateResourceURI(vikingURI, false); err != nil {
		return err
	}
	if c.baseURL == "" {
		return nil
	}
	if c.initErr != nil || c.sdk == nil {
		return wrapSanitizedError("put", vikingURI, c.initErr)
	}
	content := markdown
	if title != "" && !strings.HasPrefix(strings.TrimSpace(markdown), "#") {
		content = "# " + title + "\n\n" + markdown
	}
	var tags []string
	for k, v := range meta {
		if s, ok := v.(string); ok && isSafeTagToken(k) && isSafeTagToken(s) {
			tags = append(tags, k+"="+s)
		}
	}
	sort.Strings(tags)

	opCtx, cancel := withOpTimeout(ctx, c.writeTimeout)
	defer cancel()

	sdk := c.sdkFor(opCtx)
	err := doWithPathBusyRetry(opCtx, c.retryBaseDelay, 4, func() error {
		_, err := sdk.Write(opCtx, vikingURI, content, &ovsdk.WriteOptions{
			Mode: "replace",
			Wait: false,
			Tags: tags,
		})
		return err
	})
	if err != nil {
		return wrapSanitizedError("put", vikingURI, err)
	}
	return nil
}

// PutSkill устанавливает встроенный документ SKILL.md в viking://agent/skills.
func (c *Client) PutSkill(ctx context.Context, skillMarkdown string) error {
	if c.baseURL == "" || c.sdk == nil {
		return nil
	}
	opCtx, cancel := withOpTimeout(ctx, c.writeTimeout)
	defer cancel()

	sdk := c.sdkFor(opCtx)
	err := doWithPathBusyRetry(opCtx, c.retryBaseDelay, 4, func() error {
		_, err := sdk.AddSkill(opCtx, skillMarkdown, &ovsdk.AddSkillOptions{
			TargetURI: "viking://agent/skills",
			Wait:      false,
		})
		return err
	})
	if err != nil {
		return wrapSanitizedError("put_skill", "viking://agent/skills", err)
	}
	return nil
}

// Rm удаляет ресурс из viking://resources/ (404 Not Found трактуется идемпотентно как nil).
func (c *Client) Rm(ctx context.Context, vikingURI string, recursive bool) error {
	if err := validateResourceURI(vikingURI, false); err != nil {
		return err
	}
	if c.baseURL == "" {
		return nil
	}
	if c.initErr != nil || c.sdk == nil {
		return wrapSanitizedError("rm", vikingURI, c.initErr)
	}
	opCtx, cancel := withOpTimeout(ctx, c.writeTimeout)
	defer cancel()

	sdk := c.sdkFor(opCtx)
	err := doWithPathBusyRetry(opCtx, c.retryBaseDelay, 4, func() error {
		err := sdk.Remove(opCtx, vikingURI, &ovsdk.RemoveOptions{
			Recursive: recursive,
			Wait:      false,
		})
		if isNotFoundErr(err) {
			return nil
		}
		return err
	})
	if err != nil {
		return wrapSanitizedError("rm", vikingURI, err)
	}
	return nil
}

// Find выполняет семантический векторный поиск под viking://resources/ с защитой circuit breaker.
func (c *Client) Find(ctx context.Context, query string, limit int) ([]SemanticHit, error) {
	if c.baseURL == "" || c.sdk == nil || strings.TrimSpace(query) == "" {
		return nil, nil
	}
	if !c.breaker.allow() {
		return nil, fmt.Errorf("openviking find: %w (circuit open)", ErrUnavailable)
	}
	if limit <= 0 || limit > 25 {
		limit = 10
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	includeProvenance := false
	readContent := false
	res, err := c.sdkFor(opCtx).Find(opCtx, strings.TrimSpace(query), &ovsdk.FindOptions{
		Limit:             limit,
		TargetURI:         "viking://resources",
		IncludeProvenance: &includeProvenance,
		ReadContent:       &readContent,
	})
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return nil, wrapSanitizedError("find", resourceURIPrefix, err)
	}
	c.breaker.recordSuccess()
	if res == nil {
		return nil, nil
	}
	hits := make([]SemanticHit, 0, len(res.Resources))
	for _, r := range res.Resources {
		hits = append(hits, SemanticHit{
			URI:      r.URI,
			Score:    r.Score,
			Abstract: r.Abstract,
			Overview: r.Overview,
			Level:    r.Level,
		})
	}
	return hits, nil
}

// Abstract возвращает уровень L0 для ресурса под viking://resources/.
func (c *Client) Abstract(ctx context.Context, vikingURI string) (string, error) {
	if err := validateResourceURI(vikingURI, true); err != nil {
		return "", err
	}
	if c.baseURL == "" {
		return "", nil
	}
	if c.initErr != nil || c.sdk == nil {
		return "", wrapSanitizedError("abstract", vikingURI, c.initErr)
	}
	if !c.breaker.allow() {
		return "", fmt.Errorf("openviking abstract %s: %w (circuit open)", vikingURI, ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	text, err := c.sdkFor(opCtx).Abstract(opCtx, vikingURI)
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return "", wrapSanitizedError("abstract", vikingURI, err)
	}
	c.breaker.recordSuccess()
	return text, nil
}

// Overview возвращает уровень L1 для ресурса под viking://resources/.
func (c *Client) Overview(ctx context.Context, vikingURI string) (string, error) {
	if err := validateResourceURI(vikingURI, true); err != nil {
		return "", err
	}
	if c.baseURL == "" {
		return "", nil
	}
	if c.initErr != nil || c.sdk == nil {
		return "", wrapSanitizedError("overview", vikingURI, c.initErr)
	}
	if !c.breaker.allow() {
		return "", fmt.Errorf("openviking overview %s: %w (circuit open)", vikingURI, ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	text, err := c.sdkFor(opCtx).Overview(opCtx, vikingURI)
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return "", wrapSanitizedError("overview", vikingURI, err)
	}
	c.breaker.recordSuccess()
	return text, nil
}

// Read возвращает полный контент уровня L2 для ресурса под viking://resources/.
func (c *Client) Read(ctx context.Context, vikingURI string) (string, error) {
	if err := validateResourceURI(vikingURI, false); err != nil {
		return "", err
	}
	if c.baseURL == "" {
		return "", nil
	}
	if c.initErr != nil || c.sdk == nil {
		return "", wrapSanitizedError("read", vikingURI, c.initErr)
	}
	if !c.breaker.allow() {
		return "", fmt.Errorf("openviking read %s: %w (circuit open)", vikingURI, ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	text, err := c.sdkFor(opCtx).Read(opCtx, vikingURI, 0, -1)
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return "", wrapSanitizedError("read", vikingURI, err)
	}
	c.breaker.recordSuccess()
	return text, nil
}

// Stat возвращает метаданные ресурса под viking://resources/.
func (c *Client) Stat(ctx context.Context, vikingURI string) (*ResourceStat, error) {
	if c.baseURL == "" || c.sdk == nil {
		return nil, nil
	}
	if err := validateResourceURI(vikingURI, true); err != nil {
		return nil, err
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	raw, err := c.sdkFor(opCtx).Stat(opCtx, vikingURI)
	if err != nil {
		return nil, wrapSanitizedError("stat", vikingURI, err)
	}
	st := &ResourceStat{URI: vikingURI, Raw: raw}
	if isDir, ok := raw["isDir"].(bool); ok {
		st.IsDir = isDir
	} else if isDir, ok := raw["is_dir"].(bool); ok {
		st.IsDir = isDir
	}
	if sz, ok := raw["size"].(float64); ok {
		st.Size = int64(sz)
	}
	return st, nil
}

// Ls возвращает список записей в каталоге viking://resources/...
func (c *Client) Ls(ctx context.Context, vikingURI string) ([]TreeEntry, error) {
	if c.baseURL == "" || c.sdk == nil {
		return nil, nil
	}
	if err := validateResourceURI(vikingURI, true); err != nil {
		return nil, err
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	items, err := c.sdkFor(opCtx).List(opCtx, vikingURI, nil)
	if err != nil {
		return nil, wrapSanitizedError("ls", vikingURI, err)
	}
	return decodeTreeEntries(items), nil
}

// Tree возвращает дерево записей под viking://resources/...
func (c *Client) Tree(ctx context.Context, vikingURI string) ([]TreeEntry, error) {
	if c.baseURL == "" || c.sdk == nil {
		return nil, nil
	}
	if err := validateResourceURI(vikingURI, true); err != nil {
		return nil, err
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	items, err := c.sdkFor(opCtx).Tree(opCtx, vikingURI, nil)
	if err != nil {
		return nil, wrapSanitizedError("tree", vikingURI, err)
	}
	out := make([]TreeEntry, 0, len(items))
	for _, m := range items {
		out = append(out, mapToTreeEntry(m))
	}
	return out, nil
}

// Grep выполняет поиск по шаблону под viking://resources/...
func (c *Client) Grep(ctx context.Context, vikingURI, pattern string) ([]GrepMatch, error) {
	if c.baseURL == "" || c.sdk == nil {
		return nil, nil
	}
	if err := validateResourceURI(vikingURI, true); err != nil {
		return nil, err
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	raw, err := c.sdkFor(opCtx).Grep(opCtx, vikingURI, pattern, nil)
	if err != nil {
		return nil, wrapSanitizedError("grep", vikingURI, err)
	}
	var out []GrepMatch
	if matches, ok := raw["matches"].([]any); ok {
		for _, item := range matches {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			gm := GrepMatch{
				URI:     stringField(m, "uri"),
				Content: stringField(m, "content"),
			}
			if ln, ok := m["line"].(float64); ok {
				gm.Line = int(ln)
			}
			out = append(out, gm)
		}
	}
	return out, nil
}

// Glob ищет пути по маске под viking://resources/...
func (c *Client) Glob(ctx context.Context, vikingURI, pattern string) ([]string, error) {
	if c.baseURL == "" || c.sdk == nil {
		return nil, nil
	}
	if err := validateResourceURI(vikingURI, true); err != nil {
		return nil, err
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	raw, err := c.sdkFor(opCtx).Glob(opCtx, pattern, vikingURI, nil)
	if err != nil {
		return nil, wrapSanitizedError("glob", vikingURI, err)
	}
	var out []string
	if matches, ok := raw["matches"].([]any); ok {
		for _, item := range matches {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out, nil
}

// WaitProcessed дожидается завершения фоновых очередей индексации OpenViking.
func (c *Client) WaitProcessed(ctx context.Context) (*WaitResult, error) {
	if c.baseURL == "" || c.sdk == nil {
		return &WaitResult{}, nil
	}
	opCtx, cancel := withOpTimeout(ctx, c.waitTimeout)
	defer cancel()

	sec := c.waitTimeout.Seconds()
	raw, err := c.sdkFor(opCtx).WaitProcessed(opCtx, &ovsdk.WaitProcessedOptions{
		Timeout: &sec,
	})
	if err != nil {
		return nil, wrapSanitizedError("wait_processed", c.baseURL, err)
	}
	res := &WaitResult{Raw: raw}
	if n, ok := raw["error_count"].(float64); ok {
		res.ErrorCount = int(n)
	}
	if errs, ok := raw["errors"].([]any); ok {
		for _, item := range errs {
			if s, ok := item.(string); ok {
				res.Errors = append(res.Errors, sanitizeErrorToken(s))
			}
		}
	}
	if res.ErrorCount == 0 && len(res.Errors) > 0 {
		res.ErrorCount = len(res.Errors)
	}
	return res, nil
}

// Relations возвращает список связей ресурса под viking://resources/.
func (c *Client) Relations(ctx context.Context, vikingURI string) ([]Relation, error) {
	if err := validateResourceURI(vikingURI, false); err != nil {
		return nil, err
	}
	if c.baseURL == "" {
		return nil, nil
	}
	if !c.breaker.allow() {
		return nil, fmt.Errorf("openviking relations %s: %w (circuit open)", vikingURI, ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	endpoint := c.baseURL + "/api/v1/relations?uri=" + url.QueryEscape(vikingURI)
	req, err := http.NewRequestWithContext(opCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		c.breaker.releaseProbe()
		return nil, wrapSanitizedError("relations", vikingURI, err)
	}
	c.applyRawHeaders(opCtx, req)
	resp, err := c.http.Do(req)
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return nil, wrapSanitizedError("relations", vikingURI, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		apiErr := decodeRawAPIError(resp)
		if shouldRecordBreakerFailure(apiErr) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return nil, wrapSanitizedError("relations", vikingURI, apiErr)
	}
	var decoded struct {
		Result []Relation `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&decoded); err != nil {
		c.breaker.releaseProbe()
		return nil, fmt.Errorf("openviking relations %s: decode: %w", vikingURI, err)
	}
	c.breaker.recordSuccess()
	return decoded.Result, nil
}

// Link создает связь между двумя ресурсами строго внутри viking://resources/.
func (c *Client) Link(ctx context.Context, fromURI, toURI, reason string) error {
	if err := validateResourceURI(fromURI, false); err != nil {
		return err
	}
	if err := validateResourceURI(toURI, false); err != nil {
		return err
	}
	if c.baseURL == "" {
		return nil
	}
	opCtx, cancel := withOpTimeout(ctx, c.writeTimeout)
	defer cancel()

	payload, err := json.Marshal(map[string]any{
		"from_uri": fromURI,
		"to_uris":  []string{toURI},
		"reason":   strings.TrimSpace(reason),
	})
	if err != nil {
		return wrapSanitizedError("link", fromURI, err)
	}
	err = doWithPathBusyRetry(opCtx, c.retryBaseDelay, 4, func() error {
		req, err := http.NewRequestWithContext(opCtx, http.MethodPost, c.baseURL+"/api/v1/relations/link", bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		c.applyRawHeaders(opCtx, req)
		resp, err := c.http.Do(req)
		if err != nil {
			return err
		}
		defer func() {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
		}()
		if resp.StatusCode >= 400 {
			return decodeRawAPIError(resp)
		}
		return nil
	})
	if err != nil {
		return wrapSanitizedError("link", fromURI, err)
	}
	return nil
}

// Unlink удаляет связь между двумя ресурсами внутри viking://resources/.
func (c *Client) Unlink(ctx context.Context, fromURI, toURI string) error {
	if err := validateResourceURI(fromURI, false); err != nil {
		return err
	}
	if err := validateResourceURI(toURI, false); err != nil {
		return err
	}
	if c.baseURL == "" {
		return nil
	}
	opCtx, cancel := withOpTimeout(ctx, c.writeTimeout)
	defer cancel()

	payload, err := json.Marshal(map[string]any{
		"from_uri": fromURI,
		"to_uri":   toURI,
	})
	if err != nil {
		return wrapSanitizedError("unlink", fromURI, err)
	}
	err = doWithPathBusyRetry(opCtx, c.retryBaseDelay, 4, func() error {
		req, err := http.NewRequestWithContext(opCtx, http.MethodDelete, c.baseURL+"/api/v1/relations/link", bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		c.applyRawHeaders(opCtx, req)
		resp, err := c.http.Do(req)
		if err != nil {
			return err
		}
		defer func() {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
		}()
		if resp.StatusCode == http.StatusNotFound {
			return nil
		}
		if resp.StatusCode >= 400 {
			return decodeRawAPIError(resp)
		}
		return nil
	})
	if err != nil {
		return wrapSanitizedError("unlink", fromURI, err)
	}
	return nil
}

func (c *Client) applyRawHeaders(ctx context.Context, req *http.Request) {
	if c.apiKey != "" {
		req.Header.Set("X-API-Key", c.apiKey)
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	req.Header.Set("X-OpenViking-Account", c.account)
	req.Header.Set("X-OpenViking-User", c.user)
	req.Header.Set("X-OpenViking-Role", "admin")
	if id, ok := ActorIdentityFromContext(ctx); ok {
		if id.Account != "" {
			req.Header.Set("X-OpenViking-Account", id.Account)
		}
		req.Header.Set("X-OpenViking-User", id.User)
		if id.SystemPublisher {
			req.Header.Set("X-OpenViking-Role", "admin")
		} else {
			req.Header.Set("X-OpenViking-Role", "user")
		}
	}
	if c.actorPeerID != "" {
		req.Header.Set("X-OpenViking-Actor-Peer", c.actorPeerID)
	}
	if reqID := RequestIDFromContext(ctx); reqID != "" {
		req.Header.Set("X-Request-ID", reqID)
	}
}

func decodeRawAPIError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	var parsed struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		Detail string `json:"detail"`
	}
	_ = json.Unmarshal(body, &parsed)
	msg := strings.TrimSpace(parsed.Error.Message)
	if msg == "" {
		msg = strings.TrimSpace(parsed.Detail)
	}
	code := strings.TrimSpace(parsed.Error.Code)
	if code == "" && resp.StatusCode == http.StatusConflict && strings.Contains(strings.ToLower(string(body)), "path_busy") {
		code = "path_busy"
	}
	return &ovsdk.Error{
		StatusCode: resp.StatusCode,
		Code:       code,
		Message:    msg,
	}
}

func decodeTreeEntries(items []any) []TreeEntry {
	out := make([]TreeEntry, 0, len(items))
	for _, item := range items {
		switch v := item.(type) {
		case map[string]any:
			out = append(out, mapToTreeEntry(v))
		case string:
			out = append(out, TreeEntry{URI: v})
		}
	}
	return out
}

func mapToTreeEntry(m map[string]any) TreeEntry {
	e := TreeEntry{
		URI:  stringField(m, "uri"),
		Name: stringField(m, "name"),
		Raw:  m,
	}
	if isDir, ok := m["isDir"].(bool); ok {
		e.IsDir = isDir
	} else if isDir, ok := m["is_dir"].(bool); ok {
		e.IsDir = isDir
	}
	return e
}

func stringField(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func isSafeTagToken(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			continue
		}
		return false
	}
	return true
}

// Compile-time assertions for all exported interfaces.
var (
	_ Publisher       = (*Client)(nil)
	_ Searcher        = (*Client)(nil)
	_ SkillPublisher  = (*Client)(nil)
	_ TieredReader    = (*Client)(nil)
	_ Deleter         = (*Client)(nil)
	_ RelationManager = (*Client)(nil)
	_ Browser         = (*Client)(nil)
	_ SyncWaiter      = (*Client)(nil)
)

// Ensure unused errors import is kept if needed.
var _ = errors.Is
