package owa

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
	"strings"
	"time"

	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
)

const (
	defaultOWAMaxItems = 20
	hardOWAMaxItems    = 50
	maxOWABodyBytes    = 8 << 20
)

// ServerConfig configures server-side read-only OWA trigger ingestion in ctx-serve.
type ServerConfig struct {
	BaseURL   string `json:"-"`
	Token     string `json:"-"`
	Username  string `json:"-"`
	Password  string `json:"-"`
	CAPEMPath string `json:"-"`
}

// ServerTrigger defines explicit read-only fetch parameters (no full mailbox dump).
type ServerTrigger struct {
	TargetIDs []string
	Since     *time.Time
	MaxItems  int
}

// IngestItem is a normalized read-only OWA message ready for security scanning and proposal creation.
type IngestItem struct {
	ExternalKey string
	MessageID   string
	ThreadID    string
	Subject     string
	From        string
	ReceivedAt  time.Time
	Markdown    string
}

type serverMessagePayload struct {
	ID         string `json:"id"`
	ThreadID   string `json:"thread_id"`
	Subject    string `json:"subject"`
	From       string `json:"from"`
	ReceivedAt string `json:"received_at"`
	BodyHTML   string `json:"body_html"`
	BodyText   string `json:"body_text"`
}

// ServerTriggerIngest fetches only explicitly targeted OWA messages in read-only mode
// over pure Go net/http (TLS 1.2+, optional custom CA) and converts HTML bodies to Markdown.
func ServerTriggerIngest(ctx context.Context, cfg ServerConfig, trigger ServerTrigger) ([]IngestItem, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		return nil, errors.New("owa server base_url is required")
	}
	if len(trigger.TargetIDs) == 0 && trigger.Since == nil {
		return nil, errors.New("owa trigger requires target_ids or since")
	}

	limit := trigger.MaxItems
	if limit <= 0 {
		limit = defaultOWAMaxItems
	}
	if limit > hardOWAMaxItems {
		limit = hardOWAMaxItems
	}

	client, err := newServerHTTPClient(cfg.CAPEMPath)
	if err != nil {
		return nil, err
	}

	var rawItems []serverMessagePayload
	if len(trigger.TargetIDs) > 0 {
		for _, id := range trigger.TargetIDs {
			if len(rawItems) >= limit {
				break
			}
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			u := fmt.Sprintf("%s/api/v1/messages/%s", baseURL, url.PathEscape(id))
			body, err := doServerGet(ctx, client, cfg, u)
			if err != nil {
				return nil, err
			}
			var msg serverMessagePayload
			if err := json.Unmarshal(body, &msg); err != nil {
				return nil, fmt.Errorf("decode owa message %s: %w", id, err)
			}
			if msg.ID == "" {
				msg.ID = id
			}
			rawItems = append(rawItems, msg)
		}
	} else {
		q := url.Values{}
		q.Set("since", trigger.Since.UTC().Format(time.RFC3339))
		q.Set("limit", fmt.Sprintf("%d", limit))
		u := fmt.Sprintf("%s/api/v1/messages?%s", baseURL, q.Encode())
		body, err := doServerGet(ctx, client, cfg, u)
		if err != nil {
			return nil, err
		}
		var list struct {
			Items []serverMessagePayload `json:"items"`
		}
		if err := json.Unmarshal(body, &list); err != nil {
			return nil, fmt.Errorf("decode owa messages: %w", err)
		}
		if len(list.Items) > limit {
			list.Items = list.Items[:limit]
		}
		rawItems = append(rawItems, list.Items...)
	}

	out := make([]IngestItem, 0, len(rawItems))
	for _, m := range rawItems {
		mdBody := strings.TrimSpace(m.BodyText)
		if strings.TrimSpace(m.BodyHTML) != "" {
			if converted, convErr := htmltomarkdown.ConvertString(m.BodyHTML); convErr == nil {
				mdBody = strings.TrimSpace(converted)
			}
		}
		recAt, _ := time.Parse(time.RFC3339, strings.TrimSpace(m.ReceivedAt))
		if recAt.IsZero() {
			recAt = time.Now().UTC()
		}
		subject := strings.TrimSpace(m.Subject)
		if subject == "" {
			subject = "(no subject)"
		}
		fullMD := fmt.Sprintf("# %s\n\n- Source: OWA\n- Message ID: %s\n- From: %s\n- Received: %s\n\n%s\n",
			subject, m.ID, strings.TrimSpace(m.From), recAt.UTC().Format(time.RFC3339), mdBody)
		out = append(out, IngestItem{
			ExternalKey: fmt.Sprintf("owa:%s", m.ID),
			MessageID:   m.ID,
			ThreadID:    m.ThreadID,
			Subject:     subject,
			From:        strings.TrimSpace(m.From),
			ReceivedAt:  recAt.UTC(),
			Markdown:    fullMD,
		})
	}
	return out, nil
}

func newServerHTTPClient(caPEMPath string) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if strings.TrimSpace(caPEMPath) != "" {
		pemBytes, err := os.ReadFile(caPEMPath)
		if err != nil {
			return nil, fmt.Errorf("read custom CA %q: %w", caPEMPath, err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, fmt.Errorf("no valid certificates in %q", caPEMPath)
		}
		tlsCfg.RootCAs = pool
	}
	transport.TLSClientConfig = tlsCfg
	return &http.Client{Timeout: 20 * time.Second, Transport: transport}, nil
}

func doServerGet(ctx context.Context, client *http.Client, cfg ServerConfig, targetURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if strings.TrimSpace(cfg.Token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.Token))
	} else if strings.TrimSpace(cfg.Username) != "" {
		req.SetBasicAuth(cfg.Username, cfg.Password)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOWABodyBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("owa server HTTP %d", resp.StatusCode)
	}
	return body, nil
}
