package openviking

import (
	"context"
	"fmt"
	"strings"

	ovsdk "github.com/volcengine/OpenViking/sdk/go"
)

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
	limit := opts.Limit
	if limit <= 0 || limit > 25 {
		limit = 10
	}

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
			if t = strings.TrimSpace(t); isSafeFilterTag(t) {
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

	res, err := doSDKCall(c, ctx, "find", resourceURIPrefix, c.readTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (*ovsdk.FindResult, error) {
		return sdk.Find(opCtx, strings.TrimSpace(query), sdkOpts)
	})
	if err != nil {
		if isFallbackEligibleErr(err) && c.fallback != nil && c.fallback.Len() > 0 {
			return c.fallback.Search(query, opts), nil
		}
		return nil, err
	}
	if res == nil {
		return nil, nil
	}
	hits := make([]SemanticHit, 0, len(res.Resources))
	var cacheDocs []BM25Document
	for _, r := range res.Resources {
		hits = append(hits, SemanticHit{
			URI:      r.URI,
			Score:    r.Score,
			Abstract: r.Abstract,
			Overview: r.Overview,
			Level:    r.Level,
		})
		if r.URI != "" {
			cacheDocs = append(cacheDocs, BM25Document{
				URI:      r.URI,
				Abstract: r.Abstract,
				Overview: r.Overview,
				Level:    r.Level,
			})
		}
	}
	if c.fallback != nil && len(cacheDocs) > 0 {
		c.fallback.UpsertBatch(cacheDocs)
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
	page, err := doSDKCall(c, ctx, "ls_page", cleanURI, c.readTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (*ovsdk.ListPage, error) {
		return sdk.ListPage(opCtx, cleanURI, &ovsdk.ListOptions{
			Offset:    opts.Offset,
			Limit:     opts.Limit,
			NodeLimit: opts.NodeLimit,
			Recursive: opts.Recursive,
			Tags:      opts.Tags,
		})
	})
	if err != nil {
		return nil, err
	}
	if page == nil {
		return &TreePage{}, nil
	}
	return &TreePage{Entries: decodeTreeEntries(page.Result), HasMore: page.HasMore}, nil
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
	page, err := doSDKCall(c, ctx, "tree_page", cleanURI, c.readTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (*ovsdk.TreePage, error) {
		return sdk.TreePage(opCtx, cleanURI, &ovsdk.TreeOptions{
			Offset:          opts.Offset,
			Limit:           opts.Limit,
			NodeLimit:       opts.NodeLimit,
			LevelLimit:      opts.LevelLimit,
			DirectoriesOnly: opts.DirectoriesOnly,
			Tags:            opts.Tags,
		})
	})
	if err != nil {
		return nil, err
	}
	if page == nil {
		return &TreePage{}, nil
	}
	entries := make([]TreeEntry, 0, len(page.Result))
	for _, m := range page.Result {
		entries = append(entries, mapToTreeEntry(m))
	}
	return &TreePage{Entries: entries, HasMore: page.HasMore}, nil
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
	raw, err := doSDKCall(c, ctx, "grep_multi", cleanURIs[0], c.readTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		return sdk.GrepMulti(opCtx, cleanURIs, pattern, &ovsdk.GrepOptions{
			CaseInsensitive: opts.CaseInsensitive,
			NodeLimit:       opts.NodeLimit,
			LevelLimit:      opts.LevelLimit,
			Tags:            opts.Tags,
		})
	})
	if err != nil {
		return nil, err
	}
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
	raw, err := doSDKCall(c, ctx, "glob_multi", cleanURIs[0], c.readTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		return sdk.GlobMulti(opCtx, pattern, cleanURIs, &ovsdk.GlobOptions{
			NodeLimit: opts.NodeLimit,
			Tags:      opts.Tags,
		})
	})
	if err != nil {
		return nil, err
	}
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
