package ctxclient

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

// ResolveBaseBranch детерминированно определяет базовую ветку репозитория в порядке приоритета:
// 1) явный параметр explicit (--base),
// 2) поле base_branch из openspec/config.yaml,
// 3) символическая ссылка refs/remotes/origin/HEAD,
// 4) локальные ветки develop, main, master.
func ResolveBaseBranch(ctx context.Context, repoDir, explicit string) (string, error) {
	dir := strings.TrimSpace(repoDir)
	if dir == "" {
		dir = "."
	}
	absDir := canonicalPath(dir)

	if ref := strings.TrimSpace(explicit); ref != "" {
		if _, stderr, err := runGit(ctx, absDir, "rev-parse", "--verify", "--quiet", ref); err != nil {
			return "", fmt.Errorf("базовая ссылка %q не найдена: %w: %s", ref, err, strings.TrimSpace(stderr))
		}
		return ref, nil
	}

	cfg, err := openspec.LoadConfig(absDir)
	if err != nil {
		return "", fmt.Errorf("чтение openspec/config.yaml: %w", err)
	}
	if cfg != nil && cfg.BaseBranch != "" {
		if _, _, vErr := runGit(ctx, absDir, "rev-parse", "--verify", "--quiet", cfg.BaseBranch); vErr == nil {
			return cfg.BaseBranch, nil
		}
		remoteRef := "origin/" + cfg.BaseBranch
		if _, _, vErr := runGit(ctx, absDir, "rev-parse", "--verify", "--quiet", remoteRef); vErr == nil {
			return remoteRef, nil
		}
		return "", fmt.Errorf("указанная в openspec/config.yaml базовая ветка %q не найдена в git", cfg.BaseBranch)
	}

	if out, _, sErr := runGit(ctx, absDir, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); sErr == nil {
		if s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(out), "origin/")); s != "" {
			if _, _, vErr := runGit(ctx, absDir, "rev-parse", "--verify", "--quiet", s); vErr == nil {
				return s, nil
			}
			remoteRef := "origin/" + s
			if _, _, vErr := runGit(ctx, absDir, "rev-parse", "--verify", "--quiet", remoteRef); vErr == nil {
				return remoteRef, nil
			}
		}
	}

	for _, candidate := range []string{"develop", "main", "master"} {
		if _, _, vErr := runGit(ctx, absDir, "rev-parse", "--verify", "--quiet", candidate); vErr == nil {
			return candidate, nil
		}
	}

	return "", errors.New("не удалось автоматически определить базовую ветку (develop, main или master); укажите base_branch в openspec/config.yaml или флаг --base <ref>")
}

func isProtectedBaseBranch(ctx context.Context, absDir, branch string) bool {
	b := strings.TrimSpace(branch)
	if b == "" {
		return false
	}
	if b == "main" || b == "master" {
		return true
	}
	if base, err := ResolveBaseBranch(ctx, absDir, ""); err == nil {
		base = strings.TrimPrefix(strings.TrimSpace(base), "origin/")
		if b == base {
			return true
		}
	}
	return false
}
