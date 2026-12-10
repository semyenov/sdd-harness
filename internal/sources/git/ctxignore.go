package gitsource

import (
	"context"

	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func loadCtxIgnoreFromCommit(ctx context.Context, repoPath, commitSHA string) *openspec.CtxIgnore {
	rawIgnore, err := gitOut(ctx, repoPath, "show", commitSHA+":.ctxignore")
	if err != nil {
		return nil
	}
	return openspec.ParseCtxIgnore(rawIgnore)
}
