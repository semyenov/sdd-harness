package ctxclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	// DefaultMergeLockTimeout ограничивает ожидание блокировки слияния репозитория при параллельном finish --merge.
	DefaultMergeLockTimeout = 30 * time.Second
	mergeLockFileName       = "sdd-merge.lock"
)

// RepoMergeLock представляет эксклюзивную кросс-worktree блокировку слияния репозитория (POSIX flock).
type RepoMergeLock struct {
	file *os.File
	path string
}

// Path возвращает путь к файлу блокировки (<git-common-dir>/sdd-merge.lock).
func (l *RepoMergeLock) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

// Release освобождает flock и закрывает дескриптор без удаления файла (исключает unlink-гонку POSIX).
func (l *RepoMergeLock) Release() error {
	if l == nil || l.file == nil {
		return nil
	}
	f := l.file
	l.file = nil
	unlockErr := syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	closeErr := f.Close()
	if unlockErr != nil {
		return unlockErr
	}
	return closeErr
}

// ResolveGitCommonDir определяет общий каталог .git репозитория для главного и всех связанных worktree.
func ResolveGitCommonDir(ctx context.Context, repoDir string) (string, error) {
	stdout, stderr, err := runGit(ctx, repoDir, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", fmt.Errorf("git rev-parse --git-common-dir: %w (%s)", err, strings.TrimSpace(stderr))
	}
	raw := strings.TrimSpace(stdout)
	if raw == "" {
		return "", fmt.Errorf("git rev-parse --git-common-dir вернул пустой путь")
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
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("не удалось открыть файл блокировки слияния %s: %w", lockPath, err)
	}

	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()

	for {
		lockErr := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if lockErr == nil {
			meta, _ := json.Marshal(struct {
				PID        int    `json:"pid"`
				Branch     string `json:"branch,omitempty"`
				AcquiredAt string `json:"acquired_at"`
			}{
				PID:        os.Getpid(),
				Branch:     strings.TrimSpace(branch),
				AcquiredAt: time.Now().UTC().Format(time.RFC3339Nano),
			})
			_ = f.Truncate(0)
			_, _ = f.Seek(0, 0)
			_, _ = f.Write(append(meta, '\n'))
			return &RepoMergeLock{file: f, path: lockPath}, nil
		}
		if !errors.Is(lockErr, syscall.EWOULDBLOCK) && !errors.Is(lockErr, syscall.EAGAIN) && !errors.Is(lockErr, syscall.EINTR) {
			_ = f.Close()
			return nil, fmt.Errorf("не удалось получить блокировку слияния репозитория %s: %w", lockPath, lockErr)
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, fmt.Errorf("не удалось получить блокировку слияния репозитория %s за %s (другой worktree выполняет слияние)", lockPath, timeout)
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, fmt.Errorf("ожидание блокировки слияния репозитория %s отменено: %w", lockPath, ctx.Err())
		case <-ticker.C:
		}
	}
}
