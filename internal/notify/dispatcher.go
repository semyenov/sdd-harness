// Package notify implements outbound L1-L3 notification delivery for A-Chat and Exchange OWA
// on pure Go with compact payloads (no raw dumps) and fail-closed secret scanning.
package notify

import (
	"bytes"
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
	"sync"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	maxSummaryRunes = 500
	maxRespBytes    = 1 << 20
)

// ErrSecretBlocked is returned when fail-closed scanning blocks an outbound notification.
var ErrSecretBlocked = errors.New("outbound notification blocked by secret scanner")

// ErrInvalidWebURL is returned when an outbound notification carries an unsafe or malformed WebURL.
var ErrInvalidWebURL = errors.New("outbound notification blocked: invalid web_url")

// ChannelNotifier sends a sanitized compact notification payload to one external channel.
type ChannelNotifier interface {
	Channel() contracts.ConnectorKind
	Send(ctx context.Context, payload OutboundPayload) error
}

// OutboundPayload is a sanitized, compact, dump-free notification card.
type OutboundPayload struct {
	GateLevel string `json:"gate_level"`
	EntityID  string `json:"entity_id"`
	Title     string `json:"title"`
	Summary   string `json:"summary"`
	WebURL    string `json:"web_url"`
	Digest    bool   `json:"digest,omitempty"`
}

// AChatConfig configures outbound A-Chat notifications (secrets are never JSON-serialized).
type AChatConfig struct {
	WebhookURL string `json:"-"`
	BotToken   string `json:"-"`
	ChatID     string `json:"-"`
	CAPEMPath  string `json:"-"`
}

// AChatNotifier sends compact L1-L3 cards to A-Chat over pure Go net/http.
type AChatNotifier struct {
	cfg  AChatConfig
	http *http.Client
}

// NewAChatNotifier constructs an AChatNotifier with TLS 1.2+ and optional custom CA.
func NewAChatNotifier(cfg AChatConfig) (*AChatNotifier, error) {
	if strings.TrimSpace(cfg.WebhookURL) == "" {
		return nil, errors.New("achat webhook_url is required")
	}
	hc, err := newTLSHTTPClient(cfg.CAPEMPath)
	if err != nil {
		return nil, err
	}
	return &AChatNotifier{cfg: cfg, http: hc}, nil
}

func (n *AChatNotifier) Channel() contracts.ConnectorKind { return contracts.ConnectorKindAChat }

func (n *AChatNotifier) Send(ctx context.Context, payload OutboundPayload) error {
	body := map[string]any{
		"chat_id":    n.cfg.ChatID,
		"gate_level": payload.GateLevel,
		"entity_id":  payload.EntityID,
		"title":      payload.Title,
		"summary":    payload.Summary,
		"web_url":    payload.WebURL,
	}
	return postJSON(ctx, n.http, n.cfg.WebhookURL, n.cfg.BotToken, body)
}

// OWAConfig configures outbound OWA L3 approval and digest mail notifications.
type OWAConfig struct {
	EndpointURL string   `json:"-"`
	Token       string   `json:"-"`
	Recipients  []string `json:"-"`
	CAPEMPath   string   `json:"-"`
}

// OWANotifier sends formal L3 approval emails and periodic digests to Exchange OWA over pure Go net/http.
type OWANotifier struct {
	cfg  OWAConfig
	http *http.Client
}

// NewOWANotifier constructs an OWANotifier with TLS 1.2+ and optional custom CA.
func NewOWANotifier(cfg OWAConfig) (*OWANotifier, error) {
	if strings.TrimSpace(cfg.EndpointURL) == "" {
		return nil, errors.New("owa endpoint_url is required")
	}
	hc, err := newTLSHTTPClient(cfg.CAPEMPath)
	if err != nil {
		return nil, err
	}
	return &OWANotifier{cfg: cfg, http: hc}, nil
}

func (n *OWANotifier) Channel() contracts.ConnectorKind { return contracts.ConnectorKindOWA }

func (n *OWANotifier) Send(ctx context.Context, payload OutboundPayload) error {
	subject := fmt.Sprintf("[%s] %s", payload.GateLevel, payload.Title)
	if payload.Digest {
		subject = fmt.Sprintf("[%s Digest] %s", payload.GateLevel, payload.Title)
	}
	body := map[string]any{
		"to":         n.cfg.Recipients,
		"subject":    subject,
		"entity_id":  payload.EntityID,
		"gate_level": payload.GateLevel,
		"summary":    payload.Summary,
		"web_url":    payload.WebURL,
	}
	return postJSON(ctx, n.http, n.cfg.EndpointURL, n.cfg.Token, body)
}

// Dispatcher routes L1-L3 notifications to A-Chat and OWA with fail-closed secret scanning.
type Dispatcher struct {
	Scanner *security.Scanner
	Repo    store.Repository
	AChat   ChannelNotifier
	OWA     ChannelNotifier

	mu           sync.Mutex
	sentByKind   map[contracts.ConnectorKind]int
	blockedCount int
}

// Dispatch routes an event according to risk level:
// - L0: ignored (never sent to external channels)
// - L1, L2: A-Chat only
// - L3: A-Chat and OWA
func (d *Dispatcher) Dispatch(ctx context.Context, ev contracts.NotificationEvent) error {
	gate := strings.ToUpper(strings.TrimSpace(ev.GateLevel))
	if gate == "" || gate == "L0" {
		return nil
	}

	targets := d.targetsForGate(gate)
	if len(targets) == 0 {
		return nil
	}

	const redactedEntityID = "[REDACTED:ENTITY_ID]"
	block := func(auditEntityID, ruleID string) error {
		d.mu.Lock()
		d.blockedCount++
		d.mu.Unlock()
		d.recordAuditDeny(ctx, auditEntityID, fmt.Sprintf("secret blocked (%s)", ruleID))
		return fmt.Errorf("%w: %s", ErrSecretBlocked, ruleID)
	}

	safeEntityID, findings := d.Scanner.SanitizeForIngestion(strings.TrimSpace(ev.EntityID))
	if len(findings) > 0 {
		return block(redactedEntityID, findings[0].RuleID)
	}

	safeTitle, findings := d.Scanner.SanitizeForIngestion(strings.TrimSpace(ev.Title))
	if len(findings) > 0 {
		return block(safeEntityID, findings[0].RuleID)
	}

	safeSummary, findings := d.Scanner.SanitizeForIngestion(strings.TrimSpace(ev.Summary))
	if len(findings) > 0 {
		return block(safeEntityID, findings[0].RuleID)
	}
	safeSummary = truncateRunes(safeSummary, maxSummaryRunes)

	safeURL, findings := d.Scanner.SanitizeForIngestion(strings.TrimSpace(ev.WebURL))
	if len(findings) > 0 {
		return block(safeEntityID, findings[0].RuleID)
	}
	if safeURL != "" {
		if err := validateNotificationWebURL(safeURL); err != nil {
			d.mu.Lock()
			d.blockedCount++
			d.mu.Unlock()
			d.recordAuditDeny(ctx, safeEntityID, "invalid web_url blocked")
			return fmt.Errorf("%w: %w", ErrInvalidWebURL, err)
		}
	}

	payload := OutboundPayload{
		GateLevel: gate,
		EntityID:  safeEntityID,
		Title:     safeTitle,
		Summary:   safeSummary,
		WebURL:    safeURL,
		Digest:    ev.Digest,
	}

	var errs []error
	for _, ch := range targets {
		if err := ch.Send(ctx, payload); err != nil {
			errs = append(errs, fmt.Errorf("notify %s: %w", ch.Channel(), err))
			continue
		}
		d.mu.Lock()
		if d.sentByKind == nil {
			d.sentByKind = make(map[contracts.ConnectorKind]int)
		}
		d.sentByKind[ch.Channel()]++
		d.mu.Unlock()
		d.recordAuditAllow(ctx, ch.Channel(), payload.EntityID, gate)
	}
	return errors.Join(errs...)
}

// Stats returns safe counters for status reporting.
func (d *Dispatcher) Stats(kind contracts.ConnectorKind) (sent int, blocked int) {
	if d == nil {
		return 0, 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.sentByKind[kind], d.blockedCount
}

func (d *Dispatcher) targetsForGate(gate string) []ChannelNotifier {
	var out []ChannelNotifier
	switch gate {
	case "L1", "L2":
		if d.AChat != nil {
			out = append(out, d.AChat)
		}
	case "L3":
		if d.AChat != nil {
			out = append(out, d.AChat)
		}
		if d.OWA != nil {
			out = append(out, d.OWA)
		}
	}
	return out
}

func (d *Dispatcher) recordAuditDeny(ctx context.Context, entityID, reason string) {
	if d.Repo == nil {
		return
	}
	_ = d.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
		OccurredAt: time.Now().UTC(),
		ActorID:    "system:connector-notify",
		AgentKind:  "notify",
		SessionID:  entityID,
		Phase:      contracts.PhaseSpec,
		HookEvent:  "connector.notify",
		Decision:   "deny",
		Reason:     reason,
		FilePath:   entityID,
	}})
}

func (d *Dispatcher) recordAuditAllow(ctx context.Context, kind contracts.ConnectorKind, entityID, gate string) {
	if d.Repo == nil {
		return
	}
	_ = d.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
		OccurredAt: time.Now().UTC(),
		ActorID:    "system:connector-notify",
		AgentKind:  "notify",
		SessionID:  entityID,
		Phase:      contracts.PhaseSpec,
		HookEvent:  "connector.notify",
		Decision:   "allow",
		Reason:     fmt.Sprintf("sent %s via %s", gate, kind),
		FilePath:   entityID,
	}})
}

func validateNotificationWebURL(raw string) error {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if strings.HasPrefix(s, "/") {
		_, err := contracts.ValidateCanonicalRelativePath(s)
		return err
	}
	for _, r := range s {
		if r < 0x21 || r == 0x7f {
			return errors.New("control or whitespace character in web_url")
		}
	}
	if strings.ContainsRune(s, '\\') {
		return errors.New("backslash not allowed in web_url")
	}
	u, err := url.Parse(s)
	if err != nil {
		return errors.New("malformed web_url")
	}
	if (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return errors.New("unsupported scheme or empty host")
	}
	if u.User != nil {
		return errors.New("userinfo not allowed in web_url")
	}
	if u.Path != "" {
		if _, err := contracts.ValidateCanonicalRelativePath(u.Path); err != nil {
			return err
		}
	}
	return nil
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "..."
}

func newTLSHTTPClient(caPEMPath string) (*http.Client, error) {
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
	return &http.Client{Timeout: 15 * time.Second, Transport: transport}, nil
}

func postJSON(ctx context.Context, client *http.Client, targetURL, bearerToken string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(bearerToken) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(bearerToken))
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxRespBytes))
	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}
