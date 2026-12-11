package openspec

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type traceSnapshot struct {
	repoRoot string
	gitRev   string
	manifest *ArchitectureManifest
	modPath  string
	goFiles  map[string][]byte
}

func diagStatusForCode(code string) string {
	switch code {
	case "git_rev_unavailable":
		return TraceStatusRevUnavailable
	case "repo_source_unavailable":
		return TraceStatusRepoUnavailable
	default:
		return TraceStatusNotFound
	}
}

func loadTraceSnapshot(ctx context.Context, repoRoot, rawRev string) (*traceSnapshot, *TraceDiagnostic) {
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, &TraceDiagnostic{
			Code:     "repo_source_unavailable",
			Severity: "error",
			Target:   repoRoot,
			Message:  fmt.Sprintf("Не удалось разрешить путь репозитория: %v", err),
		}
	}
	st, err := os.Stat(absRoot)
	if err != nil || !st.IsDir() {
		return nil, &TraceDiagnostic{
			Code:     "repo_source_unavailable",
			Severity: "error",
			Target:   repoRoot,
			Message:  "Локальная копия репозитория недоступна.",
		}
	}

	reqRev := strings.TrimSpace(rawRev)
	useWorktree := strings.EqualFold(reqRev, traceWorktreeRev)
	if !useWorktree && reqRev == "" {
		if !isGitDirPresent(ctx, absRoot) {
			useWorktree = true
		} else {
			reqRev = "HEAD"
		}
	}

	if useWorktree {
		return loadWorktreeSnapshot(absRoot)
	}
	return loadGitRevSnapshot(ctx, absRoot, reqRev)
}

func isGitDirPresent(ctx context.Context, dir string) bool {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--is-inside-work-tree")
	cmd.Dir = dir
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

func loadWorktreeSnapshot(absRoot string) (*traceSnapshot, *TraceDiagnostic) {
	root, err := os.OpenRoot(absRoot)
	if err != nil {
		return nil, &TraceDiagnostic{
			Code:     "repo_source_unavailable",
			Severity: "error",
			Target:   absRoot,
			GitRev:   traceWorktreeRev,
			Message:  fmt.Sprintf("Не удалось открыть рабочую копию: %v", err),
		}
	}
	defer root.Close()

	rawManifest, err := root.ReadFile(ArchitectureManifestRelPath)
	if err != nil {
		return nil, &TraceDiagnostic{
			Code:     "manifest_unavailable",
			Severity: "error",
			Target:   ArchitectureManifestRelPath,
			GitRev:   traceWorktreeRev,
			Message:  fmt.Sprintf("Манифест %s недоступен в рабочей копии.", ArchitectureManifestRelPath),
		}
	}
	manifest, err := ParseArchitecture(rawManifest)
	if err != nil {
		return nil, &TraceDiagnostic{
			Code:     "manifest_unavailable",
			Severity: "error",
			Target:   ArchitectureManifestRelPath,
			GitRev:   traceWorktreeRev,
			Message:  fmt.Sprintf("Ошибка разбора %s: %v", ArchitectureManifestRelPath, err),
		}
	}
	snap := &traceSnapshot{
		repoRoot: absRoot,
		gitRev:   traceWorktreeRev,
		manifest: manifest,
		goFiles:  make(map[string][]byte),
	}
	if manifest.Stack != "go" {
		return snap, nil
	}
	if rawMod, mErr := root.ReadFile("go.mod"); mErr == nil {
		snap.modPath = parseGoModModulePath(rawMod)
	}
	_ = fs.WalkDir(root.FS(), ".", func(relSlash string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil //nolint:nilerr // best-effort worktree walk skips unreadable entries
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == "vendor" || name == ".worktrees" || name == "node_modules" {
				return fs.SkipDir
			}
			return nil
		}
		if !isTraceableGoFile(relSlash) {
			return nil
		}
		if data, rErr := root.ReadFile(relSlash); rErr == nil {
			snap.goFiles[relSlash] = data
		}
		return nil
	})
	return snap, nil
}

func loadGitRevSnapshot(ctx context.Context, absRoot, reqRev string) (*traceSnapshot, *TraceDiagnostic) {
	revCmd := exec.CommandContext(ctx, "git", "rev-parse", "--verify", "--quiet", reqRev+"^{commit}")
	revCmd.Dir = absRoot
	revOut, err := revCmd.Output()
	if err != nil {
		return nil, &TraceDiagnostic{
			Code:     "git_rev_unavailable",
			Severity: "error",
			Target:   reqRev,
			GitRev:   reqRev,
			Message:  fmt.Sprintf("Git-ревизия %q недоступна в репозитории.", reqRev),
		}
	}
	resolvedRev := strings.TrimSpace(string(revOut))

	rawManifest, err := gitShowBlob(ctx, absRoot, resolvedRev, ArchitectureManifestRelPath)
	if err != nil {
		return nil, &TraceDiagnostic{
			Code:     "manifest_unavailable",
			Severity: "error",
			Target:   ArchitectureManifestRelPath,
			GitRev:   resolvedRev,
			Message:  fmt.Sprintf("Манифест %s отсутствует в ревизии %s.", ArchitectureManifestRelPath, shortRev(resolvedRev)),
		}
	}
	manifest, err := ParseArchitecture(rawManifest)
	if err != nil {
		return nil, &TraceDiagnostic{
			Code:     "manifest_unavailable",
			Severity: "error",
			Target:   ArchitectureManifestRelPath,
			GitRev:   resolvedRev,
			Message:  fmt.Sprintf("Ошибка разбора %s@%s: %v", ArchitectureManifestRelPath, shortRev(resolvedRev), err),
		}
	}

	snap := &traceSnapshot{
		repoRoot: absRoot,
		gitRev:   resolvedRev,
		manifest: manifest,
		goFiles:  make(map[string][]byte),
	}
	if manifest.Stack != "go" {
		return snap, nil
	}
	if rawMod, mErr := gitShowBlob(ctx, absRoot, resolvedRev, "go.mod"); mErr == nil {
		snap.modPath = parseGoModModulePath(rawMod)
	}
	snap.goFiles = loadGitRevGoFiles(ctx, absRoot, resolvedRev)
	return snap, nil
}

func loadGitRevGoFiles(ctx context.Context, absRoot, resolvedRev string) map[string][]byte {
	goFiles := make(map[string][]byte)
	lsCmd := exec.CommandContext(ctx, "git", "ls-tree", "-r", "-z", resolvedRev)
	lsCmd.Dir = absRoot
	lsOut, err := lsCmd.Output()
	if err != nil {
		return goFiles
	}

	type treeEntry struct {
		oid  string
		path string
	}
	var entries []treeEntry
	for rawRec := range bytes.SplitSeq(lsOut, []byte{0}) {
		if len(rawRec) == 0 {
			continue
		}
		meta, filePath, ok := strings.Cut(string(rawRec), "\t")
		if !ok {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) < 3 || fields[1] != "blob" {
			continue
		}
		filePath = strings.TrimSpace(filePath)
		if !isTraceableGoFile(filePath) {
			continue
		}
		entries = append(entries, treeEntry{oid: fields[2], path: filePath})
	}
	if len(entries) == 0 {
		return goFiles
	}

	var stdinBuf bytes.Buffer
	for _, e := range entries {
		stdinBuf.WriteString(e.oid)
		stdinBuf.WriteByte('\n')
	}
	catCmd := exec.CommandContext(ctx, "git", "cat-file", "--batch")
	catCmd.Dir = absRoot
	catCmd.Stdin = &stdinBuf
	catOut, err := catCmd.Output()
	if err != nil {
		return goFiles
	}

	reader := bufio.NewReader(bytes.NewReader(catOut))
	for _, e := range entries {
		header, hErr := reader.ReadString('\n')
		if hErr != nil {
			break
		}
		parts := strings.Fields(strings.TrimSpace(header))
		if len(parts) < 3 || parts[1] != "blob" {
			continue
		}
		size, sErr := strconv.Atoi(parts[2])
		if sErr != nil || size < 0 {
			break
		}
		buf := make([]byte, size)
		if _, rErr := io.ReadFull(reader, buf); rErr != nil {
			break
		}
		_, _ = reader.ReadByte() // trailing LF after blob
		goFiles[e.path] = buf
	}
	return goFiles
}

func gitShowBlob(ctx context.Context, absRoot, rev, relPath string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", "show", rev+":"+relPath)
	cmd.Dir = absRoot
	return cmd.Output()
}

func isTraceableGoFile(relPath string) bool {
	if !strings.HasSuffix(relPath, ".go") || strings.HasSuffix(relPath, "_test.go") {
		return false
	}
	if strings.HasSuffix(relPath, "_templ.go") || strings.HasSuffix(relPath, "_gen.go") {
		return false
	}
	if strings.HasPrefix(relPath, "vendor/") || strings.HasPrefix(relPath, ".worktrees/") {
		return false
	}
	return true
}

func parseGoModModulePath(raw []byte) string {
	for line := range strings.SplitSeq(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(trimmed, "module "); ok {
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				return strings.Trim(fields[0], `"`)
			}
		}
	}
	return ""
}

func shortRev(rev string) string {
	if len(rev) > 12 {
		return rev[:12]
	}
	return rev
}
