package achat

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
)

const (
	defaultAChatMaxMessages = 50
	hardAChatMaxMessages    = 100
	maxAChatBodyBytes       = 8 << 20
)

// ServerConfig configures server-side read-only A-Chat trigger ingestion in ctx-serve.
type ServerConfig struct {
	BaseURL   string `json:"-"`
	BotToken  string `json:"-"`
	CAPEMPath string `json:"-"`
}

// ServerTrigger defines explicit read-only chat/thread fetch parameters.
type ServerTrigger struct {
	TargetIDs []string // chat_id or chat_id:thread_id
	Since     *time.Time
	MaxItems  int
}

// IngestItem is a normalized read-only A-Chat message or thread item ready for security scanning.
type IngestItem struct {
	ExternalKey string
	ChatID      string
	ThreadID    string
	MessageID   string
	Sender      string
	SentAt      time.Time
	Title       string
	Markdown    string
}

type serverMessagePayload struct {
	ID       string `json:"id"`
	ChatID   string `json:"chat_id"`
	ThreadID string `json:"thread_id"`
	Sender   string `json:"sender"`
	SentAt   string `json:"sent_at"`
	Body     string `json:"body"`
}

// ServerTriggerIngest fetches only explicitly targeted A-Chat chats/threads in read-only mode
// over pure Go net/http (TLS 1.2+, optional custom CA).
func ServerTriggerIngest(ctx context.Context, cfg ServerConfig, trigger ServerTrigger) ([]IngestItem, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		return nil, errors.New("achat server base_url is required")
	}
	if len(trigger.TargetIDs) == 0 {
		return nil, errors.New("achat trigger requires target_ids")
	}

	limit := trigger.MaxItems
	if limit <= 0 {
		limit = defaultAChatMaxMessages
	}
	if limit > hardAChatMaxMessages {
		limit = hardAChatMaxMessages
	}

	client, err := newServerHTTPClient(cfg.CAPEMPath)
	if err != nil {
		return nil, err
	}

	var out []IngestItem
	for _, target := range trigger.TargetIDs {
		if len(out) >= limit {
			break
		}
		target = strings.TrimSpace(target)
		if target == "" {
			continue
		}
		chatID, threadID, _ := strings.Cut(target, ":")
		q := url.Values{}
		q.Set("limit", strconv.Itoa(limit-len(out)))
		if threadID != "" {
			q.Set("thread_id", threadID)
		}
		if trigger.Since != nil {
			q.Set("since", trigger.Since.UTC().Format(time.RFC3339))
		}
		u := fmt.Sprintf("%s/api/v1/chats/%s/messages?%s", baseURL, url.PathEscape(chatID), q.Encode())
		body, err := doServerGet(ctx, client, cfg, u)
		if err != nil {
			return nil, err
		}
		var resp struct {
			Messages []serverMessagePayload `json:"messages"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			return nil, fmt.Errorf("decode achat messages for %s: %w", target, err)
		}
		for _, m := range resp.Messages {
			if len(out) >= limit {
				break
			}
			cid := m.ChatID
			if cid == "" {
				cid = chatID
			}
			tid := m.ThreadID
			if tid == "" {
				tid = threadID
			}
			mid := m.ID
			if mid == "" {
				mid = fmt.Sprintf("msg-%d", len(out)+1)
			}
			sentAt, _ := time.Parse(time.RFC3339, strings.TrimSpace(m.SentAt))
			if sentAt.IsZero() {
				sentAt = time.Now().UTC()
			}
			title := fmt.Sprintf("A-Chat %s (%s)", cid, mid)
			if tid != "" {
				title = fmt.Sprintf("A-Chat %s / thread %s (%s)", cid, tid, mid)
			}
			extKey := fmt.Sprintf("achat:%s:%s", cid, mid)
			if tid != "" {
				extKey = fmt.Sprintf("achat:%s:%s:%s", cid, tid, mid)
			}
			md := fmt.Sprintf("# %s\n\n- Source: A-Chat\n- Chat ID: %s\n- Sender: %s\n- Sent: %s\n\n%s\n",
				title, cid, strings.TrimSpace(m.Sender), sentAt.UTC().Format(time.RFC3339), strings.TrimSpace(m.Body))
			out = append(out, IngestItem{
				ExternalKey: extKey,
				ChatID:      cid,
				ThreadID:    tid,
				MessageID:   mid,
				Sender:      strings.TrimSpace(m.Sender),
				SentAt:      sentAt.UTC(),
				Title:       title,
				Markdown:    md,
			})
		}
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
	if strings.TrimSpace(cfg.BotToken) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.BotToken))
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAChatBodyBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("achat server HTTP %d", resp.StatusCode)
	}
	return body, nil
}
