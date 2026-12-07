package ctxclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/harness"
)

const (
	reviewSnapshotVersion  = 1
	reviewSnapshotFileName = "review-snapshot.json"
)

// ReviewSnapshotEntry описывает проверенное состояние одного пути рабочего дерева на момент ревью.
type ReviewSnapshotEntry struct {
	Path       string `json:"path"`
	Kind       string `json:"kind"` // "file", "exec", "symlink", "deleted", "dir"
	SHA256     string `json:"sha256,omitempty"`
	LinkTarget string `json:"link_target,omitempty"`
}

// ReviewSnapshot фиксирует точный снимок проверенного состояния ветки и рабочего дерева.
type ReviewSnapshot struct {
	Version              int                   `json:"version"`
	Branch               string                `json:"branch"`
	HeadSHA              string                `json:"head_sha"`
	Entries              []ReviewSnapshotEntry `json:"entries"`
	ParentSnapshotSHA256 string                `json:"parent_snapshot_sha256,omitempty"`
	SnapshotSHA256       string                `json:"snapshot_sha256"`
	CreatedAt            time.Time             `json:"created_at"`
}

type reviewSnapshotDigestPayload struct {
	Version              int                   `json:"version"`
	Branch               string                `json:"branch"`
	HeadSHA              string                `json:"head_sha"`
	Entries              []ReviewSnapshotEntry `json:"entries"`
	ParentSnapshotSHA256 string                `json:"parent_snapshot_sha256,omitempty"`
}

// ReviewSnapshotPath возвращает путь к локальному файлу снимка ревью внутри gitignored-каталога `.ctx/`.
func ReviewSnapshotPath(worktreeDir string) string {
	absDir := canonicalPath(worktreeDir)
	return filepath.Join(absDir, harness.StateDirName, reviewSnapshotFileName)
}

// BuildReviewSnapshot строит канонический снимок текущего состояния ветки и рабочего дерева (без записи на диск).
func BuildReviewSnapshot(ctx context.Context, worktreeDir string) (*ReviewSnapshot, error) {
	absDir := canonicalPath(worktreeDir)
	branch, err := GitCurrentBranch(ctx, absDir)
	if err != nil {
		return nil, fmt.Errorf("снимок ревью: определить ветку в %s: %w", absDir, err)
	}
	headSHA, err := GitHeadSHA(ctx, absDir)
	if err != nil {
		return nil, fmt.Errorf("снимок ревью: определить HEAD в %s: %w", absDir, err)
	}
	status, err := GitStatus(ctx, absDir)
	if err != nil {
		return nil, fmt.Errorf("снимок ревью: получить git status в %s: %w", absDir, err)
	}
	return buildReviewSnapshotFromStatus(ctx, absDir, branch, headSHA, status, "")
}

func buildReviewSnapshotFromStatus(ctx context.Context, absDir, branch, headSHA string, status []GitFileStatus, parentSHA string) (*ReviewSnapshot, error) {
	seen := make(map[string]struct{}, len(status))
	paths := make([]string, 0, len(status))
	for _, entry := range filterUntrackedHarnessDirs(status) {
		for _, raw := range entryAffectedPaths(entry) {
			p := strings.TrimPrefix(raw, "./")
			if p == "" {
				continue
			}
			if _, dup := seen[p]; dup {
				continue
			}
			seen[p] = struct{}{}
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)

	entries := make([]ReviewSnapshotEntry, 0, len(paths))
	for _, p := range paths {
		item, err := inspectSnapshotEntry(ctx, absDir, p)
		if err != nil {
			return nil, err
		}
		entries = append(entries, item)
	}

	snap := &ReviewSnapshot{
		Version:              reviewSnapshotVersion,
		Branch:               branch,
		HeadSHA:              headSHA,
		Entries:              entries,
		ParentSnapshotSHA256: strings.TrimSpace(parentSHA),
		CreatedAt:            time.Now().UTC(),
	}
	digest, err := computeReviewSnapshotSHA(snap)
	if err != nil {
		return nil, err
	}
	snap.SnapshotSHA256 = digest
	return snap, nil
}

// entryAffectedPaths возвращает затронутые записью git status пути:
// для переименования (R) это оба пути (новый и старый), а для копирования (C) и остальных кодов — только entry.Path.
func entryAffectedPaths(entry GitFileStatus) []string {
	if strings.Contains(entry.Code, "R") {
		return nonEmptyPaths(entry.Path, entry.OrigPath)
	}
	return nonEmptyPaths(entry.Path)
}

func inspectSnapshotEntry(ctx context.Context, absDir, relSlash string) (ReviewSnapshotEntry, error) {
	fullPath := filepath.Join(absDir, filepath.FromSlash(relSlash))
	info, err := os.Lstat(fullPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ReviewSnapshotEntry{
				Path: relSlash,
				Kind: "deleted",
			}, nil
		}
		return ReviewSnapshotEntry{}, fmt.Errorf("снимок ревью: lstat %q: %w", relSlash, err)
	}
	mode := info.Mode()
	if mode&os.ModeSymlink != 0 {
		target, err := os.Readlink(fullPath)
		if err != nil {
			return ReviewSnapshotEntry{}, fmt.Errorf("снимок ревью: readlink %q: %w", relSlash, err)
		}
		return ReviewSnapshotEntry{
			Path:       relSlash,
			Kind:       "symlink",
			LinkTarget: target,
		}, nil
	}
	if info.IsDir() {
		digest, err := hashDirSnapshotSHA256(ctx, fullPath)
		if err != nil {
			return ReviewSnapshotEntry{}, fmt.Errorf("снимок ревью: dir digest %q: %w", relSlash, err)
		}
		return ReviewSnapshotEntry{
			Path:   relSlash,
			Kind:   "dir",
			SHA256: digest,
		}, nil
	}
	if !mode.IsRegular() {
		return ReviewSnapshotEntry{}, fmt.Errorf("снимок ревью: неподдерживаемый тип файла %q (%s)", relSlash, mode.String())
	}
	digest, err := hashFileSHA256(fullPath)
	if err != nil {
		return ReviewSnapshotEntry{}, fmt.Errorf("снимок ревью: sha256 %q: %w", relSlash, err)
	}
	kind := "file"
	// Git определяет режим 100755 vs 100644 строго по биту исполнения владельца (0o100).
	if mode&0o100 != 0 {
		kind = "exec"
	}
	return ReviewSnapshotEntry{
		Path:   relSlash,
		Kind:   kind,
		SHA256: digest,
	}, nil
}

func hashDirSnapshotSHA256(ctx context.Context, dirPath string) (string, error) {
	h := sha256.New()
	if _, err := os.Lstat(filepath.Join(dirPath, ".git")); err == nil {
		headOut, _, _ := runGit(ctx, dirPath, "rev-parse", "HEAD")
		statusOut, _, _ := runGit(ctx, dirPath, "status", "--porcelain=v1", "-z", "-uall")
		_, _ = io.WriteString(h, "git-dir\x00"+strings.TrimSpace(headOut)+"\x00"+statusOut+"\x00")
	}
	type dirItem struct {
		rel  string
		kind string
		val  string
	}
	var items []dirItem
	err := filepath.WalkDir(dirPath, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == dirPath {
			return nil
		}
		if d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(dirPath, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if d.Type()&os.ModeSymlink != 0 {
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			items = append(items, dirItem{rel: relSlash, kind: "symlink", val: target})
			return nil
		}
		if d.IsDir() {
			items = append(items, dirItem{rel: relSlash, kind: "dir"})
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			sum, err := hashFileSHA256(p)
			if err != nil {
				return err
			}
			k := "file"
			if info.Mode()&0o100 != 0 {
				k = "exec"
			}
			items = append(items, dirItem{rel: relSlash, kind: k, val: sum})
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].rel < items[j].rel })
	for _, it := range items {
		_, _ = io.WriteString(h, it.kind+"\x00"+it.rel+"\x00"+it.val+"\x00")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func hashFileSHA256(fullPath string) (string, error) {
	f, err := os.Open(fullPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func computeReviewSnapshotSHA(snap *ReviewSnapshot) (string, error) {
	entries := snap.Entries
	if entries == nil {
		entries = []ReviewSnapshotEntry{}
	}
	payload := reviewSnapshotDigestPayload{
		Version:              snap.Version,
		Branch:               snap.Branch,
		HeadSHA:              snap.HeadSHA,
		Entries:              entries,
		ParentSnapshotSHA256: snap.ParentSnapshotSHA256,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// SaveReviewSnapshot атомарно сохраняет снимок ревью в `<wt>/.ctx/review-snapshot.json`.
func SaveReviewSnapshot(worktreeDir string, snap *ReviewSnapshot) error {
	if snap == nil {
		return errors.New("review snapshot is nil")
	}
	if snap.Entries == nil {
		snap.Entries = []ReviewSnapshotEntry{}
	}
	if snap.SnapshotSHA256 == "" {
		digest, err := computeReviewSnapshotSHA(snap)
		if err != nil {
			return err
		}
		snap.SnapshotSHA256 = digest
	}
	absDir := canonicalPath(worktreeDir)
	_ = harness.EnsureGitExclude(absDir, harness.StateDirName+"/")
	dst := ReviewSnapshotPath(absDir)
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("создать каталог снимка ревью %s: %w", dir, err)
	}
	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("сериализовать снимок ревью: %w", err)
	}
	raw = append(raw, '\n')

	tmp, err := os.CreateTemp(dir, "review-snapshot-*.tmp")
	if err != nil {
		return fmt.Errorf("создать временный файл снимка ревью: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return fmt.Errorf("сохранить снимок ревью %s: %w", dst, err)
	}
	cleanup = false
	return nil
}

// LoadReviewSnapshot загружает и проверяет целостность снимка ревью из `<wt>/.ctx/review-snapshot.json`.
func LoadReviewSnapshot(worktreeDir string) (*ReviewSnapshot, error) {
	path := ReviewSnapshotPath(worktreeDir)
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var snap ReviewSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, fmt.Errorf("поврежден файл снимка ревью %s: %w", path, err)
	}
	if snap.Version != reviewSnapshotVersion || snap.Branch == "" || snap.HeadSHA == "" || snap.SnapshotSHA256 == "" {
		return nil, fmt.Errorf("некорректный формат снимка ревью %s", path)
	}
	if snap.Entries == nil {
		snap.Entries = []ReviewSnapshotEntry{}
	}
	expectedSHA, err := computeReviewSnapshotSHA(&snap)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(expectedSHA, snap.SnapshotSHA256) {
		return nil, fmt.Errorf("нарушена целостность снимка ревью %s (ожидался %s, вычислен %s); выполните `ctx agent diff` заново", path, shortHexPrefix(snap.SnapshotSHA256), shortHexPrefix(expectedSHA))
	}
	return &snap, nil
}

// ClearReviewSnapshot удаляет сохраненный снимок ревью (если он существует).
func ClearReviewSnapshot(worktreeDir string) {
	_ = os.Remove(ReviewSnapshotPath(worktreeDir))
}

// RecordReviewSnapshot строит и сохраняет снимок ревью текущего worktree.
func RecordReviewSnapshot(ctx context.Context, worktreeDir string) (*ReviewSnapshot, error) {
	snap, err := BuildReviewSnapshot(ctx, worktreeDir)
	if err != nil {
		return nil, err
	}
	if err := SaveReviewSnapshot(worktreeDir, snap); err != nil {
		return nil, err
	}
	return snap, nil
}

// MatchSnapshotSHA проверяет, что переданный флаг `--snapshot` (полный SHA-256 или префикс >= 8 hex)
// совпадает с дайджестом сохраненного снимка ревью (или его проверенного до-архивного родителя).
func MatchSnapshotSHA(snap *ReviewSnapshot, expected string) error {
	want := strings.ToLower(strings.TrimSpace(expected))
	if want == "" {
		return nil
	}
	if len(want) < 8 || len(want) > 64 {
		return fmt.Errorf("некорректный --snapshot %q: ожидается hex SHA-256 длиной от 8 до 64 символов", expected)
	}
	for i := 0; i < len(want); i++ {
		c := want[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return fmt.Errorf("некорректный --snapshot %q: допустимы только hex-символы", expected)
		}
	}
	if snap == nil {
		return fmt.Errorf("снимок ревью %q не найден; выполните `ctx agent diff` перед финализацией", expected)
	}
	actual := strings.ToLower(snap.SnapshotSHA256)
	parent := strings.ToLower(strings.TrimSpace(snap.ParentSnapshotSHA256))
	if strings.HasPrefix(actual, want) || (parent != "" && strings.HasPrefix(parent, want)) {
		return nil
	}
	return fmt.Errorf("снимок ревью не совпадает с --snapshot: ожидался %s, сохранен %s; повторите `ctx agent diff`", want, shortHexPrefix(actual))
}

// VerifyReviewSnapshot проверяет, что текущее состояние ветки и рабочего дерева в точности соответствует
// ранее зафиксированному снимку ревью (`HEAD`, ветка, набор файлов, тип/режим, SHA-256 и цель симлинка).
func VerifyReviewSnapshot(ctx context.Context, worktreeDir string, expected *ReviewSnapshot) error {
	if expected == nil {
		return errors.New("снимок ревью не задан")
	}
	actual, err := BuildReviewSnapshot(ctx, worktreeDir)
	if err != nil {
		return err
	}
	return compareReviewSnapshots(expected, actual)
}

func compareReviewSnapshots(expected, actual *ReviewSnapshot) error {
	if actual.Branch != expected.Branch {
		return fmt.Errorf("состояние отличается от рассмотренного снимка ревью: ветка изменилась (была %q, стала %q); повторите `ctx agent diff`", expected.Branch, actual.Branch)
	}
	if actual.HeadSHA != expected.HeadSHA {
		return fmt.Errorf("состояние отличается от рассмотренного снимка ревью: HEAD изменился (был %s, стал %s); повторите `ctx agent diff`", shortHexPrefix(expected.HeadSHA), shortHexPrefix(actual.HeadSHA))
	}

	expMap := make(map[string]ReviewSnapshotEntry, len(expected.Entries))
	for _, e := range expected.Entries {
		expMap[e.Path] = e
	}
	actMap := make(map[string]ReviewSnapshotEntry, len(actual.Entries))
	for _, a := range actual.Entries {
		actMap[a.Path] = a
	}

	for _, a := range actual.Entries {
		e, ok := expMap[a.Path]
		if !ok {
			return fmt.Errorf("состояние отличается от рассмотренного снимка ревью: после ревью появился новый измененный путь %q; повторите `ctx agent diff`", a.Path)
		}
		if err := compareSnapshotEntry(e, a); err != nil {
			return err
		}
	}
	for _, e := range expected.Entries {
		if _, ok := actMap[e.Path]; !ok {
			return fmt.Errorf("состояние отличается от рассмотренного снимка ревью: после ревью исчез измененный путь %q; повторите `ctx agent diff`", e.Path)
		}
	}
	// Сравниваем канонический дайджест с тем же ParentSnapshotSHA256 (actual создается без родителя).
	if expected.ParentSnapshotSHA256 == "" && !strings.EqualFold(actual.SnapshotSHA256, expected.SnapshotSHA256) {
		return fmt.Errorf("состояние отличается от рассмотренного снимка ревью (ожидался %s, текущий %s); повторите `ctx agent diff`", shortHexPrefix(expected.SnapshotSHA256), shortHexPrefix(actual.SnapshotSHA256))
	}
	return nil
}

func compareSnapshotEntry(expected, actual ReviewSnapshotEntry) error {
	if actual.Kind != expected.Kind {
		return fmt.Errorf("состояние отличается от рассмотренного снимка ревью: изменился тип/режим %q (было %s, стало %s); повторите `ctx agent diff`", actual.Path, expected.Kind, actual.Kind)
	}
	if actual.Kind == "symlink" && actual.LinkTarget != expected.LinkTarget {
		return fmt.Errorf("состояние отличается от рассмотренного снимка ревью: изменилась цель симлинка %q (было %q, стало %q); повторите `ctx agent diff`", actual.Path, expected.LinkTarget, actual.LinkTarget)
	}
	if actual.SHA256 != expected.SHA256 {
		return fmt.Errorf("состояние отличается от рассмотренного снимка ревью: изменилось содержимое файла %q; повторите `ctx agent diff`", actual.Path)
	}
	return nil
}

// checkForeignStagedEntries fail-closed отклоняет посторонние записи в индексе Git и расхождения
// между индексом и рабочим деревом (MM/AM/MD/AD/RM/RD и D + ?? по одному пути), не изменяя рабочий каталог и индекс.
func checkForeignStagedEntries(dirty []GitFileStatus, snapshot *ReviewSnapshot, explicitPaths []string) error {
	var snapshotPaths map[string]struct{}
	if snapshot != nil {
		snapshotPaths = make(map[string]struct{}, len(snapshot.Entries))
		for _, e := range snapshot.Entries {
			snapshotPaths[e.Path] = struct{}{}
		}
	}

	unstagedOrUntracked := make(map[string]struct{}, len(dirty))
	for _, entry := range dirty {
		if entry.Unstaged || entry.Untracked {
			p := strings.TrimPrefix(filepath.ToSlash(entry.Path), "./")
			unstagedOrUntracked[p] = struct{}{}
		}
	}

	for _, entry := range dirty {
		if !entry.Staged {
			continue
		}
		if entry.Unstaged {
			return fmt.Errorf("в индексе Git для %q обнаружено расхождение с рабочим деревом (%s); синхронизируйте индекс и выполните `ctx agent diff` перед финализацией", entry.Path, entry.Code)
		}
		for _, raw := range entryAffectedPaths(entry) {
			p := strings.TrimPrefix(raw, "./")
			if _, conflict := unstagedOrUntracked[p]; conflict {
				return fmt.Errorf("в индексе Git для %q обнаружено расхождение с рабочим деревом (%s + локальный файл); синхронизируйте индекс и выполните `ctx agent diff` перед финализацией", p, strings.TrimSpace(entry.Code))
			}
			if len(explicitPaths) > 0 && !matchesAnyExplicitPath(p, explicitPaths) {
				return fmt.Errorf("в индексе Git присутствует посторонняя запись %q (%s), не входящая в --path; уберите ее из индекса перед финализацией", p, strings.TrimSpace(entry.Code))
			}
			if snapshot != nil {
				if _, ok := snapshotPaths[p]; !ok {
					return fmt.Errorf("в индексе Git присутствует посторонняя запись %q (%s), отсутствующая в проверенном снимке ревью; уберите ее из индекса или обновите `ctx agent diff`", p, strings.TrimSpace(entry.Code))
				}
			} else if len(explicitPaths) == 0 {
				return fmt.Errorf("в индексе Git присутствует посторонняя запись %q (%s); очистите индекс или зафиксируйте снимок ревью через `ctx agent diff`", p, strings.TrimSpace(entry.Code))
			}
		}
	}
	return nil
}

func shortHexPrefix(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 12 {
		return s[:12]
	}
	return s
}
