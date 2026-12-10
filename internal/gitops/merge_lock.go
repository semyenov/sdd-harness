package gitops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

const (
	// DefaultMergeLockTimeout ограничивает ожидание блокировки слияния репозитория при параллельном finish --merge.
	DefaultMergeLockTimeout = 30 * time.Second
	mergeLockFileName       = "sdd-merge.lock"
	mergeLockRetryDelay     = 25 * time.Millisecond
)

// RepoMergeLock представляет эксклюзивную кросс-worktree блокировку слияния репозитория (gofrs/flock).
type RepoMergeLock struct {
	lock *flock.Flock
	path string
}

// Path возвращает путь к файлу блокировки (<git-common-dir>/sdd-merge.lock).
func (l *RepoMergeLock) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

// Release освобождает файловую блокировку без удаления файла (исключает unlink-гонку POSIX).
func (l *RepoMergeLock) Release() error {
	if l == nil || l.lock == nil {
		return nil
	}
	fl := l.lock
	l.lock = nil
	return fl.Unlock()
}

// ResolveGitCommonDir определяет общий каталог .git репозитория для главного и всех связанных worktree.
func ResolveGitCommonDir(ctx context.Context, repoDir string) (string, error) {
	stdout, stderr, err := RunReadOnly(ctx, repoDir, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", fmt.Errorf("git rev-parse --git-common-dir: %w (%s)", err, strings.TrimSpace(stderr))
	}
	raw := strings.TrimSpace(stdout)
	if raw == "" {
		return "", errors.New("git rev-parse --git-common-dir вернул пустой путь")
	}
	if !filepath.IsAbs(raw) {
		raw = filepath.Join(repoDir, raw)
	}
	return filepath.Clean(raw), nil
}

// AcquireRepoMergeLock захватывает эксклюзивную блокировку <git-common-dir>/sdd-merge.lock с учетом ctx и timeout.
func AcquireRepoMergeLock(ctx context.Context, repoDir, branch string, timeout time.Duration) (*RepoMergeLock, error) {
	if timeout <= 0 {
		timeout = DefaultMergeLockTimeout
	}
	commonDir, err := ResolveGitCommonDir(ctx, repoDir)
	if err != nil {
		return nil, err
	}
	lockPath := filepath.Join(commonDir, mergeLockFileName)
	fl := flock.New(lockPath)

	lockCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	locked, err := fl.TryLockContext(lockCtx, mergeLockRetryDelay)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("ожидание блокировки слияния репозитория %s отменено: %w", lockPath, ctx.Err())
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("не удалось получить блокировку слияния репозитория %s за %s (другой worktree выполняет слияние)", lockPath, timeout)
		}
		return nil, fmt.Errorf("не удалось получить блокировку слияния репозитория %s: %w", lockPath, err)
	}
	if !locked {
		return nil, fmt.Errorf("не удалось получить блокировку слияния репозитория %s за %s (другой worktree выполняет слияние)", lockPath, timeout)
	}

	meta, _ := json.Marshal(struct {
		PID        int    `json:"pid"`
		Branch     string `json:"branch,omitempty"`
		AcquiredAt string `json:"acquired_at"`
	}{
		PID:        os.Getpid(),
		Branch:     strings.TrimSpace(branch),
		AcquiredAt: time.Now().UTC().Format(time.RFC3339Nano),
	})
	_ = os.WriteFile(lockPath, append(meta, '\n'), 0o600)
	return &RepoMergeLock{lock: fl, path: lockPath}, nil
}
