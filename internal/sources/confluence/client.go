// Package confluence реализует REST-клиент Confluence Data Center
// (внутренний URL, PAT или Basic auth, пользовательский CA PEM) с преобразованием HTML в Markdown.
package confluence

import (
	"context"
	"crypto/tls"
	"crypto/x509"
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
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// Config задает конфигурацию источника Confluence Data Center.
type Config struct {
	BaseURL   string   `json:"base_url"`
	AuthMode  string   `json:"auth_mode"` // "pat" (по умолчанию) | "basic"
	PAT       string   `json:"pat,omitempty"`
	Username  string   `json:"username,omitempty"`
	Password  string   `json:"password,omitempty"`
	CAPEMPath string   `json:"ca_pem_path,omitempty"`
	SpaceKeys []string `json:"space_keys,omitempty"`
	PageIDs   []string `json:"page_ids,omitempty"`
	MaxPages  int      `json:"max_pages,omitempty"`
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
	cfg  Config
	http *http.Client
}

// NewClient инициализирует клиент Confluence DC с опциональным корпоративным набором CA-сертификатов.
func NewClient(cfg Config) (*Client, error) {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return nil, errors.New("confluence base_url is required")
	}
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")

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

	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: 30 * time.Second, Transport: transport},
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
}

// FetchPage загружает одну страницу Confluence Data Center с отрендеренным body.view.
func (c *Client) FetchPage(ctx context.Context, pageID string) (*Page, error) {
	u := fmt.Sprintf("%s/rest/api/content/%s?expand=body.view,body.storage,version,space", c.cfg.BaseURL, url.PathEscape(pageID))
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

// FetchSpacePages возвращает список страниц в пространстве Confluence Data Center.
func (c *Client) FetchSpacePages(ctx context.Context, spaceKey string, limit int) ([]Page, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	u := fmt.Sprintf("%s/rest/api/content?spaceKey=%s&type=page&limit=%d&expand=body.view,body.storage,version,space",
		c.cfg.BaseURL, url.QueryEscape(spaceKey), limit)
	raw, err := c.doGet(ctx, u)
	if err != nil {
		return nil, err
	}
	var list dcListResponse
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("decode confluence space %s: %w", spaceKey, err)
	}
	pages := make([]Page, 0, len(list.Results))
	for _, item := range list.Results {
		pages = append(pages, *c.toPage(item))
	}
	return pages, nil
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
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("confluence DC HTTP %d", resp.StatusCode)
	}
	return body, nil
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
	for _, pid := range cfg.PageIDs {
		p, err := client.FetchPage(ctx, pid)
		if err != nil {
			_ = repo.RecordSourceSyncResult(ctx, sourceID, err.Error())
			return nil, err
		}
		pages = append(pages, *p)
	}
	for _, spaceKey := range cfg.SpaceKeys {
		spPages, err := client.FetchSpacePages(ctx, spaceKey, cfg.MaxPages)
		if err != nil {
			_ = repo.RecordSourceSyncResult(ctx, sourceID, err.Error())
			return nil, err
		}
		pages = append(pages, spPages...)
	}

	summary := &SyncSummary{}
	var syncedEntries []openviking.DirectoryEntry
	type pendingPub struct {
		intentID string
		res      openviking.BatchResource
	}
	var pendingPubs []pendingPub
	var publishedAny bool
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
			pendingPubs = append(pendingPubs, pendingPub{
				intentID: res.Intent.ID,
				res: openviking.BatchResource{
					URI:      vikingURI,
					Title:    cleanTitle,
					Markdown: sanitized,
					Meta:     prov,
				},
			})
		}
	}

	if ov != nil && len(pendingPubs) > 0 {
		if batchPub, ok := ov.(openviking.BatchPublisher); ok {
			items := make([]openviking.BatchResource, 0, len(pendingPubs))
			for _, pp := range pendingPubs {
				items = append(items, pp.res)
			}
			if err := batchPub.BatchPutResources(ctx, "viking://resources", items); err != nil {
				for _, pp := range pendingPubs {
					_ = repo.MarkPublicationIntentResult(ctx, pp.intentID, store.PublicationDegraded, "remote publication failed (outcome unknown)")
				}
				_ = repo.RecordSourceSyncResult(ctx, sourceID, "remote publication failed")
				return nil, fmt.Errorf("publish confluence page to openviking: %w", err)
			}
			for _, pp := range pendingPubs {
				_ = repo.MarkPublicationIntentResult(ctx, pp.intentID, store.PublicationConfirmed, "")
			}
			publishedAny = true
		} else {
			for _, pp := range pendingPubs {
				if err := ov.PutResource(ctx, pp.res.URI, pp.res.Title, pp.res.Markdown, pp.res.Meta); err != nil {
					_ = repo.MarkPublicationIntentResult(ctx, pp.intentID, store.PublicationDegraded, "remote publication failed (outcome unknown)")
					_ = repo.RecordSourceSyncResult(ctx, sourceID, "remote publication failed")
					return nil, fmt.Errorf("publish confluence page to openviking: %w", err)
				}
				_ = repo.MarkPublicationIntentResult(ctx, pp.intentID, store.PublicationConfirmed, "")
				publishedAny = true
			}
		}
	}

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
