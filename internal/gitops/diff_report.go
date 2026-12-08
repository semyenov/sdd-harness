package gitops

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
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
	if _, stderr, err := RunReadOnly(ctx, absDir, "rev-parse", "--verify", "--end-of-options", rawRef+"^{commit}"); err != nil {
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
		if len(ref) > 12 {
			return ref[:12]
		}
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

func canonicalPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	return abs
}
