package ctxclient

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// ReviewDiffFile описывает один измененный или новый файл в компактном отчете diff.
type ReviewDiffFile struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	Kind   string `json:"kind,omitempty"`
}

// ReviewDiffReport представляет компактный отчет об изменениях ветки и рабочем снимке ревью.
type ReviewDiffReport struct {
	Branch           string           `json:"branch"`
	HeadSHA          string           `json:"head_sha"`
	BaseRef          string           `json:"base_ref,omitempty"`
	SnapshotSHA256   string           `json:"snapshot_sha256,omitempty"`
	ShortSnapshotSHA string           `json:"short_snapshot_sha,omitempty"`
	Files            []ReviewDiffFile `json:"files"`
	ChangedCount     int              `json:"changed_count"`
	HasChanges       bool             `json:"has_changes"`
}

// BuildReviewDiffReport формирует компактный отчет по измененным файлам ветки и рабочего дерева
// и при наличии изменений записывает канонический `.ctx/review-snapshot.json` через RecordReviewSnapshot.
func BuildReviewDiffReport(ctx context.Context, worktreeDir, baseRef string) (*ReviewDiffReport, error) {
	dir := strings.TrimSpace(worktreeDir)
	if dir == "" {
		dir = "."
	}
	absDir := canonicalPath(dir)

	branch, err := GitCurrentBranch(ctx, absDir)
	if err != nil {
		return nil, fmt.Errorf("diff report: определить ветку в %s: %w", absDir, err)
	}
	headSHA, err := GitHeadSHA(ctx, absDir)
	if err != nil {
		return nil, fmt.Errorf("diff report: определить HEAD в %s: %w", absDir, err)
	}

	base, err := resolveReviewBaseRef(ctx, absDir, baseRef)
	if err != nil {
		return nil, fmt.Errorf("diff report: %w", err)
	}
	fileMap := make(map[string]ReviewDiffFile)

	// 1. Коммиты ветки относительно baseRef (если ветка ушла вперед от base).
	if base != "" && base != "HEAD" && base != headSHA {
		committed, err := listCommittedDiffFiles(ctx, absDir, base)
		if err != nil {
			return nil, err
		}
		for _, f := range committed {
			fileMap[f.Path] = f
		}
	}

	// 2. Текущие незакоммиченные и неотслеживаемые изменения рабочего дерева (без служебных каталогов harness).
	status, err := GitStatus(ctx, absDir)
	if err != nil {
		return nil, fmt.Errorf("diff report: получить git status в %s: %w", absDir, err)
	}
	realStatus := filterUntrackedHarnessDirs(status)
	for _, entry := range realStatus {
		if entry.OrigPath != "" {
			oldPath := strings.TrimPrefix(filepath.ToSlash(entry.OrigPath), "./")
			newPath := strings.TrimPrefix(filepath.ToSlash(entry.Path), "./")
			isCopy := strings.Contains(entry.Code, "C")
			if !isCopy && oldPath != "" && !isHarnessArtifactPath(oldPath) {
				fileMap[oldPath] = ReviewDiffFile{
					Path:   oldPath,
					Status: "D",
					Kind:   "deleted",
				}
			}
			if newPath != "" && !isHarnessArtifactPath(newPath) {
				st := "R"
				if isCopy {
					st = "C"
				}
				fileMap[newPath] = ReviewDiffFile{
					Path:   newPath,
					Status: st,
					Kind:   "file",
				}
			}
			continue
		}
		st := normalizeGitStatusCode(entry)
		for _, raw := range entryAffectedPaths(entry) {
			p := strings.TrimPrefix(filepath.ToSlash(raw), "./")
			if p == "" || isHarnessArtifactPath(p) {
				continue
			}
			fileMap[p] = ReviewDiffFile{
				Path:   p,
				Status: st,
			}
		}
	}

	report := &ReviewDiffReport{
		Branch:  branch,
		HeadSHA: headSHA,
		BaseRef: base,
		Files:   make([]ReviewDiffFile, 0, len(fileMap)),
	}

	if len(fileMap) > 0 {
		snap, snapErr := RecordReviewSnapshot(ctx, absDir)
		if snapErr != nil {
			return nil, fmt.Errorf("diff report: зафиксировать снимок ревью в %s: %w", absDir, snapErr)
		}
		if snap != nil {
			report.SnapshotSHA256 = snap.SnapshotSHA256
			report.ShortSnapshotSHA = shortHexPrefix(snap.SnapshotSHA256)
			kindByPath := make(map[string]string, len(snap.Entries))
			for _, e := range snap.Entries {
				kindByPath[e.Path] = e.Kind
			}
			for p, f := range fileMap {
				if kind, ok := kindByPath[p]; ok {
					f.Kind = kind
				} else if f.Kind == "" {
					if strings.HasPrefix(f.Status, "D") {
						f.Kind = "deleted"
					} else {
						f.Kind = "file"
					}
				}
				fileMap[p] = f
			}
		}
	}

	paths := make([]string, 0, len(fileMap))
	for p := range fileMap {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		report.Files = append(report.Files, fileMap[p])
	}
	report.ChangedCount = len(report.Files)
	report.HasChanges = report.ChangedCount > 0
	return report, nil
}

// ValidateGitBaseRef строго проверяет пользовательский git base ref (отклоняет ведущий '-', '..',
// пробелы, управляющие символы и несуществующие коммиты через `git rev-parse --verify --end-of-options <ref>^{commit}`).
func ValidateGitBaseRef(ctx context.Context, repoDir, rawRef string) (string, error) {
	if rawRef == "" {
		return "", errors.New("пустой git base ref")
	}
	if strings.HasPrefix(rawRef, "-") {
		return "", fmt.Errorf("некорректный git base ref %q: ведущий дефис запрещен", rawRef)
	}
	if strings.Contains(rawRef, "..") {
		return "", fmt.Errorf("некорректный git base ref %q: диапазон '..' запрещен", rawRef)
	}
	for _, r := range rawRef {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", fmt.Errorf("некорректный git base ref %q: пробелы и управляющие символы запрещены", rawRef)
		}
	}
	dir := strings.TrimSpace(repoDir)
	if dir == "" {
		dir = "."
	}
	absDir := canonicalPath(dir)
	if _, stderr, err := runGit(ctx, absDir, "rev-parse", "--verify", "--end-of-options", rawRef+"^{commit}"); err != nil {
		msg := strings.TrimSpace(stderr)
		if msg != "" {
			return "", fmt.Errorf("недопустимый git base ref %q: %s", rawRef, msg)
		}
		return "", fmt.Errorf("недопустимый git base ref %q: %w", rawRef, err)
	}
	return rawRef, nil
}

// FormatRefDisplay сокращает только полный 40-символьный hex commit SHA, оставляя символические имена
// вроде `origin/release-2026` без обрезки.
func FormatRefDisplay(ref string) string {
	if isFullHexSHA40(ref) {
		return shortHexPrefix(ref)
	}
	return ref
}

func isFullHexSHA40(s string) bool {
	if len(s) != 40 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func resolveReviewBaseRef(ctx context.Context, absDir, baseRef string) (string, error) {
	if baseRef != "" {
		return ValidateGitBaseRef(ctx, absDir, baseRef)
	}
	for _, candidate := range []string{"main", "master"} {
		if out, _, err := runGit(ctx, absDir, "merge-base", "HEAD", candidate); err == nil && strings.TrimSpace(out) != "" {
			return strings.TrimSpace(out), nil
		}
	}
	return "HEAD", nil
}

func listCommittedDiffFiles(ctx context.Context, absDir, base string) ([]ReviewDiffFile, error) {
	args := []string{
		"diff", "--name-status", "-z", base + "..HEAD", "--", ".",
		":(exclude).ctx",
		":(exclude).context",
		":(exclude).worktrees",
		":(exclude).pi-go",
		":(exclude).codex",
		":(exclude).agents/hooks.json",
		":(exclude).agents/mcp_config.json",
	}
	out, stderr, err := runGit(ctx, absDir, args...)
	if err != nil {
		return nil, fmt.Errorf("git diff --name-status %s..HEAD: %w: %s", base, err, strings.TrimSpace(stderr))
	}
	if out == "" {
		return nil, nil
	}
	tokens := strings.Split(out, "\x00")
	var files []ReviewDiffFile
	for i := 0; i < len(tokens); {
		rawStatus := tokens[i]
		i++
		if rawStatus == "" {
			continue
		}
		code := rawStatus[:1]
		if code == "R" || code == "C" {
			if i+1 >= len(tokens) {
				break
			}
			oldPath := strings.TrimPrefix(filepath.ToSlash(tokens[i]), "./")
			newPath := strings.TrimPrefix(filepath.ToSlash(tokens[i+1]), "./")
			i += 2
			if code == "R" && oldPath != "" && !isHarnessArtifactPath(oldPath) {
				files = append(files, ReviewDiffFile{Path: oldPath, Status: "D", Kind: "deleted"})
			}
			if newPath != "" && !isHarnessArtifactPath(newPath) {
				files = append(files, ReviewDiffFile{Path: newPath, Status: code, Kind: "file"})
			}
			continue
		}
		if i >= len(tokens) {
			break
		}
		p := strings.TrimPrefix(filepath.ToSlash(tokens[i]), "./")
		i++
		if p == "" || isHarnessArtifactPath(p) {
			continue
		}
		kind := "file"
		if code == "D" {
			kind = "deleted"
		}
		files = append(files, ReviewDiffFile{Path: p, Status: code, Kind: kind})
	}
	return files, nil
}

func normalizeGitStatusCode(entry GitFileStatus) string {
	if entry.Untracked {
		return "??"
	}
	code := strings.TrimSpace(entry.Code)
	if code == "" {
		return "M"
	}
	return code
}
