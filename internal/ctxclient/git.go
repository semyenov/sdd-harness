package ctxclient

import (
	"context"

	"github.com/sdd-harness/sdd-harness/internal/gitops"
)

// GitFileStatus представляет одну запись из `git status --porcelain=v1`.
type GitFileStatus = gitops.FileStatus

// MergeTreeResult сохраняет результат предпросмотра конфликтов read-only команды `git merge-tree --write-tree`.
type MergeTreeResult = gitops.MergeTreeResult

func runGit(ctx context.Context, dir string, args ...string) (string, string, error) {
	return gitops.Run(ctx, dir, args...)
}

// GitCurrentBranch возвращает имя текущей ветки или HEAD в состоянии detached.
func GitCurrentBranch(ctx context.Context, dir string) (string, error) {
	return gitops.CurrentBranch(ctx, dir)
}

// GitHeadSHA возвращает SHA текущего коммита HEAD.
func GitHeadSHA(ctx context.Context, dir string) (string, error) {
	return gitops.HeadSHA(ctx, dir)
}

// GitStatus разбирает вывод статуса Git с разделителем NUL, чтобы пути можно было передавать обратно в Git без искажений.
func GitStatus(ctx context.Context, dir string) ([]GitFileStatus, error) {
	return gitops.Status(ctx, dir)
}

// GitDiff возвращает unified diff для отслеживаемого файла (с откатом на staged diff)
// или предпросмотр для неотслеживаемого файла.
func GitDiff(ctx context.Context, dir, filePath string) (string, error) {
	return gitops.Diff(ctx, dir, filePath)
}

// GitCommit индексирует файлы (все при stageAll=true или явно указанные пути) и создает коммит.
func GitCommit(ctx context.Context, dir string, stageAll bool, paths []string, message string) (string, error) {
	return gitops.Commit(ctx, dir, stageAll, paths, message)
}

// GitMergeTreeCheck выполняет read-only проверку `git merge-tree --write-tree <base> HEAD`.
func GitMergeTreeCheck(ctx context.Context, dir, baseRef string) (*MergeTreeResult, error) {
	return gitops.MergeTreeCheck(ctx, dir, baseRef)
}

// GitMergeTreeCheckRefs выполняет read-only проверку `git merge-tree --write-tree <base> <head>`
// без изменения рабочего дерева и индекса.
func GitMergeTreeCheckRefs(ctx context.Context, dir, baseRef, headRef string) (*MergeTreeResult, error) {
	return gitops.MergeTreeCheckRefs(ctx, dir, baseRef, headRef)
}

func isGitAncestor(ctx context.Context, dir, ancestorRef, descendantRef string) bool {
	return gitops.IsAncestor(ctx, dir, ancestorRef, descendantRef)
}
