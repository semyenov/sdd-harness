// Package gitops предоставляет низкоуровневые операции поверх нативного бинарника git
// (через os/exec с явными срезами аргументов, без shell-интерполяции и без go-git),
// кросс-worktree блокировку слияния и валидацию git ref.
package gitops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

const maxUntrackedPreviewBytes = 64 * 1024

// FileStatus представляет одну запись из `git status --porcelain=v1`.
type FileStatus struct {
	Code      string
	Path      string
	OrigPath  string
	Untracked bool
	Staged    bool
	Unstaged  bool
}

// MergeTreeResult сохраняет результат предпросмотра конфликтов read-only команды `git merge-tree --write-tree`.
type MergeTreeResult struct {
	BaseRef       string
	HeadRef       string
	Clean         bool
	TreeSHA       string
	ConflictFiles []string
	Output        string
}

// IsReadOnlyGitArgs определяет, является ли переданный набор аргументов git заведомо read-only операцией,
// для которой безопасно отключать опциональные блокировки индекса (--no-optional-locks / GIT_OPTIONAL_LOCKS=0).
// Все мутирующие и неизвестные команды возвращают false (fail-safe).
func IsReadOnlyGitArgs(args []string) bool {
	i := 0
	for i < len(args) {
		arg := args[i]
		if arg == "--" {
			return false
		}
		switch arg {
		case "-C", "-c", "--git-dir", "--work-tree", "--namespace", "--config-env", "--super-prefix":
			if i+1 >= len(args) {
				return false
			}
			i += 2
			continue
		case "--no-optional-locks", "--literal-pathspecs", "--glob-pathspecs", "--noglob-pathspecs",
			"--icase-pathspecs", "--no-pager", "-p", "--paginate", "--bare", "--no-replace-objects",
			"--no-lazy-fetch":
			i++
			continue
		}
		if strings.HasPrefix(arg, "--git-dir=") ||
			strings.HasPrefix(arg, "--work-tree=") ||
			strings.HasPrefix(arg, "--namespace=") ||
			strings.HasPrefix(arg, "--config-env=") ||
			strings.HasPrefix(arg, "--super-prefix=") ||
			(strings.HasPrefix(arg, "-C") && len(arg) > 2) ||
			(strings.HasPrefix(arg, "-c") && strings.Contains(arg, "=")) {
			i++
			continue
		}
		if strings.HasPrefix(arg, "-") {
			return false
		}
		break
	}
	if i >= len(args) {
		return false
	}
	subcmd := args[i]
	rest := args[i+1:]
	switch subcmd {
	case "status", "diff", "rev-parse", "log", "merge-tree", "merge-base", "show", "ls-files", "cat-file":
		return true
	case "worktree":
		return len(rest) > 0 && rest[0] == "list"
	case "branch":
		return isReadOnlyBranchArgs(rest)
	default:
		return false
	}
}

func isReadOnlyBranchArgs(rest []string) bool {
	if len(rest) == 0 {
		return true
	}
	hasListFlag := false
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		if arg == "--" {
			return hasListFlag
		}
		if strings.HasPrefix(arg, "-") {
			switch arg {
			case "--list", "-l":
				hasListFlag = true
			case "--show-current", "--all", "-a", "--remotes", "-r",
				"-v", "-vv", "--verbose", "--no-color", "--no-abbrev",
				"--no-column", "--color", "--abbrev", "--column",
				"--ignore-case", "-i":
				continue
			case "--sort", "--format":
				if i+1 >= len(rest) {
					return false
				}
				i++
			case "--contains", "--no-contains", "--merged", "--no-merged", "--points-at":
				if i+1 < len(rest) && !strings.HasPrefix(rest[i+1], "-") {
					i++
				}
			default:
				if strings.HasPrefix(arg, "--format=") ||
					strings.HasPrefix(arg, "--sort=") ||
					strings.HasPrefix(arg, "--contains=") ||
					strings.HasPrefix(arg, "--no-contains=") ||
					strings.HasPrefix(arg, "--merged=") ||
					strings.HasPrefix(arg, "--no-merged=") ||
					strings.HasPrefix(arg, "--points-at=") ||
					strings.HasPrefix(arg, "--color=") ||
					strings.HasPrefix(arg, "--abbrev=") ||
					strings.HasPrefix(arg, "--column=") {
					continue
				}
				return false
			}
			continue
		}
		if !hasListFlag {
			return false
		}
	}
	return true
}

func setEnvVar(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			if !replaced {
				out = append(out, prefix+value)
				replaced = true
			}
			continue
		}
		out = append(out, entry)
	}
	if !replaced {
		out = append(out, prefix+value)
	}
	return out
}

// stripLeadingNoOptionalLocks удаляет любые вхождения --no-optional-locks в префиксе глобальных флагов git
// (до первой субкоманды или --), не затрагивая аргументы субкоманды.
func stripLeadingNoOptionalLocks(args []string) []string {
	out := make([]string, 0, len(args))
	i := 0
	for i < len(args) {
		arg := args[i]
		if arg == "--" {
			out = append(out, args[i:]...)
			return out
		}
		if arg == "--no-optional-locks" {
			i++
			continue
		}
		switch arg {
		case "-C", "-c", "--git-dir", "--work-tree", "--namespace", "--config-env", "--super-prefix":
			out = append(out, arg)
			if i+1 < len(args) {
				out = append(out, args[i+1])
				i += 2
			} else {
				i++
			}
			continue
		}
		if strings.HasPrefix(arg, "-") {
			out = append(out, arg)
			i++
			continue
		}
		out = append(out, args[i:]...)
		return out
	}
	return out
}

// NewReadOnlyCommand конструирует *exec.Cmd для read-only вызова git с --no-optional-locks
// на первой позиции (до -C, --literal-pathspecs и субкоманды) и GIT_OPTIONAL_LOCKS=0 в cmd.Env.
func NewReadOnlyCommand(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cleaned := stripLeadingNoOptionalLocks(args)
	fullArgs := make([]string, 0, len(cleaned)+1)
	fullArgs = append(fullArgs, "--no-optional-locks")
	fullArgs = append(fullArgs, cleaned...)
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = setEnvVar(os.Environ(), "GIT_OPTIONAL_LOCKS", "0")
	return cmd
}

// PrepareCommand конструирует *exec.Cmd для вызова git: для read-only команд автоматически
// отключает опциональные блокировки индекса, а для мутирующих сохраняет штатную блокировку.
func PrepareCommand(ctx context.Context, dir string, args ...string) *exec.Cmd {
	if IsReadOnlyGitArgs(args) {
		return NewReadOnlyCommand(ctx, dir, args...)
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	return cmd
}

// RunReadOnly выполняет read-only команду git с отключенными опциональными блокировками индекса.
func RunReadOnly(ctx context.Context, dir string, args ...string) (string, string, error) {
	cmd := NewReadOnlyCommand(ctx, dir, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

// Run выполняет нативный бинарник git с явным срезом аргументов в каталоге dir.
func Run(ctx context.Context, dir string, args ...string) (string, string, error) {
	cmd := PrepareCommand(ctx, dir, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

// CurrentBranch возвращает имя текущей ветки или HEAD в состоянии detached.
func CurrentBranch(ctx context.Context, dir string) (string, error) {
	out, stderr, err := RunReadOnly(ctx, dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", fmt.Errorf("git rev-parse --abbrev-ref HEAD: %w: %s", err, strings.TrimSpace(stderr))
	}
	return strings.TrimSpace(out), nil
}

// HeadSHA возвращает SHA текущего коммита HEAD.
func HeadSHA(ctx context.Context, dir string) (string, error) {
	out, stderr, err := RunReadOnly(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("git rev-parse HEAD: %w: %s", err, strings.TrimSpace(stderr))
	}
	return strings.TrimSpace(out), nil
}

// Status разбирает вывод статуса Git с разделителем NUL, чтобы пути можно было передавать обратно в Git без искажений.
func Status(ctx context.Context, dir string) ([]FileStatus, error) {
	out, stderr, err := RunReadOnly(ctx, dir, "status", "--porcelain=v1", "-z", "-uall")
	if err != nil {
		return nil, fmt.Errorf("git status: %w: %s", err, strings.TrimSpace(stderr))
	}
	var items []FileStatus
	for out != "" {
		record, rest, ok := strings.Cut(out, "\x00")
		if !ok || len(record) < 4 || record[2] != ' ' {
			return nil, errors.New("git status: unexpected porcelain record")
		}
		out = rest
		code := record[:2]
		entry := FileStatus{
			Code:      code,
			Path:      record[3:],
			Untracked: code == "??",
			Staged:    code[0] != ' ' && code[0] != '?',
			Unstaged:  code[1] != ' ' && code[1] != '?',
		}
		if strings.ContainsAny(code, "RC") {
			var found bool
			entry.OrigPath, out, found = strings.Cut(out, "\x00")
			if !found {
				return nil, errors.New("git status: missing original path")
			}
		}
		items = append(items, entry)
	}
	return items, nil
}

// Diff возвращает unified diff для отслеживаемого файла (с откатом на staged diff)
// или предпросмотр для неотслеживаемого файла.
func Diff(ctx context.Context, dir, filePath string) (string, error) {
	if strings.TrimSpace(filePath) == "" {
		out, stderr, err := RunReadOnly(ctx, dir, "diff")
		if err != nil {
			return "", fmt.Errorf("git diff: %w: %s", err, strings.TrimSpace(stderr))
		}
		if strings.TrimSpace(out) == "" {
			out, stderr, err = RunReadOnly(ctx, dir, "diff", "--cached")
			if err != nil {
				return "", fmt.Errorf("git diff --cached: %w: %s", err, strings.TrimSpace(stderr))
			}
		}
		return out, nil
	}

	out, stderr, err := RunReadOnly(ctx, dir, "--literal-pathspecs", "diff", "--", filePath)
	if err != nil {
		return "", fmt.Errorf("git diff %s: %w: %s", filePath, err, strings.TrimSpace(stderr))
	}
	if strings.TrimSpace(out) != "" {
		return out, nil
	}

	staged, stagedErr, err := RunReadOnly(ctx, dir, "--literal-pathspecs", "diff", "--cached", "--", filePath)
	if err != nil {
		return "", fmt.Errorf("git diff --cached %s: %w: %s", filePath, err, strings.TrimSpace(stagedErr))
	}
	if strings.TrimSpace(staged) != "" {
		return staged, nil
	}

	// Фоллбэк: предпросмотр неотслеживаемого файла.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	path := filepath.FromSlash(filePath)
	info, err := root.Lstat(path)
	if err != nil {
		return "", nil
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := root.Readlink(path)
		return fmt.Sprintf("+++ untracked symlink: %s\n+%s\n", filePath, target), err
	}
	if !info.Mode().IsRegular() {
		return "", nil
	}
	file, err := root.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	raw, readErr := io.ReadAll(io.LimitReader(file, maxUntrackedPreviewBytes+1))
	if readErr != nil {
		return "", nil
	}
	if len(raw) > maxUntrackedPreviewBytes {
		raw = append(raw[:maxUntrackedPreviewBytes], []byte("\n... (truncated)\n")...)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "+++ untracked: %s\n", filePath)
	for line := range strings.SplitSeq(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		b.WriteString("+")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String(), nil
}

// Commit индексирует файлы (все при stageAll=true или явно указанные пути) и создает коммит.
func Commit(ctx context.Context, dir string, stageAll bool, paths []string, message string) (string, error) {
	msg := strings.TrimSpace(message)
	if msg == "" {
		return "", errors.New("commit message is required")
	}
	if stageAll {
		if _, stderr, err := Run(ctx, dir, "add", "-A"); err != nil {
			return "", fmt.Errorf("git add -A: %w: %s", err, strings.TrimSpace(stderr))
		}
	} else if len(paths) > 0 {
		args := append([]string{"--literal-pathspecs", "add", "--"}, paths...)
		if _, stderr, err := Run(ctx, dir, args...); err != nil {
			return "", fmt.Errorf("git add: %w: %s", err, strings.TrimSpace(stderr))
		}
	}

	if _, stderr, err := Run(ctx, dir, "commit", "-m", msg); err != nil {
		return "", fmt.Errorf("git commit: %w: %s", err, strings.TrimSpace(stderr))
	}
	return HeadSHA(ctx, dir)
}

// MergeTreeCheck выполняет read-only проверку `git merge-tree --write-tree <base> HEAD`.
func MergeTreeCheck(ctx context.Context, dir, baseRef string) (*MergeTreeResult, error) {
	return MergeTreeCheckRefs(ctx, dir, baseRef, "HEAD")
}

// MergeTreeCheckRefs выполняет read-only проверку `git merge-tree --write-tree <base> <head>`
// без изменения рабочего дерева и индекса.
func MergeTreeCheckRefs(ctx context.Context, dir, baseRef, headRef string) (*MergeTreeResult, error) {
	base := strings.TrimSpace(baseRef)
	if base == "" {
		for _, candidate := range []string{"main", "master", "origin/main", "HEAD"} {
			if _, _, err := RunReadOnly(ctx, dir, "rev-parse", "--verify", "--quiet", candidate); err == nil {
				base = candidate
				break
			}
		}
		if base == "" {
			base = "HEAD"
		}
	}
	head := strings.TrimSpace(headRef)
	if head == "" {
		head = "HEAD"
	}

	out, stderr, err := RunReadOnly(ctx, dir, "merge-tree", "--write-tree", "--name-only", "-z", base, head)
	displayOut := strings.TrimSpace(strings.ReplaceAll(out, "\x00", "\n"))
	combined := displayOut
	if s := strings.TrimSpace(stderr); s != "" {
		if combined != "" {
			combined += "\n" + s
		} else {
			combined = s
		}
	}

	if err == nil {
		treeSHA := ""
		if first, _, ok := strings.Cut(out, "\x00"); ok {
			treeSHA = strings.TrimSpace(first)
		} else {
			treeSHA = strings.TrimSpace(out)
		}
		return &MergeTreeResult{
			BaseRef: base,
			HeadRef: head,
			Clean:   true,
			TreeSHA: treeSHA,
			Output:  combined,
		}, nil
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return &MergeTreeResult{
			BaseRef:       base,
			HeadRef:       head,
			Clean:         false,
			ConflictFiles: parseMergeTreeConflictFilesZ(out),
			Output:        combined,
		}, nil
	}
	return nil, fmt.Errorf("git merge-tree: %w: %s", err, combined)
}

func parseMergeTreeConflictFilesZ(stdout string) []string {
	parts := strings.Split(stdout, "\x00")
	if len(parts) <= 1 {
		return nil
	}
	seen := make(map[string]struct{})
	var files []string
	// Элемент 0 -- tree OID; элементы 1..N до первого пустого токена -- конфликтующие пути (--name-only -z).
	for _, path := range parts[1:] {
		if path == "" {
			break
		}
		if _, dup := seen[path]; dup {
			continue
		}
		seen[path] = struct{}{}
		files = append(files, path)
	}
	sort.Strings(files)
	return files
}

// IsAncestor проверяет, является ли ancestorRef предком descendantRef.
func IsAncestor(ctx context.Context, dir, ancestorRef, descendantRef string) bool {
	_, _, err := RunReadOnly(ctx, dir, "merge-base", "--is-ancestor", ancestorRef, descendantRef)
	return err == nil
}
