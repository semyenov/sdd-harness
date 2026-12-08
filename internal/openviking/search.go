package openviking

import (
	"context"
	"fmt"
	"strings"

	ovsdk "github.com/volcengine/OpenViking/sdk/go"
)

// FindOptions задает параметры прицельного семантического поиска OpenViking.
type FindOptions struct {
	TargetURIs     []string `json:"target_uris,omitempty"`
	Limit          int      `json:"limit,omitempty"`
	ScoreThreshold float64  `json:"score_threshold,omitempty"`
	Tags           []string `json:"tags,omitempty"`
	Level          []int    `json:"level,omitempty"`
}

// ScopedSearcher расширяет Searcher поддержкой серверных фильтров TargetURIs, ScoreThreshold, Tags и Level.
type ScopedSearcher interface {
	FindScoped(ctx context.Context, query string, opts FindOptions) ([]SemanticHit, error)
}

// ListOptions задает параметры пагинированного листинга каталога OpenViking.
type ListOptions struct {
	Offset    int      `json:"offset,omitempty"`
	Limit     int      `json:"limit,omitempty"`
	NodeLimit int      `json:"node_limit,omitempty"`
	Recursive bool     `json:"recursive,omitempty"`
	Tags      []string `json:"tags,omitempty"`
}

// TreeOptions задает параметры пагинированного обхода дерева OpenViking.
type TreeOptions struct {
	Offset          int      `json:"offset,omitempty"`
	Limit           int      `json:"limit,omitempty"`
	NodeLimit       int      `json:"node_limit,omitempty"`
	LevelLimit      *int     `json:"level_limit,omitempty"`
	DirectoriesOnly bool     `json:"directories_only,omitempty"`
	Tags            []string `json:"tags,omitempty"`
}

// TreePage представляет страницу результатов LsPage или TreePage с признаком наличия продолжения.
type TreePage struct {
	Entries []TreeEntry `json:"entries"`
	HasMore bool        `json:"has_more"`
}

// GrepOptions задает параметры мульти-корневого поиска GrepMulti.
type GrepOptions struct {
	CaseInsensitive bool     `json:"case_insensitive,omitempty"`
	NodeLimit       *int     `json:"node_limit,omitempty"`
	LevelLimit      *int     `json:"level_limit,omitempty"`
	Tags            []string `json:"tags,omitempty"`
}

// GlobOptions задает параметры мульти-корневого поиска GlobMulti.
type GlobOptions struct {
	NodeLimit *int     `json:"node_limit,omitempty"`
	Tags      []string `json:"tags,omitempty"`
}

// PagedBrowser предоставляет пагинированный просмотр и мульти-корневой поиск под viking://resources.
type PagedBrowser interface {
	LsPage(ctx context.Context, vikingURI string, opts ListOptions) (*TreePage, error)
	TreePage(ctx context.Context, vikingURI string, opts TreeOptions) (*TreePage, error)
	GrepMulti(ctx context.Context, uris []string, pattern string, opts GrepOptions) ([]GrepMatch, error)
	GlobMulti(ctx context.Context, uris []string, pattern string, opts GlobOptions) ([]string, error)
}

// FindScoped выполняет семантический векторный поиск под viking://resources с серверными фильтрами.
func (c *Client) FindScoped(ctx context.Context, query string, opts FindOptions) ([]SemanticHit, error) {
	if strings.TrimSpace(query) == "" {
		return nil, nil
	}
	var targetURI any = defaultResourceRootURI
	if len(opts.TargetURIs) > 0 {
		cleanURIs := make([]string, 0, len(opts.TargetURIs))
		for _, raw := range opts.TargetURIs {
			clean, err := validateConsistencyURI(raw)
			if err != nil {
				return nil, err
			}
			cleanURIs = append(cleanURIs, clean)
		}
		if len(cleanURIs) == 1 {
			targetURI = cleanURIs[0]
		} else {
			targetURI = cleanURIs
		}
	}
	if c.baseURL == "" || c.sdk == nil {
		return nil, nil
	}
	if !c.breaker.allow() {
		return nil, fmt.Errorf("openviking find: %w (circuit open)", ErrUnavailable)
	}
	limit := opts.Limit
	if limit <= 0 || limit > 25 {
		limit = 10
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	includeProvenance := false
	readContent := false
	sdkOpts := &ovsdk.FindOptions{
		Limit:             limit,
		TargetURI:         targetURI,
		IncludeProvenance: &includeProvenance,
		ReadContent:       &readContent,
	}
	if opts.ScoreThreshold > 0 {
		th := opts.ScoreThreshold
		sdkOpts.ScoreThreshold = &th
	}
	if len(opts.Tags) > 0 {
		var cleanTags []string
		for _, t := range opts.Tags {
			t = strings.TrimSpace(t)
			if isSafeFilterTag(t) {
				cleanTags = append(cleanTags, t)
			}
		}
		if len(cleanTags) > 0 {
			sdkOpts.Tags = cleanTags
		}
	}
	if len(opts.Level) > 0 {
		var cleanLevels []int
		for _, lv := range opts.Level {
			if lv >= 0 && lv <= 2 {
				cleanLevels = append(cleanLevels, lv)
			}
		}
		if len(cleanLevels) > 0 {
			sdkOpts.Level = cleanLevels
		}
	}

	res, err := c.sdkFor(opCtx).Find(opCtx, strings.TrimSpace(query), sdkOpts)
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

// LsPage возвращает пагинированный список записей каталога под viking://resources.
func (c *Client) LsPage(ctx context.Context, vikingURI string, opts ListOptions) (*TreePage, error) {
	cleanURI, err := validateConsistencyURI(vikingURI)
	if err != nil {
		return nil, err
	}
	if c.baseURL == "" || c.sdk == nil {
		return &TreePage{}, nil
	}
	if !c.breaker.allow() {
		return nil, fmt.Errorf("openviking ls_page %s: %w (circuit open)", cleanURI, ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	page, err := c.sdkFor(opCtx).ListPage(opCtx, cleanURI, &ovsdk.ListOptions{
		Offset:    opts.Offset,
		Limit:     opts.Limit,
		NodeLimit: opts.NodeLimit,
		Recursive: opts.Recursive,
		Tags:      opts.Tags,
	})
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return nil, wrapSanitizedError("ls_page", cleanURI, err)
	}
	c.breaker.recordSuccess()
	if page == nil {
		return &TreePage{}, nil
	}
	return &TreePage{
		Entries: decodeTreeEntries(page.Result),
		HasMore: page.HasMore,
	}, nil
}

// TreePage возвращает пагинированное дерево записей под viking://resources.
func (c *Client) TreePage(ctx context.Context, vikingURI string, opts TreeOptions) (*TreePage, error) {
	cleanURI, err := validateConsistencyURI(vikingURI)
	if err != nil {
		return nil, err
	}
	if c.baseURL == "" || c.sdk == nil {
		return &TreePage{}, nil
	}
	if !c.breaker.allow() {
		return nil, fmt.Errorf("openviking tree_page %s: %w (circuit open)", cleanURI, ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	page, err := c.sdkFor(opCtx).TreePage(opCtx, cleanURI, &ovsdk.TreeOptions{
		Offset:          opts.Offset,
		Limit:           opts.Limit,
		NodeLimit:       opts.NodeLimit,
		LevelLimit:      opts.LevelLimit,
		DirectoriesOnly: opts.DirectoriesOnly,
		Tags:            opts.Tags,
	})
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return nil, wrapSanitizedError("tree_page", cleanURI, err)
	}
	c.breaker.recordSuccess()
	if page == nil {
		return &TreePage{}, nil
	}
	entries := make([]TreeEntry, 0, len(page.Result))
	for _, m := range page.Result {
		entries = append(entries, mapToTreeEntry(m))
	}
	return &TreePage{
		Entries: entries,
		HasMore: page.HasMore,
	}, nil
}

// GrepMulti выполняет полнотекстовый поиск по нескольким поддеревьям viking://resources.
func (c *Client) GrepMulti(ctx context.Context, uris []string, pattern string, opts GrepOptions) ([]GrepMatch, error) {
	cleanURIs, err := validateMultiResourceURIs(uris)
	if err != nil {
		return nil, err
	}
	if c.baseURL == "" || c.sdk == nil {
		return nil, nil
	}
	if !c.breaker.allow() {
		return nil, fmt.Errorf("openviking grep_multi: %w (circuit open)", ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	raw, err := c.sdkFor(opCtx).GrepMulti(opCtx, cleanURIs, pattern, &ovsdk.GrepOptions{
		CaseInsensitive: opts.CaseInsensitive,
		NodeLimit:       opts.NodeLimit,
		LevelLimit:      opts.LevelLimit,
		Tags:            opts.Tags,
	})
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return nil, wrapSanitizedError("grep_multi", cleanURIs[0], err)
	}
	c.breaker.recordSuccess()
	return decodeGrepMatches(raw), nil
}

// GlobMulti выполняет поиск по маске сразу по нескольким поддеревьям viking://resources.
func (c *Client) GlobMulti(ctx context.Context, uris []string, pattern string, opts GlobOptions) ([]string, error) {
	cleanURIs, err := validateMultiResourceURIs(uris)
	if err != nil {
		return nil, err
	}
	if c.baseURL == "" || c.sdk == nil {
		return nil, nil
	}
	if !c.breaker.allow() {
		return nil, fmt.Errorf("openviking glob_multi: %w (circuit open)", ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	raw, err := c.sdkFor(opCtx).GlobMulti(opCtx, pattern, cleanURIs, &ovsdk.GlobOptions{
		NodeLimit: opts.NodeLimit,
		Tags:      opts.Tags,
	})
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return nil, wrapSanitizedError("glob_multi", cleanURIs[0], err)
	}
	c.breaker.recordSuccess()
	return decodeGlobMatches(raw), nil
}

func validateMultiResourceURIs(uris []string) ([]string, error) {
	if len(uris) == 0 {
		return nil, fmt.Errorf("%w: at least one viking://resources URI is required", ErrInvalidURI)
	}
	clean := make([]string, 0, len(uris))
	for _, raw := range uris {
		u, err := validateConsistencyURI(raw)
		if err != nil {
			return nil, err
		}
		clean = append(clean, u)
	}
	return clean, nil
}

func isSafeFilterTag(s string) bool {
	if s == "" || len(s) > 129 {
		return false
	}
	if k, v, hasEq := strings.Cut(s, "="); hasEq {
		return isSafeTagToken(k) && isSafeTagToken(v)
	}
	return isSafeTagToken(s)
}

func decodeGrepMatches(raw map[string]any) []GrepMatch {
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
	return out
}

func decodeGlobMatches(raw map[string]any) []string {
	var out []string
	if matches, ok := raw["matches"].([]any); ok {
		for _, item := range matches {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

var (
	_ ScopedSearcher = (*Client)(nil)
	_ PagedBrowser   = (*Client)(nil)
)
