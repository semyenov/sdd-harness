package backup

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// StatusSnapshot описывает текущее состояние автоматических бэкапов для /health и API.
type StatusSnapshot struct {
	Enabled          bool       `json:"backup_enabled"`
	Status           string     `json:"backup_status"` // ok | stale | error | none
	LastBackupAt     *time.Time `json:"last_backup_at,omitempty"`
	LastBackupSHA256 string     `json:"last_backup_sha256,omitempty"`
	LastError        string     `json:"last_error,omitempty"`
}

// ManagerConfig задает параметры серверного менеджера бэкапов в ctx-serve.
type ManagerConfig struct {
	DSN             string
	Dir             string
	Interval        time.Duration
	CommandTimeout  time.Duration
	KeepLast        int
	RetentionDays   int
	SchemaVersionFn func(ctx context.Context) (int64, error)
	Runner          Runner
	Logger          *slog.Logger
	Now             func() time.Time
}

// Manager управляет периодическим и ручным резервным копированием внутри ctx-serve.
type Manager struct {
	cfg ManagerConfig

	opMu sync.Mutex // сериализует операции create/prune

	mu        sync.RWMutex
	lastAt    *time.Time
	lastSHA   string
	lastError string
}

// NewManager создает серверный менеджер бэкапов и подгружает состояние последнего бэкапа с диска.
func NewManager(cfg ManagerConfig) *Manager {
	if cfg.Interval <= 0 {
		cfg.Interval = 24 * time.Hour
	}
	if cfg.CommandTimeout <= 0 {
		cfg.CommandTimeout = DefaultCommandTimeout
	}
	if cfg.KeepLast <= 0 {
		cfg.KeepLast = 7
	}
	if cfg.RetentionDays <= 0 {
		cfg.RetentionDays = 30
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	m := &Manager{cfg: cfg}
	m.refreshFromDisk()
	return m
}

func (m *Manager) refreshFromDisk() {
	entries, err := List(m.cfg.Dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.Valid && e.Manifest != nil {
			t := e.Manifest.CreatedAt.UTC()
			m.mu.Lock()
			m.lastAt = &t
			m.lastSHA = e.Manifest.SHA256
			m.mu.Unlock()
			return
		}
	}
}

// CreateNow создает резервную копию немедленно и обновляет статус.
func (m *Manager) CreateNow(ctx context.Context) (*Manifest, string, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
	}

	manifest, manifestPath, err := Create(ctx, CreateOptions{
		DSN:             m.cfg.DSN,
		Dir:             m.cfg.Dir,
		CommandTimeout:  m.cfg.CommandTimeout,
		SchemaVersionFn: m.cfg.SchemaVersionFn,
		Runner:          m.cfg.Runner,
		Now:             m.cfg.Now,
	})
	m.mu.Lock()
	if err != nil {
		m.lastError = err.Error()
		m.mu.Unlock()
		return nil, "", err
	}
	t := manifest.CreatedAt.UTC()
	m.lastAt = &t
	m.lastSHA = manifest.SHA256
	m.lastError = ""
	m.mu.Unlock()
	return manifest, manifestPath, nil
}

// List возвращает список резервных копий из каталога менеджера.
func (m *Manager) List() ([]BackupEntry, error) {
	return List(m.cfg.Dir)
}

// PruneNow выполняет ротацию бэкапов согласно политике (или переопределенным параметрам).
func (m *Manager) PruneNow(keepLast, retentionDays int, dryRun bool) (*PruneResult, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	if keepLast <= 0 {
		keepLast = m.cfg.KeepLast
	}
	if retentionDays <= 0 {
		retentionDays = m.cfg.RetentionDays
	}
	return Prune(m.cfg.Dir, PrunePolicy{
		KeepLast:      keepLast,
		RetentionDays: retentionDays,
		DryRun:        dryRun,
		Now:           m.cfg.Now,
	})
}

// Status возвращает текущий снимок состояния бэкапов для /health.
func (m *Manager) Status() StatusSnapshot {
	m.mu.RLock()
	lastAt := m.lastAt
	lastSHA := m.lastSHA
	lastErr := m.lastError
	m.mu.RUnlock()

	snap := StatusSnapshot{
		Enabled:          true,
		LastBackupAt:     lastAt,
		LastBackupSHA256: lastSHA,
		LastError:        lastErr,
	}
	if lastErr != "" {
		snap.Status = "error"
		return snap
	}
	if lastAt == nil {
		snap.Status = "none"
		return snap
	}
	now := defaultNow(m.cfg.Now)
	staleThreshold := max(m.cfg.Interval+m.cfg.Interval/2, 2*time.Hour)
	if now.Sub(*lastAt) > staleThreshold {
		snap.Status = "stale"
		return snap
	}
	snap.Status = "ok"
	return snap
}

// Start запускает фоновый планировщик бэкапов и ротации до отмены ctx.
func (m *Manager) Start(ctx context.Context) {
	ticker := time.NewTicker(m.cfg.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			manifest, _, err := m.CreateNow(ctx)
			if err != nil {
				m.cfg.Logger.Error("scheduled postgres backup failed", "err", err)
				continue
			}
			m.cfg.Logger.Info("scheduled postgres backup created", "backup_id", manifest.BackupID, "sha256", manifest.SHA256, "size_bytes", manifest.SizeBytes)
			if res, pErr := m.PruneNow(m.cfg.KeepLast, m.cfg.RetentionDays, false); pErr != nil {
				m.cfg.Logger.Warn("scheduled postgres backup prune failed", "err", pErr)
			} else if len(res.Deleted) > 0 {
				m.cfg.Logger.Info("scheduled postgres backup prune completed", "deleted", len(res.Deleted), "kept", len(res.Kept))
			}
		}
	}
}
