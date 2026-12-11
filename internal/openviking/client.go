// Package openviking предоставляет типизированный адаптер поверх официального Go SDK
// github.com/volcengine/OpenViking/sdk/go для публикации viking://resources/ и выборки L0/L1/L2.
package openviking

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	ovsdk "github.com/volcengine/OpenViking/sdk/go"
)

const (
	defaultHealthTimeout = 1 * time.Second
	defaultReadTimeout   = 2 * time.Second
	defaultWriteTimeout  = 30 * time.Second
	defaultWaitTimeout   = 30 * time.Second
)

// ClientConfig задает параметры подключения и устойчивости адаптера OpenViking.
type ClientConfig struct {
	BaseURL           string
	APIKey            string
	Account           string
	User              string
	ActorPeerID       string
	HealthTimeout     time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	WaitTimeout       time.Duration
	RetryBaseDelay    time.Duration
	BreakerThreshold  int
	BreakerCooldown   time.Duration
	EnforceProvenance bool
}

// Client взаимодействует с сервером OpenViking через официальный Go SDK.
type Client struct {
	baseURL           string
	apiKey            string
	account           string
	user              string
	actorPeerID       string
	sdk               *ovsdk.Client
	initErr           error
	http              *http.Client
	healthTimeout     time.Duration
	readTimeout       time.Duration
	writeTimeout      time.Duration
	waitTimeout       time.Duration
	retryBaseDelay    time.Duration
	breaker           *circuitBreaker
	fallback          *BM25Index
	enforceProvenance bool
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
		baseURL:           baseURL,
		apiKey:            apiKey,
		account:           account,
		user:              user,
		actorPeerID:       actorPeerID,
		http:              &http.Client{Timeout: writeTimeout},
		healthTimeout:     healthTimeout,
		readTimeout:       readTimeout,
		writeTimeout:      writeTimeout,
		waitTimeout:       waitTimeout,
		retryBaseDelay:    retryBase,
		breaker:           newCircuitBreaker(cfg.BreakerThreshold, cfg.BreakerCooldown),
		fallback:          NewBM25Index(),
		enforceProvenance: cfg.EnforceProvenance,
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
			c.breaker.recordHealth(false)
		}
		return wrapSanitizedError("health", c.baseURL, err)
	}
	if !ok {
		c.breaker.recordHealth(false)
		return fmt.Errorf("openviking health: %w", ErrUnavailable)
	}
	c.breaker.recordHealth(true)
	return nil
}

// PutResource публикует очищенный Markdown-ресурс по URI viking://resources/...
// через официальный SDK Write (POST /api/v1/content/write) с retry на 409 path_busy.
func (c *Client) PutResource(ctx context.Context, vikingURI, title, markdown string, meta map[string]any) error {
	if c.enforceProvenance {
		var prov WriteProvenance
		if meta != nil {
			switch v := meta["provenance"].(type) {
			case WriteProvenance:
				prov = v
			case *WriteProvenance:
				if v != nil {
					prov = *v
				}
			}
		}
		if err := ValidateWriteProvenance(vikingURI, prov); err != nil {
			return err
		}
	}
	if err := validateResourceURI(vikingURI, false); err != nil {
		return err
	}
	if c.baseURL == "" {
		return nil
	}
	content := formatResourceContent(title, markdown)
	tags := extractSafeTags(meta)
	_, err := doSDKWriteRetry(c, ctx, "put", vikingURI, c.writeTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (struct{}, error) {
		_, callErr := sdk.Write(opCtx, vikingURI, content, &ovsdk.WriteOptions{
			Mode: "replace",
			Wait: false,
			Tags: tags,
		})
		return struct{}{}, callErr
	})
	if err == nil && c.fallback != nil {
		c.fallback.Upsert(BM25Document{
			URI:      vikingURI,
			Title:    strings.TrimSpace(title),
			Abstract: summarizeForBM25(markdown),
			Tags:     tags,
		})
	}
	return err
}

// WriteResourceWithProvenance enforces ValidateWriteProvenance fail-closed before
// issuing any HTTP write request to OpenViking.
func (c *Client) WriteResourceWithProvenance(ctx context.Context, uri, content string, meta WriteProvenance) error {
	if err := ValidateWriteProvenance(uri, meta); err != nil {
		return err
	}
	writeMeta := map[string]any{
		"provenance": meta,
		"trust_tier": TagTrustTier(meta),
		"source":     strings.TrimSpace(meta.Source),
	}
	if pid := strings.TrimSpace(meta.ProposalID); pid != "" {
		writeMeta["proposal_id"] = pid
	}
	return c.PutResource(ctx, uri, "", content, writeMeta)
}

// PutSkill устанавливает встроенный документ SKILL.md в viking://agent/skills.
func (c *Client) PutSkill(ctx context.Context, skillMarkdown string) error {
	if c.baseURL == "" || c.sdk == nil {
		return nil
	}
	_, err := doSDKWriteRetry(c, ctx, "put_skill", "viking://agent/skills", c.writeTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (struct{}, error) {
		_, callErr := sdk.AddSkill(opCtx, skillMarkdown, &ovsdk.AddSkillOptions{
			TargetURI: "viking://agent/skills",
			Wait:      false,
		})
		return struct{}{}, callErr
	})
	return err
}

// Rm удаляет ресурс из viking://resources/ (404 Not Found трактуется идемпотентно как nil).
func (c *Client) Rm(ctx context.Context, vikingURI string, recursive bool) error {
	if err := validateResourceURI(vikingURI, false); err != nil {
		return err
	}
	if c.baseURL == "" {
		return nil
	}
	_, err := doSDKWriteRetry(c, ctx, "rm", vikingURI, c.writeTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (struct{}, error) {
		callErr := sdk.Remove(opCtx, vikingURI, &ovsdk.RemoveOptions{
			Recursive: recursive,
			Wait:      false,
		})
		if isNotFoundErr(callErr) {
			return struct{}{}, nil
		}
		return struct{}{}, callErr
	})
	if err == nil && c.fallback != nil {
		if recursive {
			c.fallback.DeletePrefix(vikingURI)
		} else {
			c.fallback.Delete(vikingURI)
		}
	}
	return err
}

// Find выполняет семантический векторный поиск под viking://resources/ с защитой circuit breaker
// и автоматическим degraded BM25 fallback при недоступности OpenViking.
func (c *Client) Find(ctx context.Context, query string, limit int) ([]SemanticHit, error) {
	return c.FindScoped(ctx, query, FindOptions{Limit: limit})
}

// SeedFallback предзаполняет локальный BM25 fallback индекс кэшированными L0/L1 материалами.
func (c *Client) SeedFallback(docs ...BM25Document) {
	if c == nil || c.fallback == nil {
		return
	}
	c.fallback.UpsertBatch(docs)
}

// FallbackIndex возвращает локальный pure-Go BM25 индекс клиента.
func (c *Client) FallbackIndex() *BM25Index {
	if c == nil {
		return nil
	}
	return c.fallback
}

// Abstract возвращает уровень L0 для ресурса под viking://resources/.
func (c *Client) Abstract(ctx context.Context, vikingURI string) (string, error) {
	if err := validateResourceURI(vikingURI, true); err != nil {
		return "", err
	}
	if c.baseURL == "" {
		return "", nil
	}
	return doSDKCall(c, ctx, "abstract", vikingURI, c.readTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (string, error) {
		return sdk.Abstract(opCtx, vikingURI)
	})
}

// Overview возвращает уровень L1 для ресурса под viking://resources/.
func (c *Client) Overview(ctx context.Context, vikingURI string) (string, error) {
	if err := validateResourceURI(vikingURI, true); err != nil {
		return "", err
	}
	if c.baseURL == "" {
		return "", nil
	}
	return doSDKCall(c, ctx, "overview", vikingURI, c.readTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (string, error) {
		return sdk.Overview(opCtx, vikingURI)
	})
}

// Read возвращает полный контент уровня L2 для ресурса под viking://resources/.
func (c *Client) Read(ctx context.Context, vikingURI string) (string, error) {
	if err := validateResourceURI(vikingURI, false); err != nil {
		return "", err
	}
	if c.baseURL == "" {
		return "", nil
	}
	return doSDKCall(c, ctx, "read", vikingURI, c.readTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (string, error) {
		return sdk.Read(opCtx, vikingURI, 0, -1)
	})
}

// Stat возвращает метаданные ресурса под viking://resources/.
func (c *Client) Stat(ctx context.Context, vikingURI string) (*ResourceStat, error) {
	if c.baseURL == "" || c.sdk == nil {
		return nil, nil
	}
	if err := validateResourceURI(vikingURI, true); err != nil {
		return nil, err
	}
	raw, err := doSDKCall(c, ctx, "stat", vikingURI, c.readTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		return sdk.Stat(opCtx, vikingURI)
	})
	if err != nil {
		return nil, err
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
	items, err := doSDKCall(c, ctx, "ls", vikingURI, c.readTimeout, func(opCtx context.Context, sdk *ovsdk.Client) ([]any, error) {
		return sdk.List(opCtx, vikingURI, nil)
	})
	if err != nil {
		return nil, err
	}
	return decodeTreeEntries(items), nil
}

// scanTimeout возвращает увеличенный таймаут для тяжелых операций обхода дерева и сверки
// консистентности (Tree, CheckConsistency), которые не укладываются в 2s readTimeout при 1500+ ресурсах.
func (c *Client) scanTimeout() time.Duration {
	t := c.writeTimeout
	if t <= 0 {
		t = defaultWriteTimeout
	}
	if c.readTimeout > t {
		t = c.readTimeout
	}
	return t
}

// Tree возвращает дерево записей под viking://resources/... с глубоким обходом
// (достаточным для ресурсов на глубине 5-6 уровней) и увеличенным таймаутом сканирования.
func (c *Client) Tree(ctx context.Context, vikingURI string) ([]TreeEntry, error) {
	if c.baseURL == "" || c.sdk == nil {
		return nil, nil
	}
	if err := validateResourceURI(vikingURI, true); err != nil {
		return nil, err
	}
	levelLimit := 16
	includeMeta := false
	opts := &ovsdk.TreeOptions{
		LevelLimit:      &levelLimit,
		NodeLimit:       10000,
		IncludeAbstract: &includeMeta,
		IncludeOverview: &includeMeta,
	}
	items, err := doSDKCall(c, ctx, "tree", vikingURI, c.scanTimeout(), func(opCtx context.Context, sdk *ovsdk.Client) ([]map[string]any, error) {
		return sdk.Tree(opCtx, vikingURI, opts)
	})
	if err != nil {
		return nil, err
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
	raw, err := doSDKCall(c, ctx, "grep", vikingURI, c.readTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		return sdk.Grep(opCtx, vikingURI, pattern, nil)
	})
	if err != nil {
		return nil, err
	}
	return decodeGrepMatches(raw), nil
}

// Glob ищет пути по маске под viking://resources/...
func (c *Client) Glob(ctx context.Context, vikingURI, pattern string) ([]string, error) {
	if c.baseURL == "" || c.sdk == nil {
		return nil, nil
	}
	if err := validateResourceURI(vikingURI, true); err != nil {
		return nil, err
	}
	raw, err := doSDKCall(c, ctx, "glob", vikingURI, c.readTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		return sdk.Glob(opCtx, pattern, vikingURI, nil)
	})
	if err != nil {
		return nil, err
	}
	return decodeGlobMatches(raw), nil
}

// WaitProcessed дожидается завершения фоновых очередей индексации OpenViking.
func (c *Client) WaitProcessed(ctx context.Context) (*WaitResult, error) {
	if c.baseURL == "" || c.sdk == nil {
		return &WaitResult{}, nil
	}
	raw, err := doSDKCall(c, ctx, "wait_processed", c.baseURL, c.waitTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		return sdk.WaitProcessed(opCtx, nil)
	})
	if err != nil {
		return nil, err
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
	done, ok := c.breaker.allow()
	if !ok {
		return nil, circuitOpenError("relations", vikingURI)
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	endpoint := c.baseURL + "/api/v1/relations?uri=" + url.QueryEscape(vikingURI)
	req, err := http.NewRequestWithContext(opCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		done(true)
		return nil, wrapSanitizedError("relations", vikingURI, err)
	}
	c.applyRawHeaders(opCtx, req)
	resp, err := c.http.Do(req)
	if err != nil {
		done(!shouldRecordBreakerFailure(err))
		return nil, wrapSanitizedError("relations", vikingURI, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		apiErr := decodeRawAPIError(resp)
		done(!shouldRecordBreakerFailure(apiErr))
		return nil, wrapSanitizedError("relations", vikingURI, apiErr)
	}
	var decoded struct {
		Result []Relation `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&decoded); err != nil {
		done(true)
		return nil, fmt.Errorf("openviking relations %s: decode: %w", vikingURI, err)
	}
	done(true)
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
	err = doWithPathBusyRetry(opCtx, c.retryBaseDelay, defaultPathBusyMaxAttempts, func() error {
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
	err = doWithPathBusyRetry(opCtx, c.retryBaseDelay, defaultPathBusyMaxAttempts, func() error {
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
	if code == "" && resp.StatusCode == http.StatusConflict {
		lowBody := strings.ToLower(string(body))
		for _, marker := range []string{"path_busy", "resourcebusy", "locked"} {
			if strings.Contains(lowBody, marker) {
				code = "path_busy"
				break
			}
		}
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
