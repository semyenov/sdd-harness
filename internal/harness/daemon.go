package harness

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cenkalti/backoff/v5"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxpaths"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
	"github.com/sdd-harness/sdd-harness/internal/hubclient"
	"github.com/tmaxmax/go-sse"
)

// DaemonConfig задает конфигурацию harnessd на удаленном или Docker-хосте агента.
type DaemonConfig struct {
	SocketPath      string
	ControlPlaneURL string
	Token           string
	ActorID         string
	ProducerID      string
	StateDir        string
	Version         string
	LocalMode       bool
	Mode            string
	Wake            WakeConfig
}

// IsLocalMode возвращает true, если демон запущен в штатном локальном режиме
// без подключения к CTX Hub (LocalMode == true или Mode == "local").
func (c DaemonConfig) IsLocalMode() bool {
	return c.LocalMode || strings.EqualFold(strings.TrimSpace(c.Mode), "local")
}

// Daemon запускает локальный сервер хуков на Unix-сокете, подписчик SSE и надежный загрузчик аудита.
type Daemon struct {
	cfg                DaemonConfig
	engine             *Engine
	spool              *AuditSpool
	wakeRouter         *WakeRouter
	leaseWakeCh        chan struct{}
	http               *http.Client
	logger             *slog.Logger
	ln                 net.Listener
	mu                 sync.Mutex
	startedAt          time.Time
	lastSeq            int64
	cursor             CursorCheckpoint
	sseState           string
	sseConnected       bool
	sseLastConnectedAt time.Time
	sseLastError       string

	// Хуки инъекции сбоев для детерминированных тестов восстановления и падений.
	beforeEffectFail          func(contracts.Event) error
	beforeCheckpointFail      func(contracts.Event) error
	beforeSnapshotInstallFail func() error
	afterSnapshotInstallHook  func() error
	notifier                  *DesktopNotifier
}

// NewDaemon инициализирует Daemon, подключенный к control-plane, с защищенным надежным буфером аудита
// и надежной контрольной точкой курсора SSE recovery.v1.
func NewDaemon(cfg DaemonConfig, logger *slog.Logger) (*Daemon, error) {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.SocketPath == "" {
		cfg.SocketPath = ctxpaths.DaemonSocketPath()
	}
	if cfg.StateDir == "" {
		cfg.StateDir = filepath.Dir(cfg.SocketPath)
	}
	spool, err := OpenAuditSpool(cfg.StateDir, cfg.ProducerID)
	if err != nil {
		return nil, fmt.Errorf("open audit spool: %w", err)
	}

	sseInitialState := "disabled"
	if !cfg.IsLocalMode() && strings.TrimSpace(cfg.ControlPlaneURL) != "" {
		sseInitialState = "reconnecting"
	}
	d := &Daemon{
		cfg:         cfg,
		spool:       spool,
		wakeRouter:  NewWakeRouterFromConfig(cfg.Wake, logger),
		leaseWakeCh: make(chan struct{}, 1),
		http: &http.Client{
			Timeout: 15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		logger:    logger,
		startedAt: time.Now().UTC(),
		sseState:  sseInitialState,
		notifier:  NewDesktopNotifier(),
	}
	if cp, err := d.LoadCursorCheckpoint(); err == nil {
		d.cursor = cp
		d.lastSeq = cp.Cursor
	} else {
		d.lastSeq = d.loadLastSeq()
	}

	eng, err := NewEngine(EngineCallbacks{
		AuditSpool: spool,
		OnAdmission: func(ctx context.Context, adm contracts.Admission) error {
			return d.postAdmission(ctx, adm)
		},
		OnLookupContext: func(ctx context.Context, query string) ([]ContextHint, error) {
			return d.lookupContextHints(ctx, query)
		},
		OnLeaseDirty: d.notifyLeaseDirty,
		OnFetchContextPack: func(ctx context.Context, sess SessionBinding) ([]ContextMaterial, error) {
			return d.fetchContextPack(ctx, sess)
		},
		OnCheckHubUpdates: func(ctx context.Context, sess SessionBinding) (*HubSnapshot, error) {
			return d.checkHubUpdates(ctx, sess)
		},
	})
	if err != nil {
		return nil, err
	}
	if !isPlaceholderActorID(cfg.ActorID) {
		eng.SetDefaultActorID(cfg.ActorID)
	}
	d.engine = eng
	return d, nil
}

// AuditSpool возвращает надежный буфер аудита демона.
func (d *Daemon) AuditSpool() *AuditSpool { return d.spool }

// Cursor возвращает копию текущей надежной контрольной точки курсора демона.
func (d *Daemon) Cursor() CursorCheckpoint {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cursor
}

// SetFaultHooks устанавливает необязательные хуки сбоев для тестов падений и инъекции ошибок.
func (d *Daemon) SetFaultHooks(
	beforeEffect func(contracts.Event) error,
	beforeCheckpoint func(contracts.Event) error,
	beforeInstall func() error,
	afterInstall func() error,
) {
	d.beforeEffectFail = beforeEffect
	d.beforeCheckpointFail = beforeCheckpoint
	d.beforeSnapshotInstallFail = beforeInstall
	d.afterSnapshotInstallHook = afterInstall
}

// ConsumeSSEOnce выполняет один проход SSE-соединения recovery.v1 (экспортировано для тестов).
func (d *Daemon) ConsumeSSEOnce(ctx context.Context, streamURL string) error {
	return d.consumeSSEOnce(ctx, streamURL)
}

// Engine возвращает базовый детерминированный движок хуков.
func (d *Daemon) Engine() *Engine { return d.engine }

// HealthStatus возвращает потокобезопасный read-only снимок состояния демона для health RPC.
func (d *Daemon) HealthStatus() *hookwire.HealthStatus {
	now := time.Now().UTC()

	d.mu.Lock()
	startedAt := d.startedAt
	version := strings.TrimSpace(d.cfg.Version)
	sseState := d.sseState
	sseConnected := d.sseConnected
	sseLastConn := d.sseLastConnectedAt
	sseLastErr := d.sseLastError
	lastSeq := max(d.lastSeq, d.cursor.Cursor)
	wr := d.wakeRouter
	stateDir := d.cfg.StateDir
	d.mu.Unlock()

	if version == "" {
		version = "dev"
	}
	if startedAt.IsZero() {
		startedAt = now
	}
	uptime := max(int64(now.Sub(startedAt).Seconds()), 0)

	sseHealth := hookwire.SSEHealth{
		State:        sseState,
		Connected:    sseConnected,
		LastEventSeq: lastSeq,
		LastError:    sseLastErr,
	}
	if !sseLastConn.IsZero() {
		sseHealth.LastConnectedAt = sseLastConn.UTC().Format(time.RFC3339)
	}

	activeMarkers := countAuditSpoolMarkers(stateDir)
	pendingEvents := 0
	if d.spool != nil {
		pendingEvents = d.spool.PendingCount()
	}

	return &hookwire.HealthStatus{
		Version:       version,
		PID:           os.Getpid(),
		StartedAt:     startedAt.UTC().Format(time.RFC3339),
		UptimeSeconds: uptime,
		SSE:           sseHealth,
		AuditSpool: hookwire.AuditSpoolHealth{
			ActiveMarkers: activeMarkers,
			PendingEvents: pendingEvents,
			Blocked:       activeMarkers > 0,
		},
		Wake: wr.Stats(),
	}
}

func countAuditSpoolMarkers(stateDir string) int {
	if strings.TrimSpace(stateDir) == "" {
		return 0
	}
	entries, err := os.ReadDir(filepath.Join(stateDir, "audit_spool", "markers"))
	if err != nil {
		return 0
	}
	count := 0
	for _, ent := range entries {
		if !ent.IsDir() && strings.HasSuffix(ent.Name(), ".json") {
			count++
		}
	}
	return count
}

func sanitizeHealthError(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Error())
	if idx := strings.Index(msg, "?"); idx >= 0 {
		msg = msg[:idx]
	}
	if len(msg) > 160 {
		msg = msg[:160]
	}
	return msg
}

func (d *Daemon) hubClient() (*hubclient.HubClient, error) {
	return hubclient.New(d.cfg.ControlPlaneURL, d.cfg.Token, d.http)
}

// ResolveActorFromControlPlane запрашивает реальный actor_id по токену (GET /api/v1/me)
// и пробрасывает его в Engine, чтобы целевые SSE-уведомления совпадали с актором control-plane.
func (d *Daemon) ResolveActorFromControlPlane(ctx context.Context) string {
	if d.cfg.IsLocalMode() || strings.TrimSpace(d.cfg.Token) == "" {
		return ""
	}
	hc, err := d.hubClient()
	if err != nil {
		return ""
	}
	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	resp, err := hc.GetMeWithResponse(reqCtx)
	if err != nil || resp.StatusCode() != http.StatusOK || resp.JSON200 == nil {
		return ""
	}
	id := strings.TrimSpace(resp.JSON200.Id)
	if id == "" {
		return ""
	}
	d.mu.Lock()
	d.cfg.ActorID = id
	d.mu.Unlock()
	d.engine.SetDefaultActorID(id)
	return id
}

func (d *Daemon) currentActorID() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cfg.ActorID
}

// Start открывает Unix-сокет и запускает фоновые горутины SSE и аудита до отмены ctx.
func (d *Daemon) Start(ctx context.Context) error {
	sockDir := filepath.Dir(d.cfg.SocketPath)
	dirPerm := os.FileMode(0o755)
	if ctxpaths.IsManagedHomeDir(sockDir) {
		dirPerm = 0o700
	}
	if err := os.MkdirAll(sockDir, dirPerm); err != nil {
		return err
	}
	unlock, err := acquireDaemonSocketLock(d.cfg.SocketPath)
	if err != nil {
		return err
	}
	defer unlock()
	_ = os.Remove(d.cfg.SocketPath)

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "unix", d.cfg.SocketPath)
	if err != nil {
		return fmt.Errorf("listen unix %s: %w", d.cfg.SocketPath, err)
	}
	if err := os.Chmod(d.cfg.SocketPath, 0o600); err != nil {
		_ = ln.Close()
		return err
	}
	d.ln = ln

	d.mu.Lock()
	wr := d.wakeRouter
	d.mu.Unlock()
	if wr != nil {
		wr.SetBaseContext(ctx)
	}

	if !d.cfg.IsLocalMode() {
		if strings.TrimSpace(d.cfg.ControlPlaneURL) != "" && isPlaceholderActorID(d.currentActorID()) && strings.TrimSpace(d.cfg.Token) != "" {
			resolveCtx, resolveCancel := context.WithTimeout(ctx, 1500*time.Millisecond)
			if resolved := d.ResolveActorFromControlPlane(resolveCtx); resolved != "" {
				d.logger.Info("resolved control-plane actor at startup", "actor_id", resolved)
			}
			resolveCancel()
		}
		go d.auditLoop(ctx)
		if strings.TrimSpace(d.cfg.ControlPlaneURL) != "" {
			go d.sseLoop(ctx)
			go d.leaseLoop(ctx)
		}
	}
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	if d.cfg.IsLocalMode() {
		d.logger.Info("harnessd listening", "socket", d.cfg.SocketPath, "mode", "local")
	} else {
		d.logger.Info("harnessd listening", "socket", d.cfg.SocketPath, "control_plane", d.cfg.ControlPlaneURL)
	}
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				d.mu.Lock()
				wr = d.wakeRouter
				d.mu.Unlock()
				if wr != nil {
					wr.Wait()
				}
				return nil
			}
			d.logger.Warn("accept error", "err", err)
			continue
		}
		go d.handleConn(ctx, conn)
	}
}

func (d *Daemon) handleConn(ctx context.Context, conn net.Conn) {
	defer func() { _ = conn.Close() }()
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

	if req.Event == hookwire.EventHealth {
		resp := hookwire.Response{
			Decision: hookwire.DecisionAllow,
			Status:   "ok",
			Health:   d.HealthStatus(),
		}
		encoded, _ := json.Marshal(resp)
		_, _ = conn.Write(append(encoded, '\n'))
		return
	}
	if req.DryRun {
		resp := hookwire.Response{
			Decision: hookwire.DecisionAllow,
			Status:   "dry_run_ok",
		}
		encoded, _ := json.Marshal(resp)
		_, _ = conn.Write(append(encoded, '\n'))
		return
	}

	resp := d.engine.Handle(ctx, req)
	encoded, _ := json.Marshal(resp)
	_, _ = conn.Write(append(encoded, '\n'))
}

const (
	sseBackOffInitial   = 500 * time.Millisecond
	sseBackOffMax       = 15 * time.Second
	auditPollInterval   = 2 * time.Second
	auditDrainYield     = 50 * time.Millisecond
	auditBatchSize      = 100
	auditBackOffMax     = 30 * time.Second
	daemonBackOffFactor = 2
	daemonBackOffJitter = 0.2
)

func newSSEBackOff() *backoff.ExponentialBackOff {
	bo := backoff.NewExponentialBackOff()
	bo.InitialInterval = sseBackOffInitial
	bo.MaxInterval = sseBackOffMax
	bo.Multiplier = daemonBackOffFactor
	bo.RandomizationFactor = daemonBackOffJitter
	bo.Reset()
	return bo
}

func newAuditBackOff() *backoff.ExponentialBackOff {
	bo := backoff.NewExponentialBackOff()
	bo.InitialInterval = auditPollInterval
	bo.MaxInterval = auditBackOffMax
	bo.Multiplier = daemonBackOffFactor
	bo.RandomizationFactor = daemonBackOffJitter
	bo.Reset()
	return bo
}

func (d *Daemon) sseLoop(ctx context.Context) {
	base := strings.TrimRight(d.cfg.ControlPlaneURL, "/")
	bo := newSSEBackOff()
	for {
		if ctx.Err() != nil {
			return
		}
		if isPlaceholderActorID(d.currentActorID()) && strings.TrimSpace(d.cfg.Token) != "" {
			if resolved := d.ResolveActorFromControlPlane(ctx); resolved != "" {
				d.logger.Info("resolved control-plane actor", "actor_id", resolved)
			}
		}
		err := d.consumeSSEOnce(ctx, base+"/api/v1/events")
		if ctx.Err() != nil {
			d.mu.Lock()
			d.sseConnected = false
			d.sseState = "reconnecting"
			d.mu.Unlock()
			return
		}
		d.mu.Lock()
		d.sseConnected = false
		d.sseState = "reconnecting"
		if err != nil {
			d.sseLastError = sanitizeHealthError(err)
		}
		d.mu.Unlock()
		if err == nil {
			bo.Reset()
		}
		wait := bo.NextBackOff()
		if wait == backoff.Stop || wait <= 0 {
			wait = bo.MaxInterval
		}
		d.logger.Warn("control-plane SSE disconnected; reconnecting", "err", err, "backoff", wait)
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (d *Daemon) consumeSSEOnce(ctx context.Context, streamURL string) error {
	d.mu.Lock()
	cp := d.cursor
	d.mu.Unlock()

	// Если предыдущее восстановление установило состояние, но упало до передачи управления, сначала попытаться завершить handoff.
	if cp.RecoveryPending {
		if err := d.CompleteRecoveryHandoff(ctx, false); err != nil {
			var recErr *RecoveryError
			if errors.As(err, &recErr) && (recErr.Code == "recovery_expired" || recErr.Code == "stream_reset" || recErr.Code == "invalid_recovery") {
				return d.RunRecoverySnapshot(ctx)
			}
			return err
		}
		return nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, streamURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Recovery-Version", RecoveryV1Version)
	if d.cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+d.cfg.Token)
	}
	if cp.Epoch != "" {
		req.Header.Set("Stream-Epoch", cp.Epoch)
	}
	req.Header.Set("Last-Event-ID", strconv.FormatInt(cp.Cursor, 10))

	sseClient := &http.Client{Timeout: 0}
	resp, err := sseClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return parseRecoveryHTTPError(resp.StatusCode, raw)
	}
	if resp.Header.Get("Recovery-Version") != RecoveryV1Version {
		return errors.New("incompatible server: missing Recovery-Version recovery.v1 header")
	}
	streamEpoch := strings.TrimSpace(resp.Header.Get("Stream-Epoch"))
	replayBoundary := strings.TrimSpace(resp.Header.Get("Replay-Boundary"))
	if streamEpoch == "" || replayBoundary == "" {
		return errors.New("incompatible server: missing Stream-Epoch or Replay-Boundary header")
	}

	d.mu.Lock()
	d.sseConnected = true
	d.sseState = "connected"
	d.sseLastConnectedAt = time.Now().UTC()
	d.sseLastError = ""
	d.mu.Unlock()

	readCfg := &sse.ReadConfig{MaxEventSize: 2 << 20}
	for ev, err := range sse.Read(resp.Body, readCfg) {
		if err != nil {
			return err
		}
		if strings.TrimSpace(ev.Data) == "" {
			continue
		}
		if err := d.ProcessSSEStreamFrame(ctx, streamEpoch, ev); err != nil {
			return err
		}
	}
	return nil
}

func (d *Daemon) auditLoop(ctx context.Context) {
	bo := newAuditBackOff()
	wait := auditPollInterval

	for {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_, _ = d.spool.FlushOnceForActor(flushCtx, d.http, d.cfg.ControlPlaneURL, d.cfg.Token, d.currentActorID(), auditBatchSize)
			cancel()
			return
		case <-timer.C:
			if d.spool.PendingCount() == 0 {
				bo.Reset()
				wait = auditPollInterval
				continue
			}
			if isPlaceholderActorID(d.currentActorID()) && strings.TrimSpace(d.cfg.Token) != "" {
				_ = d.ResolveActorFromControlPlane(ctx)
			}
			flushCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			flushed, err := d.spool.FlushOnceForActor(flushCtx, d.http, d.cfg.ControlPlaneURL, d.cfg.Token, d.currentActorID(), auditBatchSize)
			cancel()
			if err != nil {
				wait = bo.NextBackOff()
				if wait == backoff.Stop || wait <= 0 {
					wait = bo.MaxInterval
				}
				d.logger.Warn("audit.v1 spool flush failed; retaining batch", "err", err, "pending", d.spool.PendingCount(), "backoff", wait)
			} else {
				bo.Reset()
				if flushed >= auditBatchSize || (flushed == 0 && d.spool.PendingCount() > 0) {
					wait = auditDrainYield
				} else {
					wait = auditPollInterval
				}
			}
		}
	}
}

func (d *Daemon) postAdmission(ctx context.Context, adm contracts.Admission) error {
	if d.cfg.IsLocalMode() || strings.TrimSpace(d.cfg.ControlPlaneURL) == "" {
		return nil
	}
	hc, err := d.hubClient()
	if err != nil {
		return err
	}
	var checks *[]hubclient.CheckResult
	if len(adm.Checks) > 0 {
		items := make([]hubclient.CheckResult, 0, len(adm.Checks))
		for _, ch := range adm.Checks {
			item := hubclient.CheckResult{
				DurationMs: ch.DurationMS,
				ExitCode:   int64(ch.ExitCode),
				Name:       ch.Name,
				Passed:     ch.Passed,
			}
			if ch.Output != "" {
				item.Output = new(ch.Output)
			}
			items = append(items, item)
		}
		checks = &items
	}
	body := hubclient.RecordAdmissionJSONRequestBody{
		ActorId:      adm.ActorID,
		BranchName:   adm.BranchName,
		Checks:       checks,
		ChecksPassed: adm.ChecksPassed,
		CommitSha:    adm.CommitSHA,
		CreatedAt:    adm.CreatedAt,
		Id:           adm.ID,
		RepoName:     adm.RepoName,
		SessionId:    adm.SessionID,
		SpecId:       adm.SpecID,
		SpecSha256:   adm.SpecSHA256,
	}
	resp, err := hc.RecordAdmissionWithResponse(ctx, body)
	if err != nil {
		return err
	}
	if resp.StatusCode() >= 400 {
		return fmt.Errorf("post admission HTTP %d", resp.StatusCode())
	}
	return nil
}

func (d *Daemon) lookupContextHints(ctx context.Context, query string) ([]ContextHint, error) {
	if d.cfg.IsLocalMode() || strings.TrimSpace(d.cfg.ControlPlaneURL) == "" || strings.TrimSpace(query) == "" {
		return nil, nil
	}
	hc, err := d.hubClient()
	if err != nil {
		return nil, err
	}
	resp, err := hc.SearchContextWithResponse(ctx, &hubclient.SearchContextParams{
		Q:     query,
		Limit: new(int64(3)),
	})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode() >= 400 {
		return nil, fmt.Errorf("lookup context HTTP %d", resp.StatusCode())
	}
	if resp.JSON200 == nil || resp.JSON200.Hits == nil {
		return nil, nil
	}
	hits := make([]ContextHint, 0, len(*resp.JSON200.Hits))
	for _, h := range *resp.JSON200.Hits {
		hits = append(hits, ContextHint{
			Title:     h.Title,
			VikingURI: h.VikingUri,
			Zone:      h.Zone,
		})
	}
	return hits, nil
}

// checkHubUpdates выполняет легкий опрос метаданных control-plane (без эмбеддингов Ollama)
// для обнаружения новых утвержденных решений и обновленных спецификаций на BeforeTurn.
func (d *Daemon) checkHubUpdates(ctx context.Context, _ SessionBinding) (*HubSnapshot, error) {
	if d.cfg.IsLocalMode() || strings.TrimSpace(d.cfg.ControlPlaneURL) == "" {
		return nil, nil
	}
	hc, err := d.hubClient()
	if err != nil {
		return nil, err
	}
	snap := &HubSnapshot{}

	specsResp, err := hc.ListSpecsWithResponse(ctx)
	if err != nil {
		return nil, err
	}
	if specsResp.StatusCode() >= 400 {
		return nil, fmt.Errorf("GET /api/v1/specs HTTP %d", specsResp.StatusCode())
	}
	if specsResp.JSON200 != nil && specsResp.JSON200.Specs != nil {
		for _, sp := range *specsResp.JSON200.Specs {
			snap.Specs = append(snap.Specs, HubSpecDigest{
				Slug:           sp.Slug,
				Status:         sp.Status,
				Revision:       sp.Revision,
				ApprovedSHA256: hubclient.DerefString(sp.ApprovedSha256),
				CurrentSHA256:  sp.CurrentSha256,
			})
		}
	}

	propsResp, err := hc.ListProposalsWithResponse(ctx, &hubclient.ListProposalsParams{
		Status: new("approved"),
	})
	if err == nil && propsResp.StatusCode() < 400 && propsResp.JSON200 != nil && propsResp.JSON200.Proposals != nil {
		for _, p := range *propsResp.JSON200.Proposals {
			snap.ApprovedProposals = append(snap.ApprovedProposals, HubProposalDigest{
				ID:         p.Id,
				Kind:       p.Kind,
				Title:      p.Title,
				BlobSHA256: p.BlobSha256,
			})
		}
	}
	return snap, nil
}

func (d *Daemon) fetchContextPack(ctx context.Context, sess SessionBinding) ([]ContextMaterial, error) {
	if d.cfg.IsLocalMode() || strings.TrimSpace(d.cfg.ControlPlaneURL) == "" {
		return nil, nil
	}
	query := buildContextPackQuery(sess)
	if query == "" && strings.TrimSpace(sess.SpecSlug) == "" {
		return nil, nil
	}
	hc, err := d.hubClient()
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	resp, err := hc.AssembleContextPackWithResponse(reqCtx, hubclient.AssembleContextPackJSONRequestBody{
		Query:    new(query),
		SpecSlug: new(strings.TrimSpace(sess.SpecSlug)),
		Limit:    new(int64(8)),
		MaxBytes: new(int64(65536)),
	})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode() >= 400 {
		return nil, fmt.Errorf("fetch context pack HTTP %d", resp.StatusCode())
	}
	if resp.JSON200 == nil || resp.JSON200.Materials == nil || len(*resp.JSON200.Materials) == 0 {
		return nil, nil
	}
	mats := make([]ContextMaterial, 0, len(*resp.JSON200.Materials))
	for _, m := range *resp.JSON200.Materials {
		mats = append(mats, ContextMaterial{
			Ref:       m.MaterialId,
			Title:     m.Title,
			Source:    fmt.Sprintf("%s (%s)", m.Zone, m.Reason),
			VikingURI: m.VikingUri,
			SHA256:    m.BlobSha256,
			Body:      m.BodyText,
		})
	}
	return mats, nil
}

func buildContextPackQuery(sess SessionBinding) string {
	var parts []string
	if s := strings.TrimSpace(sess.SpecSlug); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(sess.SpecTitle); s != "" && !strings.EqualFold(s, sess.SpecSlug) {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(sess.TaskTitle); s != "" {
		parts = append(parts, s)
	}
	for _, name := range listActiveOpenSpecChanges(sess.WorktreeRoot) {
		raw, err := os.ReadFile(filepath.Join(sess.WorktreeRoot, "openspec", "changes", name, "proposal.md"))
		if err != nil {
			continue
		}
		for line := range strings.SplitSeq(string(raw), "\n") {
			line = strings.TrimSpace(strings.TrimLeft(line, "#"))
			if line != "" {
				parts = append(parts, line)
				break
			}
		}
		break
	}
	if len(parts) == 0 {
		if repo := strings.TrimSpace(sess.RepoName); repo != "" {
			parts = append(parts, repo)
		} else if sess.WorktreeRoot != "" {
			if base := strings.TrimSpace(filepath.Base(sess.WorktreeRoot)); base != "" && base != "." && base != string(filepath.Separator) {
				parts = append(parts, base)
			}
		}
	}
	return strings.TrimSpace(strings.Join(parts, " "))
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
