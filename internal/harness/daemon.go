package harness

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
	"github.com/tmaxmax/go-sse"
)

// DaemonConfig configures harnessd on the remote/Docker agent host.
type DaemonConfig struct {
	SocketPath      string
	ControlPlaneURL string
	Token           string
	ActorID         string
	StateDir        string
}

// Daemon runs the local Unix socket hook server, SSE subscriber, and audit uploader.
type Daemon struct {
	cfg     DaemonConfig
	engine  *Engine
	http    *http.Client
	logger  *slog.Logger
	auditCh chan contracts.AuditEvent
	ln      net.Listener
	mu      sync.Mutex
	lastSeq int64
}

// NewDaemon initializes a Daemon wired to control-plane.
func NewDaemon(cfg DaemonConfig, logger *slog.Logger) (*Daemon, error) {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.SocketPath == "" {
		cfg.SocketPath = "/run/harness/harnessd.sock"
	}
	if cfg.StateDir == "" {
		cfg.StateDir = filepath.Dir(cfg.SocketPath)
	}
	d := &Daemon{
		cfg:     cfg,
		http:    &http.Client{Timeout: 15 * time.Second},
		logger:  logger,
		auditCh: make(chan contracts.AuditEvent, 256),
	}
	d.lastSeq = d.loadLastSeq()

	eng, err := NewEngine(EngineCallbacks{
		OnAudit: func(_ context.Context, ev contracts.AuditEvent) {
			if ev.ActorID == "" || ev.ActorID == "unknown" {
				ev.ActorID = cfg.ActorID
			}
			select {
			case d.auditCh <- ev:
			default:
			}
		},
		OnAdmission: func(ctx context.Context, adm contracts.Admission) error {
			return d.postAdmission(ctx, adm)
		},
		OnLookupContext: func(ctx context.Context, query string) ([]ContextHint, error) {
			return d.lookupContextHints(ctx, query)
		},
	})
	if err != nil {
		return nil, err
	}
	d.engine = eng
	return d, nil
}

// Engine returns the underlying deterministic hook engine.
func (d *Daemon) Engine() *Engine { return d.engine }

// Start opens the Unix socket and launches SSE + audit background goroutines until ctx is cancelled.
func (d *Daemon) Start(ctx context.Context) error {
	if err := os.MkdirAll(filepath.Dir(d.cfg.SocketPath), 0o755); err != nil {
		return err
	}
	_ = os.Remove(d.cfg.SocketPath)

	ln, err := net.Listen("unix", d.cfg.SocketPath)
	if err != nil {
		return fmt.Errorf("listen unix %s: %w", d.cfg.SocketPath, err)
	}
	if err := os.Chmod(d.cfg.SocketPath, 0o600); err != nil {
		_ = ln.Close()
		return err
	}
	d.ln = ln

	go d.auditLoop(ctx)
	if strings.TrimSpace(d.cfg.ControlPlaneURL) != "" {
		go d.sseLoop(ctx)
	}
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	d.logger.Info("harnessd listening", "socket", d.cfg.SocketPath, "control_plane", d.cfg.ControlPlaneURL)
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				return nil
			}
			d.logger.Warn("accept error", "err", err)
			continue
		}
		go d.handleConn(ctx, conn)
	}
}

func (d *Daemon) handleConn(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))

	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return
	}
	var req hookwire.Request
	if err := json.Unmarshal(line, &req); err != nil {
		resp, _ := json.Marshal(hookwire.Response{Decision: hookwire.DecisionDeny, Reason: "invalid hookwire json"})
		_, _ = conn.Write(append(resp, '\n'))
		return
	}

	resp := d.engine.Handle(ctx, req)
	encoded, _ := json.Marshal(resp)
	_, _ = conn.Write(append(encoded, '\n'))
}

func (d *Daemon) sseLoop(ctx context.Context) {
	base := strings.TrimRight(d.cfg.ControlPlaneURL, "/")
	backoff := 500 * time.Millisecond
	for {
		if ctx.Err() != nil {
			return
		}
		err := d.consumeSSEOnce(ctx, base+"/api/v1/events")
		if ctx.Err() != nil {
			return
		}
		d.logger.Warn("control-plane SSE disconnected; reconnecting", "err", err, "backoff", backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 15*time.Second {
			backoff *= 2
		}
	}
}

func (d *Daemon) consumeSSEOnce(ctx context.Context, streamURL string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, streamURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	if d.cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+d.cfg.Token)
	}
	d.mu.Lock()
	since := d.lastSeq
	d.mu.Unlock()
	if since > 0 {
		req.Header.Set("Last-Event-ID", strconv.FormatInt(since, 10))
	}

	sseClient := &http.Client{Timeout: 0}
	resp, err := sseClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("SSE HTTP %d", resp.StatusCode)
	}

	readCfg := &sse.ReadConfig{MaxEventSize: 2 << 20}
	for ev, err := range sse.Read(resp.Body, readCfg) {
		if err != nil {
			return err
		}
		var ce contracts.Event
		if err := json.Unmarshal([]byte(ev.Data), &ce); err != nil {
			continue
		}
		d.handleRemoteEvent(ctx, ce)
	}
	return nil
}

func (d *Daemon) handleRemoteEvent(ctx context.Context, ev contracts.Event) {
	d.mu.Lock()
	if ev.Seq > d.lastSeq {
		d.lastSeq = ev.Seq
		d.saveLastSeq(ev.Seq)
	}
	d.mu.Unlock()

	if ev.Kind != contracts.EventSpecUpdated && ev.Kind != contracts.EventContextUpdated {
		return
	}
	for _, sess := range d.engine.SessionsSnapshot() {
		drifted := false
		if ev.Kind == contracts.EventSpecUpdated && sess.SpecSlug != "" {
			if slug, ok := ev.Payload["slug"].(string); ok && slug == sess.SpecSlug {
				if curSHA, ok := ev.Payload["current_sha256"].(string); ok && curSHA != "" && curSHA != sess.SpecSHA256 {
					drifted = true
				}
			}
		}
		d.engine.MarkContextDelta(sess.WorktreeRoot, ev.Seq, ev.Summary, drifted)
		_, _ = MaterializeContext(BriefInput{
			WorktreeRoot: sess.WorktreeRoot,
			SessionID:    sess.SessionID,
			Phase:        sess.Phase,
			SpecSlug:     sess.SpecSlug,
			SpecTitle:    sess.SpecTitle,
			SpecSHA256:   sess.SpecSHA256,
			SpecDrifted:  drifted || sess.SpecDrifted,
			LatestSeq:    ev.Seq,
			DeltaSummary: ev.Summary,
		})
	}
}

func (d *Daemon) auditLoop(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var buf []contracts.AuditEvent

	flush := func() {
		if len(buf) == 0 || strings.TrimSpace(d.cfg.ControlPlaneURL) == "" {
			buf = buf[:0]
			return
		}
		payload, _ := json.Marshal(map[string]any{"events": buf})
		reqCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, strings.TrimRight(d.cfg.ControlPlaneURL, "/")+"/api/v1/audit/batch", bytes.NewReader(payload))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			if d.cfg.Token != "" {
				req.Header.Set("Authorization", "Bearer "+d.cfg.Token)
			}
			if resp, err := d.http.Do(req); err == nil {
				resp.Body.Close()
			}
		}
		buf = buf[:0]
	}

	for {
		select {
		case <-ctx.Done():
			flush()
			return
		case ev := <-d.auditCh:
			buf = append(buf, ev)
			if len(buf) >= 20 {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func (d *Daemon) postAdmission(ctx context.Context, adm contracts.Admission) error {
	if strings.TrimSpace(d.cfg.ControlPlaneURL) == "" {
		return nil
	}
	payload, err := json.Marshal(adm)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(d.cfg.ControlPlaneURL, "/")+"/api/v1/admissions", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if d.cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+d.cfg.Token)
	}
	resp, err := d.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("post admission HTTP %d", resp.StatusCode)
	}
	return nil
}

func (d *Daemon) lookupContextHints(ctx context.Context, query string) ([]ContextHint, error) {
	if strings.TrimSpace(d.cfg.ControlPlaneURL) == "" || strings.TrimSpace(query) == "" {
		return nil, nil
	}
	u := strings.TrimRight(d.cfg.ControlPlaneURL, "/") + "/api/v1/search?limit=3&q=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if d.cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+d.cfg.Token)
	}
	resp, err := d.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("lookup context HTTP %d", resp.StatusCode)
	}
	var out struct {
		Hits []ContextHint `json:"hits"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Hits, nil
}

func (d *Daemon) seqPath() string {
	return filepath.Join(d.cfg.StateDir, "last_seq")
}

func (d *Daemon) loadLastSeq() int64 {
	raw, err := os.ReadFile(d.seqPath())
	if err != nil {
		return 0
	}
	v, _ := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	return v
}

func (d *Daemon) saveLastSeq(seq int64) {
	_ = os.MkdirAll(d.cfg.StateDir, 0o755)
	_ = os.WriteFile(d.seqPath(), []byte(strconv.FormatInt(seq, 10)+"\n"), 0o600)
}
