package openviking

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

const (
	WatchdogStateDisabled = "disabled"
	WatchdogStateOK       = "ok"
	WatchdogStateHealing  = "healing"
	WatchdogStateStale    = "stale"
	WatchdogStateDegraded = "degraded"

	defaultWatchdogInterval     = 5 * time.Minute
	defaultWatchdogHealCooldown = 2 * time.Minute
	defaultWatchdogBatchSize    = 50
	defaultWatchdogCheckTimeout = 30 * time.Second
	defaultWatchdogHealTimeout  = 2 * time.Minute
	defaultWatchdogWaitTimeout  = 30 * time.Second
)

// WatchdogMaterial представляет минимальную проекцию активного материала из PostgreSQL,
// достаточную для проверки присутствия и восстановления в OpenViking.
type WatchdogMaterial struct {
	ID            string
	VikingURI     string
	Title         string
	BodyText      string
	Zone          string
	SourceVersion string
	Provenance    map[string]any
}

// MaterialLister загружает активные материалы из PostgreSQL для сверки с OpenViking.
type MaterialLister interface {
	ListActiveMaterialsForWatchdog(ctx context.Context) ([]WatchdogMaterial, error)
}

// ContentSanitizer выполняет fail-closed сканирование секретов и маскирование PII перед публикацией.
type ContentSanitizer func(raw string) (sanitized string, blocked bool, ruleID string)

// WatchdogConfig задает параметры фонового контроллера самовосстановления OpenViking.
type WatchdogConfig struct {
	Interval       time.Duration
	HealCooldown   time.Duration
	BatchSize      int
	CheckTimeout   time.Duration
	HealTimeout    time.Duration
	StaleThreshold time.Duration
	Logger         *slog.Logger
	Now            func() time.Time
}

// WatchdogStatus отражает потокобезопасный снимок состояния Auto-Heal Watchdog для /health и диагностики.
type WatchdogStatus struct {
	Enabled           bool       `json:"enabled"`
	State             string     `json:"state"`
	LastCheckAt       *time.Time `json:"last_check_at,omitempty"`
	LastHealAt        *time.Time `json:"last_heal_at,omitempty"`
	ExpectedMaterials int        `json:"expected_materials"`
	IndexedMaterials  int        `json:"indexed_materials"`
	MissingMaterials  int        `json:"missing_materials"`
	BlockedMaterials  int        `json:"blocked_materials,omitempty"`
	LastError         string     `json:"last_error,omitempty"`
}

// Watchdog периодически сверяет индекс OpenViking с активными материалами PostgreSQL
// и при обнаружении расхождений автоматически восстанавливает отсутствующие ресурсы.
type Watchdog struct {
	cfg       WatchdogConfig
	lister    MaterialLister
	ov        Publisher
	sanitizer ContentSanitizer
	logger    *slog.Logger
	nowFn     func() time.Time

	runMu    sync.Mutex
	statusMu sync.RWMutex
	status   WatchdogStatus
}

// NewWatchdog создает Auto-Heal Watchdog с безопасными значениями по умолчанию.
func NewWatchdog(cfg WatchdogConfig, lister MaterialLister, ov Publisher, sanitizer ContentSanitizer) *Watchdog {
	enabled := cfg.Interval > 0 && ov != nil && lister != nil
	if cfg.HealCooldown <= 0 {
		cfg.HealCooldown = defaultWatchdogHealCooldown
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = defaultWatchdogBatchSize
	}
	if cfg.CheckTimeout <= 0 {
		cfg.CheckTimeout = defaultWatchdogCheckTimeout
	}
	if cfg.HealTimeout <= 0 {
		cfg.HealTimeout = defaultWatchdogHealTimeout
	}
	if cfg.StaleThreshold <= 0 {
		base := cfg.Interval
		if base <= 0 {
			base = defaultWatchdogInterval
		}
		cfg.StaleThreshold = 3 * base
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	initialState := WatchdogStateDisabled
	if enabled {
		initialState = WatchdogStateOK
	}
	return &Watchdog{
		cfg:       cfg,
		lister:    lister,
		ov:        ov,
		sanitizer: sanitizer,
		logger:    logger,
		nowFn:     nowFn,
		status: WatchdogStatus{
			Enabled: enabled,
			State:   initialState,
		},
	}
}

// Start запускает фоновый цикл проверок и самовосстановления до отмены ctx.
func (w *Watchdog) Start(ctx context.Context) {
	if !w.status.Enabled {
		return
	}
	w.RunOnce(ctx)

	ticker := time.NewTicker(w.cfg.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.RunOnce(ctx)
		}
	}
}

// Status возвращает потокобезопасный снимок состояния watchdog с учетом контроля свежести.
func (w *Watchdog) Status() WatchdogStatus {
	w.statusMu.RLock()
	st := w.status
	w.statusMu.RUnlock()

	if st.Enabled && st.State == WatchdogStateOK && st.LastCheckAt != nil {
		if w.nowFn().Sub(*st.LastCheckAt) > w.cfg.StaleThreshold {
			st.State = WatchdogStateStale
		}
	}
	return st
}

// RunOnce выполняет один цикл проверки консистентности и при необходимости самовосстановления.
// Защищен single-flight mutex: параллельные вызовы безопасно пропускаются.
func (w *Watchdog) RunOnce(ctx context.Context) {
	if !w.status.Enabled {
		return
	}
	if !w.runMu.TryLock() {
		return
	}
	defer w.runMu.Unlock()

	checkCtx, cancelCheck := context.WithTimeout(ctx, w.cfg.CheckTimeout)
	defer cancelCheck()

	if err := w.ov.Health(checkCtx); err != nil {
		w.recordDegraded(sanitizeWatchdogError("health", err))
		return
	}

	rawMaterials, err := w.lister.ListActiveMaterialsForWatchdog(checkCtx)
	if err != nil {
		w.recordDegraded(sanitizeWatchdogError("list_materials", err))
		return
	}

	materials := make([]WatchdogMaterial, 0, len(rawMaterials))
	for _, m := range rawMaterials {
		if validateResourceURI(m.VikingURI, false) == nil {
			materials = append(materials, m)
		}
	}

	now := w.nowFn()
	if len(materials) == 0 {
		w.statusMu.Lock()
		w.status.State = WatchdogStateOK
		w.status.LastCheckAt = &now
		w.status.ExpectedMaterials = 0
		w.status.IndexedMaterials = 0
		w.status.MissingMaterials = 0
		w.status.LastError = ""
		w.statusMu.Unlock()
		return
	}

	missing, indexedCount, err := w.findMissingMaterials(checkCtx, materials)
	if err != nil {
		w.recordDegraded(sanitizeWatchdogError("inspect", err))
		return
	}

	needsReindex := false
	if cm, ok := w.ov.(ConsistencyManager); ok {
		report, cErr := cm.CheckConsistency(checkCtx, "viking://resources")
		if cErr != nil {
			w.logger.Warn("openviking watchdog consistency check failed", "err", sanitizeWatchdogError("consistency", cErr))
		} else if report != nil && !report.Consistent {
			needsReindex = true
		}
	}

	if len(missing) == 0 && !needsReindex {
		w.statusMu.Lock()
		w.status.State = WatchdogStateOK
		w.status.LastCheckAt = &now
		w.status.ExpectedMaterials = len(materials)
		w.status.IndexedMaterials = indexedCount
		w.status.MissingMaterials = 0
		w.status.LastError = ""
		w.statusMu.Unlock()
		return
	}

	w.statusMu.Lock()
	w.status.LastCheckAt = &now
	w.status.ExpectedMaterials = len(materials)
	w.status.IndexedMaterials = indexedCount
	w.status.MissingMaterials = len(missing)
	lastHealAt := w.status.LastHealAt
	if lastHealAt != nil && now.Sub(*lastHealAt) < w.cfg.HealCooldown {
		w.status.State = WatchdogStateDegraded
		w.status.LastError = "heal_cooldown_active"
		w.statusMu.Unlock()
		return
	}
	w.status.State = WatchdogStateHealing
	w.status.LastError = ""
	w.statusMu.Unlock()

	w.heal(ctx, missing, materials, needsReindex)
}

func normalizeWatchdogURI(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

func (w *Watchdog) findMissingMaterials(ctx context.Context, materials []WatchdogMaterial) ([]WatchdogMaterial, int, error) {
	browser, ok := w.ov.(Browser)
	if !ok {
		return nil, len(materials), nil
	}

	present := make(map[string]struct{}, len(materials))
	dirCount := 0
	entries, err := browser.Tree(ctx, "viking://resources/")
	if err == nil {
		for _, e := range entries {
			if e.IsDir {
				dirCount++
				continue
			}
			if norm := normalizeWatchdogURI(e.URI); norm != "" {
				present[norm] = struct{}{}
			}
		}
		// Защита от урезанного Tree (например, дефолтный лимит глубины сервера):
		// если каталоги есть, но листовых файлов 0 -- пробуем Glob, затем пробный Stat.
		if len(present) == 0 && dirCount > 0 && len(materials) > 0 {
			if globURIs, gErr := browser.Glob(ctx, "viking://resources", "**/*"); gErr == nil {
				for _, u := range globURIs {
					if norm := normalizeWatchdogURI(u); norm != "" {
						present[norm] = struct{}{}
					}
				}
			}
			if len(present) == 0 {
				if st, statErr := browser.Stat(ctx, materials[0].VikingURI); statErr == nil && st != nil {
					return nil, 0, errors.New("openviking tree truncated: directories present without leaf files")
				}
			}
		}
	} else {
		// Fallback на поштучный Stat, если Tree недоступен или вернул ошибку.
		for _, m := range materials {
			st, statErr := browser.Stat(ctx, m.VikingURI)
			if statErr == nil && st != nil {
				present[normalizeWatchdogURI(m.VikingURI)] = struct{}{}
				continue
			}
			if statErr != nil && !isNotFoundErr(statErr) {
				return nil, 0, statErr
			}
		}
	}

	var missing []WatchdogMaterial
	indexed := 0
	for _, m := range materials {
		if _, exists := present[normalizeWatchdogURI(m.VikingURI)]; exists {
			indexed++
		} else {
			missing = append(missing, m)
		}
	}
	return missing, indexed, nil
}

func (w *Watchdog) heal(ctx context.Context, missing, allMaterials []WatchdogMaterial, needsReindex bool) {
	if w.sanitizer == nil {
		w.recordDegraded("secret_scanner_unavailable")
		return
	}

	healCtx, cancel := context.WithTimeout(ctx, w.cfg.HealTimeout)
	defer cancel()

	startedAt := w.nowFn()
	var toPublish []BatchResource
	blockedCount := 0

	for _, m := range missing {
		sanitized, blocked, ruleID := w.sanitizer(m.BodyText)
		if blocked {
			blockedCount++
			w.logger.Warn("openviking watchdog skipped material blocked by secret scanner",
				"material_id", m.ID,
				"rule_id", sanitizeErrorToken(ruleID),
			)
			continue
		}
		toPublish = append(toPublish, BatchResource{
			URI:      m.VikingURI,
			Title:    m.Title,
			Markdown: sanitized,
			Meta:     m.Provenance,
		})
	}

	publishedCount := 0
	var pubErr error
	if len(toPublish) > 0 {
		publishedCount, pubErr = w.publishBatches(healCtx, toPublish)
	}

	if pubErr == nil && len(allMaterials) > 0 {
		dirEntries := make([]DirectoryEntry, 0, len(allMaterials))
		for _, m := range allMaterials {
			dirEntries = append(dirEntries, DirectoryEntry{
				URI:           m.VikingURI,
				Title:         m.Title,
				Zone:          m.Zone,
				SourceVersion: m.SourceVersion,
			})
		}
		if ovErr := PublishDirectoryOverviews(healCtx, w.ov, dirEntries); ovErr != nil {
			w.logger.Warn("openviking watchdog directory overviews update failed", "err", sanitizeWatchdogError("overviews", ovErr))
		}
	}

	if pubErr == nil && needsReindex {
		if cm, ok := w.ov.(ConsistencyManager); ok {
			if _, rErr := cm.Reindex(healCtx, "viking://resources", ReindexOptions{Wait: false}); rErr != nil {
				pubErr = rErr
			}
		}
	}

	if pubErr == nil {
		if waiter, ok := w.ov.(SyncWaiter); ok {
			waitCtx, cancelWait := context.WithTimeout(healCtx, defaultWatchdogWaitTimeout)
			_, _ = waiter.WaitProcessed(waitCtx)
			cancelWait()
		}
	}

	finishedAt := w.nowFn()
	w.statusMu.Lock()
	w.status.LastHealAt = &finishedAt
	w.status.BlockedMaterials = blockedCount
	if pubErr != nil {
		w.status.State = WatchdogStateDegraded
		w.status.LastError = sanitizeWatchdogError("heal", pubErr)
		w.status.IndexedMaterials += publishedCount
		if w.status.MissingMaterials >= publishedCount {
			w.status.MissingMaterials -= publishedCount
		}
	} else {
		w.status.State = WatchdogStateOK
		w.status.LastError = ""
		w.status.IndexedMaterials += publishedCount
		w.status.MissingMaterials = blockedCount
	}
	w.statusMu.Unlock()

	w.logger.Info("openviking watchdog heal finished",
		"published", publishedCount,
		"blocked", blockedCount,
		"reindex", needsReindex,
		"duration_ms", finishedAt.Sub(startedAt).Milliseconds(),
		"ok", pubErr == nil,
	)
}

func (w *Watchdog) publishBatches(ctx context.Context, items []BatchResource) (int, error) {
	batchSize := w.cfg.BatchSize
	if batchSize <= 0 {
		batchSize = defaultWatchdogBatchSize
	}
	published := 0
	if batchPub, ok := w.ov.(BatchPublisher); ok {
		for start := 0; start < len(items); start += batchSize {
			end := min(start+batchSize, len(items))
			chunk := items[start:end]
			if err := batchPub.BatchPutResources(ctx, "viking://resources", chunk); err != nil {
				return published, err
			}
			published += len(chunk)
		}
		return published, nil
	}
	for _, it := range items {
		if err := w.ov.PutResource(ctx, it.URI, it.Title, it.Markdown, it.Meta); err != nil {
			return published, err
		}
		published++
	}
	return published, nil
}

func (w *Watchdog) recordDegraded(reason string) {
	w.statusMu.Lock()
	w.status.State = WatchdogStateDegraded
	w.status.LastError = reason
	w.statusMu.Unlock()
}

func sanitizeWatchdogError(op string, err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, ErrUnavailable):
		return op + ": unavailable"
	case errors.Is(err, ErrPathBusy):
		return op + ": path_busy"
	case errors.Is(err, ErrNotFound):
		return op + ": not_found"
	case errors.Is(err, ErrInvalidURI):
		return op + ": invalid_uri"
	case errors.Is(err, context.DeadlineExceeded):
		return op + ": timeout"
	case errors.Is(err, context.Canceled):
		return op + ": canceled"
	default:
		return fmt.Sprintf("%s: error (%s)", op, strings.TrimSpace(sanitizeErrorToken("internal")))
	}
}
