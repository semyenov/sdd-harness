package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/golang-lru/v2/expirable"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

// WakeConfig управляет драйверами проактивного пробуждения агентских клиентов из harnessd.
type WakeConfig struct {
	AgyURL             string
	AgyToken           string
	AllowNonLoopback   bool
	CodexResumeEnabled bool
	CodexBin           string
	CommandBin         string
	RateLimit          time.Duration
	Timeout            time.Duration
}

// WakeSignal содержит строго метаданные события (без сырых комментариев, промптов, PII или секретов).
type WakeSignal struct {
	Kind        string              `json:"kind,omitempty"`
	EventSeq    int64               `json:"event_seq"`
	EventKind   contracts.EventKind `json:"event_kind"`
	EntityID    string              `json:"entity_id"`
	TaskID      string              `json:"task_id,omitempty"`
	SelectedIDs []string            `json:"selected_ids,omitempty"`
	Hint        string              `json:"hint"`
}

// WakeTarget описывает локальную агентскую сессию, зарегистрированную в harnessd.
type WakeTarget struct {
	WorktreeRoot   string
	ActorID        string
	TaskID         string
	AgentKind      hookwire.AgentKind
	ConversationID string
	SessionID      string
	IsBusy         bool
}

func (t WakeTarget) key() string {
	id := strings.TrimSpace(t.ConversationID)
	if id == "" {
		id = strings.TrimSpace(t.SessionID)
	}
	return string(t.AgentKind) + "|" + canonicalDir(t.WorktreeRoot) + "|" + id
}

// WakeDriver доставляет метаданные пробуждения в конкретный клиент (agy, headless codex или локальный бинарник).
type WakeDriver interface {
	Name() string
	Supports(target WakeTarget) bool
	Wake(ctx context.Context, target WakeTarget, sig WakeSignal) error
}

var validWakeSessionIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

func isSensitiveEnvKey(upperKey string) bool {
	switch upperKey {
	case "CONTROL_PLANE_TOKEN", "SDD_WAKE_AGY_TOKEN", "SDD_API_TOKEN", "OPENVIKING_API_KEY", "CONFLUENCE_PAT", "AUTHORIZATION":
		return true
	}
	for _, suffix := range []string{"_TOKEN", "_SECRET", "_API_KEY", "_PASSWORD", "_PRIVATE_KEY", "_PAT"} {
		if strings.HasSuffix(upperKey, suffix) {
			return true
		}
	}
	return false
}

func sanitizedChildEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		key, _, ok := strings.Cut(kv, "=")
		if !ok || strings.TrimSpace(key) == "" {
			continue
		}
		if isSensitiveEnvKey(strings.ToUpper(strings.TrimSpace(key))) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

const (
	wakeRouterCacheSize      = 2048
	wakeRouterMinLastWakeTTL = 10 * time.Second
)

func wakeLastCacheTTL(rateLimit time.Duration) time.Duration {
	if rateLimit < wakeRouterMinLastWakeTTL {
		return wakeRouterMinLastWakeTTL
	}
	return rateLimit
}

// WakeRouter дедуплицирует события по (target, event.Seq), ограничивает частоту и асинхронно будит клиентов,
// никогда не блокируя продвижение курсора recovery.v1.
type WakeRouter struct {
	drivers   []WakeDriver
	rateLimit time.Duration
	timeout   time.Duration
	logger    *slog.Logger
	nowFn     func() time.Time

	mu       sync.Mutex
	baseCtx  context.Context
	seenSeq  *expirable.LRU[string, int64]
	lastWake *expirable.LRU[string, time.Time]
	sem      chan struct{}
	wg       sync.WaitGroup

	attempted  int64
	succeeded  int64
	failed     int64
	skipped    int64
	lastWakeAt time.Time
}

// NewWakeRouter создает маршрутизатор пробуждения с дефолтными guardrails (rate-limit 3s, timeout 5s, max 4 parallel).
func NewWakeRouter(drivers []WakeDriver, rateLimit, timeout time.Duration, logger *slog.Logger) *WakeRouter {
	if rateLimit <= 0 {
		rateLimit = 3 * time.Second
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	return &WakeRouter{
		drivers:   drivers,
		rateLimit: rateLimit,
		timeout:   timeout,
		logger:    logger,
		nowFn:     func() time.Time { return time.Now().UTC() },
		baseCtx:   context.Background(),
		seenSeq:   expirable.NewLRU[string, int64](wakeRouterCacheSize, nil, 0),
		lastWake:  expirable.NewLRU[string, time.Time](wakeRouterCacheSize, nil, wakeLastCacheTTL(rateLimit)),
		sem:       make(chan struct{}, 4),
	}
}

// SetBaseContext привязывает жизненный цикл асинхронных wake-вызовов к контексту демона.
func (r *WakeRouter) SetBaseContext(ctx context.Context) {
	if r == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	r.mu.Lock()
	r.baseCtx = ctx
	r.mu.Unlock()
}

// NewWakeRouterFromConfig собирает WakeRouter из конфигурации окружения harnessd.
func NewWakeRouterFromConfig(cfg WakeConfig, logger *slog.Logger) *WakeRouter {
	var drivers []WakeDriver
	if strings.TrimSpace(cfg.AgyURL) != "" {
		if d, err := NewAgyHTTPWakeDriver(cfg.AgyURL, cfg.AgyToken, cfg.AllowNonLoopback); err == nil {
			if cfg.Timeout > 0 {
				d.client.Timeout = cfg.Timeout
			}
			drivers = append(drivers, d)
		} else if logger != nil {
			logger.Warn("wake agy driver disabled: invalid config", "err", err)
		}
	}
	if cfg.CodexResumeEnabled {
		drivers = append(drivers, NewCodexResumeWakeDriver(cfg.CodexBin))
	}
	if strings.TrimSpace(cfg.CommandBin) != "" {
		drivers = append(drivers, NewCommandWakeDriver(cfg.CommandBin))
	}
	if len(drivers) == 0 {
		return nil
	}
	return NewWakeRouter(drivers, cfg.RateLimit, cfg.Timeout, logger)
}

// Dispatch асинхронно отправляет wake-сигнал подходящим драйверам (неблокирующий, fail-open для SSE-курсора).
func (r *WakeRouter) Dispatch(targets []WakeTarget, sig WakeSignal) {
	if r == nil || len(r.drivers) == 0 || len(targets) == 0 {
		return
	}
	r.mu.Lock()
	baseCtx := r.baseCtx
	r.mu.Unlock()
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	if baseCtx.Err() != nil {
		return
	}
	now := r.nowFn()
	for _, target := range targets {
		driver := r.matchDriver(target)
		if driver == nil {
			continue
		}
		select {
		case r.sem <- struct{}{}:
		default:
			r.mu.Lock()
			r.skipped++
			r.mu.Unlock()
			if r.logger != nil {
				r.logger.Warn("wake dispatch skipped: worker pool saturated", "driver", driver.Name(), "event_kind", sig.EventKind, "entity_id", sig.EntityID)
			}
			continue
		}
		key := target.key()
		if !r.allowDispatch(key, sig.EventSeq, now) {
			<-r.sem
			r.mu.Lock()
			r.skipped++
			r.mu.Unlock()
			continue
		}
		r.mu.Lock()
		r.attempted++
		r.mu.Unlock()
		r.wg.Add(1)
		go func(d WakeDriver, tgt WakeTarget, s WakeSignal) {
			defer func() {
				<-r.sem
				r.wg.Done()
			}()
			timeout := r.timeout
			if tp, ok := d.(interface{ WakeTimeout() time.Duration }); ok && tp.WakeTimeout() > timeout {
				timeout = tp.WakeTimeout()
			}
			ctx, cancel := context.WithTimeout(baseCtx, timeout)
			defer cancel()
			if err := d.Wake(ctx, tgt, s); err != nil {
				r.mu.Lock()
				r.failed++
				r.mu.Unlock()
				if r.logger != nil {
					r.logger.Warn("wake driver failed", "driver", d.Name(), "event_kind", s.EventKind, "entity_id", s.EntityID, "err", err)
				}
				return
			}
			r.mu.Lock()
			r.succeeded++
			r.lastWakeAt = r.nowFn()
			r.mu.Unlock()
			if r.logger != nil {
				r.logger.Info("wake signal delivered", "driver", d.Name(), "event_kind", s.EventKind, "entity_id", s.EntityID, "event_seq", s.EventSeq)
			}
		}(driver, target, sig)
	}
}

// Wait дожидается завершения активных асинхронных вызовов драйверов (используется в тестах и при остановке).
func (r *WakeRouter) Wait() {
	if r == nil {
		return
	}
	r.wg.Wait()
}

// Stats возвращает потокобезопасный снимок статистики доставки wake/уведомлений.
func (r *WakeRouter) Stats() hookwire.WakeHealth {
	if r == nil {
		return hookwire.WakeHealth{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := hookwire.WakeHealth{
		Attempted: r.attempted,
		Succeeded: r.succeeded,
		Failed:    r.failed,
		Skipped:   r.skipped,
	}
	if !r.lastWakeAt.IsZero() {
		out.LastWakeAt = r.lastWakeAt.UTC().Format(time.RFC3339)
	}
	return out
}

func (r *WakeRouter) matchDriver(target WakeTarget) WakeDriver {
	for _, d := range r.drivers {
		if d != nil && d.Supports(target) {
			return d
		}
	}
	return nil
}

func (r *WakeRouter) allowDispatch(key string, seq int64, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seenSeq == nil {
		r.seenSeq = expirable.NewLRU[string, int64](wakeRouterCacheSize, nil, 0)
	}
	if r.lastWake == nil {
		r.lastWake = expirable.NewLRU[string, time.Time](wakeRouterCacheSize, nil, wakeLastCacheTTL(r.rateLimit))
	}
	if seq > 0 {
		if prev, ok := r.seenSeq.Get(key); ok && seq <= prev {
			return false
		}
	}
	if last, ok := r.lastWake.Get(key); ok && now.Sub(last) < r.rateLimit {
		return false
	}
	if seq > 0 {
		r.seenSeq.Add(key, seq)
	}
	r.lastWake.Add(key, now)
	return true
}

// AgyHTTPWakeDriver отправляет метаданные пробуждения на локальный HTTP API Antigravity Conversations.
type AgyHTTPWakeDriver struct {
	endpoint string
	token    string
	client   *http.Client
}

func NewAgyHTTPWakeDriver(endpoint, token string, allowNonLoopback bool) (*AgyHTTPWakeDriver, error) {
	raw := strings.TrimSpace(endpoint)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("invalid agy wake endpoint URL")
	}
	if !allowNonLoopback && !isLoopbackHost(u.Hostname()) {
		return nil, fmt.Errorf("agy wake endpoint %q must be loopback", u.Hostname())
	}
	return &AgyHTTPWakeDriver{
		endpoint: raw,
		token:    strings.TrimSpace(token),
		client: &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func (d *AgyHTTPWakeDriver) Name() string { return "agy-http" }

func (d *AgyHTTPWakeDriver) Supports(target WakeTarget) bool {
	return target.AgentKind == hookwire.AgentAgy && strings.TrimSpace(target.ConversationID) != ""
}

func (d *AgyHTTPWakeDriver) Wake(ctx context.Context, target WakeTarget, sig WakeSignal) error {
	payload := struct {
		Kind           string              `json:"kind,omitempty"`
		ConversationID string              `json:"conversation_id"`
		WorktreeRoot   string              `json:"worktree_root"`
		EventSeq       int64               `json:"event_seq"`
		EventKind      contracts.EventKind `json:"event_kind"`
		EntityID       string              `json:"entity_id"`
		TaskID         string              `json:"task_id,omitempty"`
		SelectedIDs    []string            `json:"selected_ids,omitempty"`
		Hint           string              `json:"hint"`
	}{
		Kind:           sig.Kind,
		ConversationID: strings.TrimSpace(target.ConversationID),
		WorktreeRoot:   target.WorktreeRoot,
		EventSeq:       sig.EventSeq,
		EventKind:      sig.EventKind,
		EntityID:       sig.EntityID,
		TaskID:         sig.TaskID,
		SelectedIDs:    sig.SelectedIDs,
		Hint:           sig.Hint,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if d.token != "" {
		req.Header.Set("Authorization", "Bearer "+d.token)
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("agy wake HTTP %d", resp.StatusCode)
	}
	return nil
}

// CodexResumeWakeDriver запускает opt-in `codex exec resume <session_id> <hint>` для idle-сессий Codex без shell.
type CodexResumeWakeDriver struct {
	bin        string
	runTimeout time.Duration
	runner     func(ctx context.Context, dir, bin string, args []string) error
}

func NewCodexResumeWakeDriver(bin string) *CodexResumeWakeDriver {
	b := strings.TrimSpace(bin)
	if b == "" {
		b = "codex"
	}
	return &CodexResumeWakeDriver{
		bin:        b,
		runTimeout: 2 * time.Minute,
		runner: func(ctx context.Context, dir, exe string, args []string) error {
			cmd := exec.CommandContext(ctx, exe, args...)
			cmd.Dir = dir
			cmd.Env = sanitizedChildEnv(os.Environ())
			return cmd.Run()
		},
	}
}

func (d *CodexResumeWakeDriver) Name() string { return "codex-resume" }

func (d *CodexResumeWakeDriver) WakeTimeout() time.Duration {
	if d != nil && d.runTimeout > 0 {
		return d.runTimeout
	}
	return 2 * time.Minute
}

func (d *CodexResumeWakeDriver) Supports(target WakeTarget) bool {
	sid := strings.TrimSpace(target.SessionID)
	return target.AgentKind == hookwire.AgentCodex && !target.IsBusy && validWakeSessionIDRe.MatchString(sid) && strings.TrimSpace(target.WorktreeRoot) != ""
}

func (d *CodexResumeWakeDriver) Wake(ctx context.Context, target WakeTarget, sig WakeSignal) error {
	sid := strings.TrimSpace(target.SessionID)
	if !validWakeSessionIDRe.MatchString(sid) {
		return errors.New("invalid codex session id for resume")
	}
	args := []string{"exec", "resume", sid, sig.Hint}
	return d.runner(ctx, target.WorktreeRoot, d.bin, args)
}

// CommandWakeDriver вызывает локальный бинарник оператора без shell-интерполяции, передавая метаданные через env.
type CommandWakeDriver struct {
	bin string
}

func NewCommandWakeDriver(bin string) *CommandWakeDriver {
	return &CommandWakeDriver{bin: strings.TrimSpace(bin)}
}

func (d *CommandWakeDriver) Name() string { return "command" }

func (d *CommandWakeDriver) Supports(target WakeTarget) bool {
	return d.bin != "" && strings.TrimSpace(target.WorktreeRoot) != ""
}

func (d *CommandWakeDriver) Wake(ctx context.Context, target WakeTarget, sig WakeSignal) error {
	cmd := exec.CommandContext(ctx, d.bin)
	cmd.Dir = target.WorktreeRoot
	sid := target.ConversationID
	if sid == "" {
		sid = target.SessionID
	}
	cmd.Env = append(sanitizedChildEnv(os.Environ()),
		fmt.Sprintf("SDD_WAKE_EVENT_SEQ=%d", sig.EventSeq),
		"SDD_WAKE_KIND="+sig.Kind,
		"SDD_WAKE_EVENT_KIND="+string(sig.EventKind),
		"SDD_WAKE_ENTITY_ID="+sig.EntityID,
		"SDD_WAKE_TASK_ID="+sig.TaskID,
		"SDD_WAKE_AGENT="+string(target.AgentKind),
		"SDD_WAKE_SESSION_ID="+sid,
		"SDD_WAKE_WORKTREE="+target.WorktreeRoot,
		"SDD_WAKE_HINT="+sig.Hint,
	)
	return cmd.Run()
}

func buildWakeSignal(ev contracts.Event) WakeSignal {
	taskID, _ := ev.Payload["task_id"].(string)
	sig := WakeSignal{
		EventSeq:  ev.Seq,
		EventKind: ev.Kind,
		EntityID:  sanitizeNoticeToken(ev.EntityID, 64),
		TaskID:    sanitizeNoticeToken(taskID, 64),
	}
	switch ev.Kind {
	case contracts.EventActionPageResponded:
		sig.SelectedIDs = extractEventStringSlice(ev, "selected_ids")
		sig.Hint = fmt.Sprintf("Action page %s answered; run `ctx agent page get --id %s` to read response and continue.", sig.EntityID, sig.EntityID)
	case contracts.EventTaskMessagePosted:
		msgKind, _ := ev.Payload["kind"].(string)
		recSess, _ := ev.Payload["recipient_session_id"].(string)
		recWT, _ := ev.Payload["recipient_worktree_key"].(string)
		if msgID, ok := ev.Payload["message_id"].(string); ok && strings.TrimSpace(msgID) != "" {
			sig.EntityID = sanitizeNoticeToken(msgID, 64)
		}
		if strings.TrimSpace(msgKind) == "consult" || strings.TrimSpace(recSess) != "" || strings.TrimSpace(recWT) != "" {
			sig.Kind = "peer_consult"
			if strings.TrimSpace(sig.TaskID) == "" {
				sig.Hint = fmt.Sprintf("Peer consult [msg=%s]; run `ctx agent mail inbox` to read and respond.", sig.EntityID)
			} else {
				sig.Hint = fmt.Sprintf("Peer consult [msg=%s, task=%s]; run `ctx agent mail list --task-id %s` to read and respond.", sig.EntityID, sig.TaskID, sig.TaskID)
			}
		} else if strings.TrimSpace(sig.TaskID) == "" {
			sig.Hint = "New task mail received; run `ctx agent mail inbox` to read and respond."
		} else {
			sig.Hint = fmt.Sprintf("New task mail on task %s; run `ctx agent mail thread --task-id %s` to read and respond.", sig.TaskID, sig.TaskID)
		}
	case contracts.EventTaskHandoffUpdated:
		sig.Hint = fmt.Sprintf("Task handoff %s updated on task %s; run `ctx agent handoff list --task %s` to inspect.", sig.EntityID, sig.TaskID, sig.TaskID)
	case contracts.EventWorkflowDecisionRecorded:
		sig.Hint = fmt.Sprintf("Workflow decision recorded on task %s; run `ctx agent brief --dir .` to continue.", sig.EntityID)
	default:
		sig.Hint = "New control-plane event received; run `ctx agent brief --dir .`."
	}
	return sig
}
