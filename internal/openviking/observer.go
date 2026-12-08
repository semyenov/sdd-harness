package openviking

import (
	"context"
	"fmt"
	"sort"
	"strings"

	ovsdk "github.com/volcengine/OpenViking/sdk/go"
)

const defaultResourceRootURI = "viking://resources"

// validateConsistencyURI проверяет, что URI является корнем "viking://resources"
// или дочерним ресурсом под "viking://resources/" без path traversal, percent-encoding и управляющих символов.
func validateConsistencyURI(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == defaultResourceRootURI || trimmed == resourceURIPrefix {
		return defaultResourceRootURI, nil
	}
	if strings.Contains(trimmed, "%") {
		return "", fmt.Errorf("%w: percent-encoding is not allowed in %q", ErrInvalidURI, raw)
	}
	if err := validateResourceURI(trimmed, true); err != nil {
		return "", err
	}
	return strings.TrimRight(trimmed, "/"), nil
}

// ValidateReindexMode проверяет разрешенный режим переиндексации.
func ValidateReindexMode(mode string) (string, error) {
	clean := strings.ToLower(strings.TrimSpace(mode))
	switch clean {
	case "", "full", "incremental", "vector":
		return clean, nil
	default:
		return "", fmt.Errorf("openviking reindex: unsupported mode %q", sanitizeSafeCode(clean, "invalid_mode"))
	}
}

func (c *Client) sdkUnavailableErr(op, uri string) error {
	if c.initErr != nil {
		return wrapSanitizedError(op, uri, c.initErr)
	}
	return fmt.Errorf("openviking %s %s: %w", op, uri, ErrUnavailable)
}

// Status возвращает нормализованную сводку наблюдателя OpenViking через GetStatus.
func (c *Client) Status(ctx context.Context) (*ObserverStatus, error) {
	if c.baseURL == "" {
		return &ObserverStatus{Healthy: true}, nil
	}
	if c.initErr != nil || c.sdk == nil {
		return nil, c.sdkUnavailableErr("status", c.baseURL)
	}
	if !c.breaker.allow() {
		return nil, fmt.Errorf("openviking status: %w (circuit open)", ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	raw, err := c.sdkFor(opCtx).GetStatus(opCtx)
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return nil, wrapSanitizedError("status", c.baseURL, err)
	}
	c.breaker.recordSuccess()
	return parseObserverStatus(raw), nil
}

// QueueStatus возвращает сырую сводку очереди индексации OpenViking.
func (c *Client) QueueStatus(ctx context.Context) (map[string]any, error) {
	return c.callObserverMap(ctx, "queue_status", func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		return sdk.QueueStatus(opCtx)
	})
}

// ModelsStatus возвращает сводку моделей эмбеддингов/VLM OpenViking.
func (c *Client) ModelsStatus(ctx context.Context) (map[string]any, error) {
	return c.callObserverMap(ctx, "models_status", func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		return sdk.ModelsStatus(opCtx)
	})
}

// VikingDBStatus возвращает сводку векторного хранилища VikingDB.
func (c *Client) VikingDBStatus(ctx context.Context) (map[string]any, error) {
	return c.callObserverMap(ctx, "vikingdb_status", func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		return sdk.VikingDBStatus(opCtx)
	})
}

func (c *Client) callObserverMap(ctx context.Context, op string, fn func(context.Context, *ovsdk.Client) (map[string]any, error)) (map[string]any, error) {
	if c.baseURL == "" {
		return map[string]any{}, nil
	}
	if c.initErr != nil || c.sdk == nil {
		return nil, c.sdkUnavailableErr(op, c.baseURL)
	}
	if !c.breaker.allow() {
		return nil, fmt.Errorf("openviking %s: %w (circuit open)", op, ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	raw, err := fn(opCtx, c.sdkFor(opCtx))
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return nil, wrapSanitizedError(op, c.baseURL, err)
	}
	c.breaker.recordSuccess()
	if raw == nil {
		return map[string]any{}, nil
	}
	return raw, nil
}

// ListTasks возвращает санитизированный список фоновых задач OpenViking.
func (c *Client) ListTasks(ctx context.Context, filter TaskFilter) ([]TaskSummary, error) {
	if c.baseURL == "" {
		return nil, nil
	}
	if c.initErr != nil || c.sdk == nil {
		return nil, c.sdkUnavailableErr("list_tasks", c.baseURL)
	}
	if !c.breaker.allow() {
		return nil, fmt.Errorf("openviking list_tasks: %w (circuit open)", ErrUnavailable)
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	items, err := c.sdkFor(opCtx).ListTasks(opCtx, &ovsdk.ListTasksOptions{
		TaskType:   strings.TrimSpace(filter.TaskType),
		Status:     strings.TrimSpace(filter.Status),
		ResourceID: strings.TrimSpace(filter.ResourceID),
		Limit:      limit,
	})
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return nil, wrapSanitizedError("list_tasks", c.baseURL, err)
	}
	c.breaker.recordSuccess()

	out := make([]TaskSummary, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if len(out) >= limit {
			break
		}
		taskID := firstNonEmptyString(m, "task_id", "id")
		rawErr := firstNonEmptyString(m, "error", "error_message")
		out = append(out, TaskSummary{
			TaskID:     sanitizeSafeCode(taskID, ""),
			TaskType:   sanitizeSafeCode(firstNonEmptyString(m, "task_type", "type"), ""),
			Status:     sanitizeSafeCode(firstNonEmptyString(m, "status", "state"), ""),
			ResourceID: sanitizeResourceDisplay(firstNonEmptyString(m, "resource_id", "uri")),
			Error:      sanitizeSafeCode(rawErr, "task_error"),
		})
	}
	return out, nil
}

// CheckConsistency проверяет согласованность файловой системы и векторного индекса под viking://resources.
func (c *Client) CheckConsistency(ctx context.Context, vikingURI string) (*ConsistencyReport, error) {
	cleanURI, err := validateConsistencyURI(vikingURI)
	if err != nil {
		return nil, err
	}
	if c.baseURL == "" {
		return &ConsistencyReport{URI: cleanURI, Consistent: true}, nil
	}
	if c.initErr != nil || c.sdk == nil {
		return nil, c.sdkUnavailableErr("check_consistency", cleanURI)
	}
	if !c.breaker.allow() {
		return nil, fmt.Errorf("openviking check_consistency %s: %w (circuit open)", cleanURI, ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	raw, err := c.sdkFor(opCtx).CheckConsistency(opCtx, cleanURI)
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return nil, wrapSanitizedError("check_consistency", cleanURI, err)
	}
	c.breaker.recordSuccess()
	return parseConsistencyReport(cleanURI, raw), nil
}

// Reindex запускает переиндексацию поддерева под viking://resources с защитой circuit breaker и retry на 409 path_busy.
func (c *Client) Reindex(ctx context.Context, vikingURI string, opts ReindexOptions) (*ReindexResult, error) {
	cleanURI, err := validateConsistencyURI(vikingURI)
	if err != nil {
		return nil, err
	}
	mode, err := ValidateReindexMode(opts.Mode)
	if err != nil {
		return nil, err
	}
	if c.baseURL == "" {
		return &ReindexResult{URI: cleanURI, Status: "noop", Queued: false}, nil
	}
	if c.initErr != nil || c.sdk == nil {
		return nil, c.sdkUnavailableErr("reindex", cleanURI)
	}
	if !c.breaker.allow() {
		return nil, fmt.Errorf("openviking reindex %s: %w (circuit open)", cleanURI, ErrUnavailable)
	}
	timeout := c.writeTimeout
	if opts.Wait && c.waitTimeout > timeout {
		timeout = c.waitTimeout
	}
	opCtx, cancel := withOpTimeout(ctx, timeout)
	defer cancel()

	sdkOpts := &ovsdk.ReindexOptions{
		Mode:      mode,
		Wait:      opts.Wait,
		Force:     opts.Force,
		Recursive: opts.Recursive,
	}

	var raw map[string]any
	sdk := c.sdkFor(opCtx)
	err = doWithPathBusyRetry(opCtx, c.retryBaseDelay, 4, func() error {
		var callErr error
		raw, callErr = sdk.Reindex(opCtx, cleanURI, sdkOpts)
		return callErr
	})
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return nil, wrapSanitizedError("reindex", cleanURI, err)
	}
	c.breaker.recordSuccess()
	return parseReindexResult(cleanURI, raw, !opts.Wait), nil
}

func parseObserverStatus(raw map[string]any) *ObserverStatus {
	st := &ObserverStatus{Healthy: true}
	if len(raw) == 0 {
		return st
	}
	if v, ok := extractHealthBool(raw, "is_healthy", "healthy", "ok"); ok {
		st.Healthy = v
	}
	components, _ := raw["components"].(map[string]any)
	lookupAll := func(keys ...string) []map[string]any {
		var out []map[string]any
		for _, k := range keys {
			if m, ok := raw[k].(map[string]any); ok {
				out = append(out, m)
			}
			if components != nil {
				if m, ok := components[k].(map[string]any); ok {
					out = append(out, m)
				}
			}
		}
		return out
	}

	if modelMaps := lookupAll("models", "model", "vlm", "embedding"); len(modelMaps) > 0 {
		allOK := true
		found := false
		for _, mm := range modelMaps {
			if v, ok := extractHealthBool(mm, "is_healthy", "healthy", "ok", "available"); ok {
				found = true
				if !v {
					allOK = false
				}
			}
		}
		if found {
			st.ModelsOK = &allOK
		}
	} else if v, ok := raw["models_ok"].(bool); ok {
		st.ModelsOK = &v
	}

	if dbMaps := lookupAll("vikingdb", "vector_db", "vectordb", "db"); len(dbMaps) > 0 {
		allOK := true
		found := false
		for _, dm := range dbMaps {
			if v, ok := extractHealthBool(dm, "is_healthy", "healthy", "ok", "available"); ok {
				found = true
				if !v {
					allOK = false
				}
			}
		}
		if found {
			st.VikingDBOK = &allOK
		}
	} else if v, ok := raw["vikingdb_ok"].(bool); ok {
		st.VikingDBOK = &v
	}

	var reasons []string
	if qMaps := lookupAll("queue", "queues"); len(qMaps) > 0 {
		qMap := qMaps[0]
		st.QueuePending, _ = extractFirstPresentInt(qMap, "pending", "in_progress", "queued", "backlog", "size")
		st.QueueErrors, _ = extractFirstPresentInt(qMap, "errors", "error_count", "failed", "failed_count")
		if v, ok := extractHealthBool(qMap, "is_healthy", "healthy", "ok"); ok && !v {
			st.Healthy = false
			reasons = append(reasons, "queue_unhealthy")
		}
	} else {
		st.QueuePending, _ = extractFirstPresentInt(raw, "queue_pending")
		st.QueueErrors, _ = extractFirstPresentInt(raw, "queue_errors")
	}

	if st.ModelsOK != nil && !*st.ModelsOK {
		st.Healthy = false
		reasons = append(reasons, "models_unhealthy")
	}
	if st.VikingDBOK != nil && !*st.VikingDBOK {
		st.Healthy = false
		reasons = append(reasons, "vikingdb_unhealthy")
	}
	if st.QueueErrors > 0 {
		st.Healthy = false
		reasons = append(reasons, fmt.Sprintf("queue_errors=%d", st.QueueErrors))
	}
	if rawReason := firstNonEmptyString(raw, "degraded_reason", "error"); rawReason != "" {
		reasons = append(reasons, sanitizeSafeCode(rawReason, "upstream_degraded"))
	}
	if !st.Healthy && len(reasons) == 0 {
		reasons = append(reasons, "openviking_unhealthy")
	}
	if len(reasons) > 0 {
		st.DegradedReason = strings.Join(reasons, "; ")
	}
	return st
}

func parseConsistencyReport(uri string, raw map[string]any) *ConsistencyReport {
	rep := &ConsistencyReport{
		URI:        uri,
		Consistent: true,
	}
	if len(raw) == 0 {
		return rep
	}
	if v, ok := extractHealthBool(raw, "consistent", "is_consistent", "ok"); ok {
		rep.Consistent = v
	}

	breakdown := make(map[string]int)
	collectBreakdown := func(m map[string]any) {
		if len(m) == 0 {
			return
		}
		listKeys := []string{
			"fs_only", "vector_only", "missing_in_vector", "missing_in_fs",
			"drifted", "mismatched", "stale", "unindexed", "missing", "orphans",
		}
		for _, k := range listKeys {
			if arr, ok := m[k].([]any); ok && len(arr) > 0 {
				breakdown[k] = len(arr)
			}
		}
		countKeys := map[string]string{
			"missing_count":   "missing",
			"orphan_count":    "orphans",
			"drifted_count":   "drifted",
			"stale_count":     "stale",
			"unindexed_count": "unindexed",
		}
		for srcKey, dstKey := range countKeys {
			if n, ok := extractFirstPresentInt(m, srcKey); ok && n > 0 {
				if _, exists := breakdown[dstKey]; !exists {
					breakdown[dstKey] = n
				}
			}
		}
	}
	collectBreakdown(raw)
	if details, ok := raw["details"].(map[string]any); ok {
		collectBreakdown(details)
	}
	if counts, ok := raw["counts"].(map[string]any); ok {
		collectBreakdown(counts)
	}

	breakdownSum := 0
	for _, n := range breakdown {
		breakdownSum += n
	}

	if n, ok := extractFirstPresentInt(raw, "issue_count", "inconsistent_count", "total_issues"); ok {
		rep.IssueCount = n
	} else if breakdownSum > 0 {
		rep.IssueCount = breakdownSum
	} else if arr, ok := raw["issues"].([]any); ok {
		rep.IssueCount = len(arr)
	} else if arr, ok := raw["inconsistencies"].([]any); ok {
		rep.IssueCount = len(arr)
	}

	if len(breakdown) > 0 {
		rep.Breakdown = breakdown
	}
	if rep.IssueCount > 0 {
		rep.Consistent = false
	}
	if rawSummary := firstNonEmptyString(raw, "summary", "status", "message"); rawSummary != "" {
		rep.Summary = sanitizeSafeCode(rawSummary, "consistency_report")
	} else if len(breakdown) > 0 {
		keys := make([]string, 0, len(breakdown))
		for k := range breakdown {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s=%d", k, breakdown[k]))
		}
		rep.Summary = strings.Join(parts, ",")
	} else if !rep.Consistent {
		rep.Summary = "inconsistent_no_details"
	}
	return rep
}

func parseReindexResult(uri string, raw map[string]any, defaultQueued bool) *ReindexResult {
	res := &ReindexResult{
		URI:    uri,
		Status: "accepted",
		Queued: defaultQueued,
	}
	if len(raw) == 0 {
		return res
	}
	res.TaskID = sanitizeSafeCode(firstNonEmptyString(raw, "task_id", "id"), "")
	if st := sanitizeSafeCode(firstNonEmptyString(raw, "status", "state"), ""); st != "" {
		res.Status = st
	}
	if q, ok := raw["queued"].(bool); ok {
		res.Queued = q
	} else if defaultQueued && res.TaskID != "" {
		switch strings.ToLower(res.Status) {
		case "completed", "ok", "done", "succeeded", "finished":
			res.Queued = false
		default:
			res.Queued = true
		}
	}
	return res
}

func extractHealthBool(m map[string]any, keys ...string) (bool, bool) {
	for _, k := range keys {
		if v, ok := m[k].(bool); ok {
			return v, true
		}
	}
	if st, ok := m["status"].(string); ok {
		switch strings.ToLower(strings.TrimSpace(st)) {
		case "ok", "healthy", "ready":
			return true, true
		case "error", "unhealthy", "degraded", "failed", "down":
			return false, true
		}
	}
	return false, false
}

// extractFirstPresentInt возвращает значение первого присутствующего числового ключа (включая 0).
func extractFirstPresentInt(m map[string]any, keys ...string) (int, bool) {
	for _, k := range keys {
		raw, exists := m[k]
		if !exists || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case float64:
			if v < 0 {
				return 0, true
			}
			return int(v), true
		case int:
			if v < 0 {
				return 0, true
			}
			return v, true
		case int64:
			if v < 0 {
				return 0, true
			}
			return int(v), true
		}
	}
	return 0, false
}

func firstNonEmptyString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// sanitizeSafeCode пропускает только короткий машинный код ([a-zA-Z0-9._:=/-], <= 64 символов).
// Произвольный текст (который может содержать Bearer-токены, URL с паролями или сырые промпты)
// заменяется на безопасный статический fallback.
func sanitizeSafeCode(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) > 64 {
		return fallback
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_' || r == '.' || r == ':' || r == '=' || r == '/' {
			continue
		}
		return fallback
	}
	low := strings.ToLower(s)
	if strings.Contains(low, "bearer") || strings.Contains(low, "secret") || strings.Contains(low, "token") || strings.Contains(low, "password") {
		return fallback
	}
	return s
}

// sanitizeResourceDisplay безопасно очищает URI/идентификатор ресурса без обрезки длинных путей viking://resources/...
func sanitizeResourceDisplay(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") && !strings.HasPrefix(s, "viking://") {
		return ""
	}
	var b strings.Builder
	count := 0
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		if count >= 256 {
			break
		}
		b.WriteRune(r)
		count++
	}
	return b.String()
}

// Compile-time assertions for Observer and ConsistencyManager.
var (
	_ Observer           = (*Client)(nil)
	_ ConsistencyManager = (*Client)(nil)
)
