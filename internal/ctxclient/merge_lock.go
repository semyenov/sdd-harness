package ctxclient

import (
	"context"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/gitops"
)

// DefaultMergeLockTimeout ограничивает ожидание блокировки слияния репозитория при параллельном finish --merge.
const DefaultMergeLockTimeout = gitops.DefaultMergeLockTimeout

// RepoMergeLock представляет эксклюзивную кросс-worktree блокировку слияния репозитория (POSIX flock).
type RepoMergeLock = gitops.RepoMergeLock

// ResolveGitCommonDir определяет общий каталог .git репозитория для главного и всех связанных worktree.
func ResolveGitCommonDir(ctx context.Context, repoDir string) (string, error) {
	return gitops.ResolveGitCommonDir(ctx, repoDir)
}

// AcquireRepoMergeLock захватывает эксклюзивную блокировку <git-common-dir>/sdd-merge.lock с учетом ctx и timeout.
func AcquireRepoMergeLock(ctx context.Context, repoDir, branch string, timeout time.Duration) (*RepoMergeLock, error) {
	return gitops.AcquireRepoMergeLock(ctx, repoDir, branch, timeout)
}
