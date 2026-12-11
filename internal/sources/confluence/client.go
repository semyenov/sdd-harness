// Package confluence реализует REST-клиент Confluence Data Center
// (внутренний URL, PAT или Basic auth, пользовательский CA PEM) с преобразованием HTML в Markdown.
package confluence

import (
	"context"
	cryptorand "crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/sources"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	defaultPageSize         = 50
	maxPageSize             = 200
	defaultMaxRetries       = 3
	defaultRetryBaseBackoff = 200 * time.Millisecond
	defaultRetryMaxBackoff  = 5 * time.Second
	maxPaginationRequests   = 1000
	defaultExpandQuery      = "body.view,body.storage,version,space"
)

// Config задает конфигурацию источника Confluence Data Center.
type Config struct {
	BaseURL            string   `json:"base_url"`
	AuthMode           string   `json:"auth_mode"` // "pat" (по умолчанию) | "basic"
	PAT                string   `json:"pat,omitempty"`
	Username           string   `json:"username,omitempty"`
	Password           string   `json:"password,omitempty"`
	CAPEMPath          string   `json:"ca_pem_path,omitempty"`
	SpaceKeys          []string `json:"space_keys,omitempty"`
	PageIDs            []string `json:"page_ids,omitempty"`
	MaxPages           int      `json:"max_pages,omitempty"`
	PageSize           int      `json:"page_size,omitempty"`
	MaxRetries         int      `json:"max_retries,omitempty"`
	RetryBaseBackoffMS int      `json:"retry_base_backoff_ms,omitempty"`
	RetryMaxBackoffMS  int      `json:"retry_max_backoff_ms,omitempty"`
}

// Page представляет загруженную страницу Confluence Data Center.
type Page struct {
	ID      string
	Space   string
	Title   string
	Version int
	WebURL  string
	HTML    string
}

// Client загружает страницы Confluence Data Center через REST API v1 (/rest/api/content).
type Client struct {
	cfg              Config
	baseURL          *url.URL
	http             *http.Client
	pageSize         int
	maxRetries       int
	retryBaseBackoff time.Duration
	retryMaxBackoff  time.Duration
}

// NewClient инициализирует клиент Confluence DC с опциональным корпоративным набором CA-сертификатов.
func NewClient(cfg Config) (*Client, error) {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return nil, errors.New("confluence base_url is required")
	}
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	parsedBase, err := url.Parse(cfg.BaseURL)
	if err != nil || parsedBase.Scheme == "" || parsedBase.Host == "" {
		return nil, errors.New("confluence base_url must be a valid URL with scheme and host")
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.CAPEMPath != "" {
		pemBytes, err := os.ReadFile(cfg.CAPEMPath)
		if err != nil {
			return nil, fmt.Errorf("read custom CA %q: %w", cfg.CAPEMPath, err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, fmt.Errorf("no valid certificates found in %q", cfg.CAPEMPath)
		}
		transport.TLSClientConfig = &tls.Config{
			MinVersion: tls.VersionTLS12,
			RootCAs:    pool,
		}
	}

	pageSize := cfg.PageSize
	if pageSize <= 0 {
		pageSize = defaultPageSize
	} else if pageSize > maxPageSize {
		pageSize = maxPageSize
	}

	maxRetries := defaultMaxRetries
	if cfg.MaxRetries < 0 {
		maxRetries = 0
	} else if cfg.MaxRetries > 0 {
		maxRetries = cfg.MaxRetries
	}

	retryBase := defaultRetryBaseBackoff
	if cfg.RetryBaseBackoffMS > 0 {
		retryBase = time.Duration(cfg.RetryBaseBackoffMS) * time.Millisecond
	}
	retryMax := defaultRetryMaxBackoff
	if cfg.RetryMaxBackoffMS > 0 {
		retryMax = time.Duration(cfg.RetryMaxBackoffMS) * time.Millisecond
	}
	if retryMax < retryBase {
		retryMax = retryBase
	}

	return &Client{
		cfg:              cfg,
		baseURL:          parsedBase,
		http:             &http.Client{Timeout: 30 * time.Second, Transport: transport},
		pageSize:         pageSize,
		maxRetries:       maxRetries,
		retryBaseBackoff: retryBase,
		retryMaxBackoff:  retryMax,
	}, nil
}

type dcPageResponse struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Space struct {
		Key string `json:"key"`
	} `json:"space"`
	Version struct {
		Number int `json:"number"`
	} `json:"version"`
	Body struct {
		View struct {
			Value string `json:"value"`
		} `json:"view"`
		Storage struct {
			Value string `json:"value"`
		} `json:"storage"`
	} `json:"body"`
	Links struct {
		WebUI string `json:"webui"`
	} `json:"_links"`
}

type dcListResponse struct {
	Results []dcPageResponse `json:"results"`
	Start   int              `json:"start"`
	Limit   int              `json:"limit"`
	Size    int              `json:"size"`
	Links   struct {
		Next string `json:"next"`
	} `json:"_links"`
}

// FetchPage загружает одну страницу Confluence Data Center с отрендеренным body.view.
func (c *Client) FetchPage(ctx context.Context, pageID string) (*Page, error) {
	u := fmt.Sprintf("%s/rest/api/content/%s?expand=%s", c.cfg.BaseURL, url.PathEscape(pageID), defaultExpandQuery)
	raw, err := c.doGet(ctx, u)
	if err != nil {
		return nil, err
	}
	var item dcPageResponse
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, fmt.Errorf("decode confluence page %s: %w", pageID, err)
	}
	return c.toPage(item), nil
}

// FetchSpacePages возвращает список страниц в пространстве Confluence Data Center
// с пагинацией по _links.next, ограничением maxPages и дедупликацией Page.ID.
func (c *Client) FetchSpacePages(ctx context.Context, spaceKey string, maxPages int) ([]Page, error) {
	reqLimit := c.pageSize
	if reqLimit <= 0 {
		reqLimit = defaultPageSize
	}
	if maxPages > 0 && maxPages < reqLimit {
		reqLimit = maxPages
	}
	nextURL := fmt.Sprintf("%s/rest/api/content?spaceKey=%s&type=page&start=0&limit=%d&expand=%s",
		c.cfg.BaseURL, url.QueryEscape(spaceKey), reqLimit, defaultExpandQuery)

	seenURLs := make(map[string]struct{})
	seenPageIDs := make(map[string]struct{})
	var pages []Page

	for reqCount := 0; ; reqCount++ {
		if reqCount >= maxPaginationRequests {
			return nil, errors.New("confluence pagination limit exceeded")
		}
		urlKey := canonicalURLKey(nextURL)
		if _, dup := seenURLs[urlKey]; dup {
			return nil, errors.New("confluence pagination loop detected")
		}
		seenURLs[urlKey] = struct{}{}

		raw, err := c.doGet(ctx, nextURL)
		if err != nil {
			return nil, err
		}
		var list dcListResponse
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, fmt.Errorf("decode confluence space %s: %w", spaceKey, err)
		}
		if len(list.Results) == 0 {
			break
		}
		for _, item := range list.Results {
			p := *c.toPage(item)
			if p.ID != "" {
				if _, exists := seenPageIDs[p.ID]; exists {
					continue
				}
				seenPageIDs[p.ID] = struct{}{}
			}
			pages = append(pages, p)
			if maxPages > 0 && len(pages) >= maxPages {
				return pages[:maxPages], nil
			}
		}

		nextLink := strings.TrimSpace(list.Links.Next)
		if nextLink == "" {
			break
		}
		resolved, err := resolveNextURL(c.baseURL, nextLink)
		if err != nil {
			return nil, err
		}
		nextURL = resolved
	}
	return pages, nil
}

func resolveNextURL(base *url.URL, nextLink string) (string, error) {
	if base == nil {
		return "", errors.New("confluence base_url is not configured")
	}
	ref, err := url.Parse(strings.TrimSpace(nextLink))
	if err != nil {
		return "", fmt.Errorf("parse confluence pagination next link: %w", err)
	}
	if ref.Scheme != "" || ref.Host != "" {
		if !strings.EqualFold(ref.Scheme, base.Scheme) || !strings.EqualFold(ref.Host, base.Host) {
			return "", errors.New("confluence pagination next link points to untrusted host")
		}
	}

	var resolved *url.URL
	switch {
	case ref.Scheme != "" || ref.Host != "":
		resolved = ref
	case strings.HasPrefix(ref.Path, "/"):
		refCopy := *ref
		basePath := strings.TrimRight(base.Path, "/")
		if basePath != "" && refCopy.Path != basePath && !strings.HasPrefix(refCopy.Path, basePath+"/") {
			refCopy.Path = basePath + refCopy.Path
		}
		resolved = base.ResolveReference(&refCopy)
	default:
		baseWithSlash := *base
		if !strings.HasSuffix(baseWithSlash.Path, "/") {
			baseWithSlash.Path += "/"
		}
		resolved = baseWithSlash.ResolveReference(ref)
	}

	if !strings.EqualFold(resolved.Scheme, base.Scheme) || !strings.EqualFold(resolved.Host, base.Host) {
		return "", errors.New("confluence pagination next link points to untrusted host")
	}
	q := resolved.Query()
	if strings.TrimSpace(q.Get("expand")) == "" {
		q.Set("expand", defaultExpandQuery)
		resolved.RawQuery = q.Encode()
	}
	return resolved.String(), nil
}

func canonicalURLKey(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.RawQuery = u.Query().Encode()
	u.Fragment = ""
	return u.String()
}

func (c *Client) toPage(item dcPageResponse) *Page {
	html := item.Body.View.Value
	if strings.TrimSpace(html) == "" {
		html = item.Body.Storage.Value
	}
	webURL := item.Links.WebUI
	if webURL != "" && strings.HasPrefix(webURL, "/") {
		webURL = c.cfg.BaseURL + webURL
	}
	return &Page{
		ID:      item.ID,
		Space:   item.Space.Key,
		Title:   item.Title,
		Version: item.Version.Number,
		WebURL:  webURL,
		HTML:    html,
	}
}

func (c *Client) doGet(ctx context.Context, targetURL string) ([]byte, error) {
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		switch strings.ToLower(c.cfg.AuthMode) {
		case "basic":
			req.SetBasicAuth(c.cfg.Username, c.cfg.Password)
		default:
			if c.cfg.PAT != "" {
				req.Header.Set("Authorization", "Bearer "+c.cfg.PAT)
			}
		}

		resp, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode < 400 {
			return body, nil
		}
		if isRetryableStatus(resp.StatusCode) && attempt < c.maxRetries {
			delay := c.retryDelay(resp.Header.Get("Retry-After"), attempt, time.Now())
			if err := waitBackoff(ctx, delay); err != nil {
				return nil, err
			}
			continue
		}
		return nil, fmt.Errorf("confluence DC HTTP %d", resp.StatusCode)
	}
}

func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || code == http.StatusServiceUnavailable
}

func (c *Client) retryDelay(retryAfterHeader string, attempt int, now time.Time) time.Duration {
	if d, ok := parseRetryAfter(retryAfterHeader, now); ok {
		if d < 0 {
			return 0
		}
		if d > c.retryMaxBackoff {
			return c.retryMaxBackoff
		}
		return d
	}
	delay := c.retryBaseBackoff
	for range attempt {
		if delay >= c.retryMaxBackoff/2 {
			delay = c.retryMaxBackoff
			break
		}
		delay *= 2
	}
	if delay > c.retryMaxBackoff {
		delay = c.retryMaxBackoff
	}
	// Ограниченный джиттер в диапазоне [0.5, 1.0] от вычисленной задержки.
	jitterFactor := cryptoJitterFactor()
	return time.Duration(float64(delay) * jitterFactor)
}

// cryptoJitterFactor возвращает криптостойкий множитель джиттера в диапазоне [0.5, 1.0].
func cryptoJitterFactor() float64 {
	var buf [8]byte
	if _, err := cryptorand.Read(buf[:]); err != nil {
		return 0.75
	}
	u := binary.BigEndian.Uint64(buf[:]) >> 11
	return 0.5 + (float64(u)/(1<<53))*0.5
}

func parseRetryAfter(header string, now time.Time) (time.Duration, bool) {
	val := strings.TrimSpace(header)
	if val == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(val); err == nil {
		if secs <= 0 {
			return 0, true
		}
		return time.Duration(secs) * time.Second, true
	}
	if ts, err := http.ParseTime(val); err == nil {
		d := ts.Sub(now)
		if d <= 0 {
			return 0, true
		}
		return d, true
	}
	return 0, false
}

func waitBackoff(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// ConvertHTMLToMarkdown преобразует HTML из body.view Confluence в чистый GFM Markdown.
func ConvertHTMLToMarkdown(html string) (string, error) {
	md, err := htmltomarkdown.ConvertString(html)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(md) + "\n", nil
}

// SyncSummary сообщает о страницах, синхронизированных за один проход Confluence DC.
type SyncSummary struct {
	SyncedPages        int
	BlockedSecret      int
	OwnershipConflicts int
}

// Sync загружает настроенные страницы Confluence Data Center, преобразует HTML в Markdown,
// выполняет fail-closed обнаружение секретов и маскирование PII, сохраняет данные в Postgres,
// публикует в OpenViking и сохраняет предыдущие снимки при временных сбоях.
func Sync(
	ctx context.Context,
	repo store.Repository,
	ov openviking.Publisher,
	scanner *security.Scanner,
	sourceID string,
	cfg Config,
) (*SyncSummary, error) {
	client, err := NewClient(cfg)
	if err != nil {
		_ = repo.RecordSourceSyncResult(ctx, sourceID, err.Error())
		return nil, err
	}

	var pages []Page
	seenPageIDs := make(map[string]struct{})
	appendPage := func(p Page) {
		if p.ID != "" {
			if _, dup := seenPageIDs[p.ID]; dup {
				return
			}
			seenPageIDs[p.ID] = struct{}{}
		}
		pages = append(pages, p)
	}
	for _, pid := range cfg.PageIDs {
		p, err := client.FetchPage(ctx, pid)
		if err != nil {
			_ = repo.RecordSourceSyncResult(ctx, sourceID, err.Error())
			return nil, err
		}
		appendPage(*p)
	}
	for _, spaceKey := range cfg.SpaceKeys {
		spPages, err := client.FetchSpacePages(ctx, spaceKey, cfg.MaxPages)
		if err != nil {
			_ = repo.RecordSourceSyncResult(ctx, sourceID, err.Error())
			return nil, err
		}
		for _, p := range spPages {
			appendPage(p)
		}
	}

	summary := &SyncSummary{}
	var syncedEntries []openviking.DirectoryEntry
	var pendingPubs []sources.PendingPublication
	for _, p := range pages {
		md, err := ConvertHTMLToMarkdown(p.HTML)
		if err != nil {
			continue
		}
		if scanner == nil {
			summary.BlockedSecret++
			_ = repo.RecordSourceSyncResult(ctx, sourceID, "secret scanner unavailable")
			return summary, errors.New("secret scanner unavailable")
		}
		cleanTitle, titleFindings := scanner.SanitizeForIngestion(p.Title)
		if len(titleFindings) > 0 {
			summary.BlockedSecret++
			_ = repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
				OccurredAt: time.Now().UTC(),
				ActorID:    "system:confluence-sync",
				AgentKind:  "sync",
				SessionID:  sourceID,
				Phase:      contracts.PhaseSpec,
				HookEvent:  "source.ingest",
				Decision:   "deny",
				Reason:     fmt.Sprintf("secret blocked (%s)", titleFindings[0].RuleID),
				FilePath:   fmt.Sprintf("confluence:%s:%s", p.Space, p.ID),
			}})
			continue
		}
		cleanTitle = security.RedactPII(cleanTitle)
		fullMD := fmt.Sprintf("# %s\n\n%s", cleanTitle, md)
		sanitized, findings := scanner.SanitizeForIngestion(fullMD)
		if len(findings) > 0 {
			summary.BlockedSecret++
			_ = repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
				OccurredAt: time.Now().UTC(),
				ActorID:    "system:confluence-sync",
				AgentKind:  "sync",
				SessionID:  sourceID,
				Phase:      contracts.PhaseSpec,
				HookEvent:  "source.ingest",
				Decision:   "deny",
				Reason:     fmt.Sprintf("secret blocked (%s)", findings[0].RuleID),
				FilePath:   fmt.Sprintf("confluence:%s:%s", p.Space, p.ID),
			}})
			continue
		}

		space := p.Space
		if space == "" {
			space = "DEFAULT"
		}
		vikingURI := fmt.Sprintf("viking://resources/confluence/%s/%s.md", space, p.ID)
		prov := map[string]any{
			"kind":    "confluence_dc",
			"space":   space,
			"page_id": p.ID,
			"version": p.Version,
			"url":     p.WebURL,
		}
		matInput := store.UpsertMaterialInput{
			SourceID:      sourceID,
			ExternalKey:   fmt.Sprintf("confluence:%s:%s", space, p.ID),
			Zone:          contracts.ZoneConfirmed,
			VikingURI:     vikingURI,
			Title:         cleanTitle,
			BodyText:      sanitized,
			Provenance:    prov,
			SourceVersion: strconv.Itoa(p.Version),
			TOC:           security.ExtractMarkdownTOC(sanitized),
		}
		sha := store.HashBytes([]byte(sanitized))
		tKey := fmt.Sprintf("confluence:%s:%s:%s", sourceID, matInput.ExternalKey, sha)
		res, err := repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
			TransitionKey: tKey,
			Material:      matInput,
			EventKind:     contracts.EventContextUpdated,
			EventSummary:  fmt.Sprintf("Confluence page %s (v%d) updated", cleanTitle, p.Version),
			EventPayload: map[string]any{
				"page_id":    p.ID,
				"version":    p.Version,
				"viking_uri": vikingURI,
			},
		})
		if err != nil {
			if errors.Is(err, store.ErrOwnershipConflict) {
				summary.OwnershipConflicts++
				continue
			}
			_ = repo.RecordSourceSyncResult(ctx, sourceID, "source version commit failed")
			return nil, err
		}
		summary.SyncedPages++
		syncedEntries = append(syncedEntries, openviking.DirectoryEntry{
			URI:           vikingURI,
			Title:         cleanTitle,
			Zone:          string(contracts.ZoneConfirmed),
			SourceVersion: fmt.Sprintf("v%d", p.Version),
		})
		if ov != nil && res.Intent != nil && (res.Intent.Status == store.PublicationPending || res.Intent.Status == store.PublicationDegraded) {
			pendingPubs = append(pendingPubs, sources.PendingPublication{
				IntentID: res.Intent.ID,
				Resource: openviking.BatchResource{
					URI:      vikingURI,
					Title:    cleanTitle,
					Markdown: sanitized,
					Meta:     prov,
				},
			})
		}
	}

	pubRes, err := sources.PublishPendingIntents(ctx, repo, ov, pendingPubs)
	if err != nil {
		_ = repo.RecordSourceSyncResult(ctx, sourceID, "remote publication failed")
		return nil, fmt.Errorf("publish confluence page to openviking: %w", err)
	}
	publishedAny := pubRes.PublishedCount > 0

	if ov != nil && publishedAny && len(syncedEntries) > 0 {
		_ = openviking.PublishDirectoryOverviews(ctx, ov, syncedEntries)
		if waiter, ok := ov.(openviking.SyncWaiter); ok {
			waitCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			_, _ = waiter.WaitProcessed(waitCtx)
			cancel()
		}
	}
	_ = repo.RecordSourceSyncResult(ctx, sourceID, "")
	return summary, nil
}
