package ctxclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gofrs/flock"
	"github.com/sdd-harness/sdd-harness/internal/security"
)

const (
	operatorQueueFileName = "sdd-operator-queue.json"
	operatorQueueLockName = "sdd-operator-queue.lock"
	operatorQueueVersion  = 1
)

// OperatorActionKind задает строгий allowlist типов действий в декларативной очереди оператора.
type OperatorActionKind string

const (
	OpKindApplyBundle   OperatorActionKind = "apply_bundle"
	OpKindPruneWorktree OperatorActionKind = "prune_worktree"
	OpKindCommitPaths   OperatorActionKind = "commit_paths"
	OpKindRebuild       OperatorActionKind = "rebuild"
	OpKindGitPush       OperatorActionKind = "git_push"
)

// OperatorAction описывает одно типизированное действие для последующего выполнения человеком через ctx apply.
type OperatorAction struct {
	ID            string             `json:"id"`
	Kind          OperatorActionKind `json:"kind"`
	Reason        string             `json:"reason"`
	CreatedAt     string             `json:"created_at"`
	CreatedBy     string             `json:"created_by,omitempty"`
	ChangeSlug    string             `json:"change_slug,omitempty"`
	WorktreePath  string             `json:"worktree_path,omitempty"`
	Force         bool               `json:"force,omitempty"`
	Paths         []string           `json:"paths,omitempty"`
	CommitMessage string             `json:"commit_message,omitempty"`
	Targets       []string           `json:"targets,omitempty"`
	Remote        string             `json:"remote,omitempty"`
	Branch        string             `json:"branch,omitempty"`
}

// OperatorQueue хранит список ожидающих декларативных действий оператора.
type OperatorQueue struct {
	Version int              `json:"version"`
	Actions []OperatorAction `json:"actions"`
}

var (
	reOperatorID     = regexp.MustCompile(`^op-[0-9a-f]{12}$`)
	reOperatorSlug   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,127}$`)
	reOperatorRemote = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	reOperatorBranch = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,127}$`)

	opQueueScannerOnce sync.Once
	opQueueScanner     *security.Scanner
	opQueueScannerErr  error
)

func getOperatorQueueScanner() (*security.Scanner, error) {
	opQueueScannerOnce.Do(func() {
		opQueueScanner, opQueueScannerErr = security.NewScanner()
	})
	return opQueueScanner, opQueueScannerErr
}

// OperatorActionOrder возвращает детерминированный приоритет исполнения типов действий в ctx apply.
func OperatorActionOrder(kind OperatorActionKind) int {
	switch kind {
	case OpKindApplyBundle:
		return 1
	case OpKindPruneWorktree:
		return 2
	case OpKindCommitPaths:
		return 3
	case OpKindRebuild:
		return 4
	case OpKindGitPush:
		return 5
	default:
		return 99
	}
}

// IsMutatingOperatorAction возвращает true для действий очереди, требующих подтверждения оператора.
func IsMutatingOperatorAction(kind OperatorActionKind) bool {
	return kind != OpKindRebuild
}

// OperatorQueuePath возвращает путь к не отслеживаемому Git файлу очереди внутри git-common-dir.
func OperatorQueuePath(ctx context.Context, repoDir string) (string, error) {
	commonDir, err := ResolveGitCommonDir(ctx, repoDir)
	if err != nil {
		return "", fmt.Errorf("определение общего каталога Git: %w", err)
	}
	return filepath.Join(commonDir, operatorQueueFileName), nil
}

// WriteApplyStamp атомарно записывает SHA последнего применения стенда с защитой от симлинков.
func WriteApplyStamp(stampPath, sha string) error {
	if err := checkPathAndParentNotSymlink(stampPath); err != nil {
		return err
	}
	return atomicWriteFile(stampPath, []byte(strings.TrimSpace(sha)+"\n"), 0o600)
}

// ValidateOperatorAction нормализует и fail-closed валидирует действие перед сохранением или выполнением.
func ValidateOperatorAction(a *OperatorAction) error {
	if a == nil {
		return errors.New("действие оператора не задано")
	}
	a.Reason = strings.TrimSpace(a.Reason)
	if a.Reason == "" {
		return errors.New("поле reason обязательно и не должно быть пустым")
	}
	if strings.ContainsRune(a.Reason, '\x00') {
		return errors.New("поле reason содержит недопустимый NUL-символ")
	}
	if err := scanOperatorTextForSecrets("reason", a.Reason); err != nil {
		return err
	}
	a.CreatedBy = strings.TrimSpace(a.CreatedBy)
	if strings.ContainsRune(a.CreatedBy, '\x00') {
		return errors.New("поле created_by содержит недопустимый NUL-символ")
	}
	if a.CreatedBy != "" {
		if err := scanOperatorTextForSecrets("created_by", a.CreatedBy); err != nil {
			return err
		}
	}
	if err := rejectIrrelevantActionFields(a); err != nil {
		return err
	}

	switch a.Kind {
	case OpKindApplyBundle:
		return validateApplyBundleAction(a)
	case OpKindPruneWorktree:
		return validatePruneWorktreeAction(a)
	case OpKindCommitPaths:
		return validateCommitPathsAction(a)
	case OpKindRebuild:
		return validateRebuildAction(a)
	case OpKindGitPush:
		return validateGitPushAction(a)
	default:
		return fmt.Errorf("неподдерживаемый тип операторского действия %q (допустимы: apply_bundle, prune_worktree, commit_paths, rebuild, git_push)", a.Kind)
	}
}

func rejectIrrelevantActionFields(a *OperatorAction) error {
	has := func(val bool, name string) error {
		if val {
			return fmt.Errorf("поле %s недопустимо для действия типа %q", name, a.Kind)
		}
		return nil
	}
	checks := []error{
		has(a.Kind != OpKindApplyBundle && strings.TrimSpace(a.ChangeSlug) != "", "change_slug"),
		has(a.Kind != OpKindPruneWorktree && strings.TrimSpace(a.WorktreePath) != "", "worktree_path"),
		has(a.Kind != OpKindPruneWorktree && a.Force, "force"),
		has(a.Kind != OpKindCommitPaths && len(a.Paths) > 0, "paths"),
		has(a.Kind != OpKindCommitPaths && strings.TrimSpace(a.CommitMessage) != "", "commit_message"),
		has(a.Kind != OpKindRebuild && len(a.Targets) > 0, "targets"),
		has(a.Kind != OpKindGitPush && strings.TrimSpace(a.Remote) != "", "remote"),
		has(a.Kind != OpKindGitPush && strings.TrimSpace(a.Branch) != "", "branch"),
	}
	for _, err := range checks {
		if err != nil {
			return err
		}
	}
	return nil
}

func validateApplyBundleAction(a *OperatorAction) error {
	a.ChangeSlug = strings.TrimSpace(a.ChangeSlug)
	if !reOperatorSlug.MatchString(a.ChangeSlug) {
		return fmt.Errorf("некорректный change_slug %q для apply_bundle", a.ChangeSlug)
	}
	return nil
}

func validatePruneWorktreeAction(a *OperatorAction) error {
	p := strings.TrimSpace(a.WorktreePath)
	if p == "" || strings.ContainsAny(p, "\x00\r\n") {
		return errors.New("worktree_path для prune_worktree обязателен и не должен содержать управляющих символов")
	}
	if strings.HasPrefix(p, "-") {
		return fmt.Errorf("worktree_path %q не может начинаться с '-'", p)
	}
	slashed := strings.ReplaceAll(p, `\`, "/")
	for seg := range strings.SplitSeq(slashed, "/") {
		if seg == ".." {
			return fmt.Errorf("worktree_path %q содержит запрещенный сегмент '..'", p)
		}
	}
	cleaned := filepath.Clean(p)
	if cleaned == "." || cleaned == ".." || cleaned == string(filepath.Separator) || strings.HasPrefix(cleaned, "-") {
		return fmt.Errorf("worktree_path %q недопустим для удаления worktree", p)
	}
	a.WorktreePath = cleaned
	return nil
}

func validateCommitPathsAction(a *OperatorAction) error {
	if len(a.Paths) == 0 {
		return errors.New("commit_paths требует хотя бы один путь в --path")
	}
	a.CommitMessage = strings.TrimSpace(a.CommitMessage)
	if a.CommitMessage == "" {
		return errors.New("commit_paths требует непустое сообщение коммита")
	}
	if strings.ContainsRune(a.CommitMessage, '\x00') {
		return errors.New("сообщение коммита содержит недопустимый NUL-символ")
	}
	if err := scanOperatorTextForSecrets("commit_message", a.CommitMessage); err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(a.Paths))
	normalized := make([]string, 0, len(a.Paths))
	for _, raw := range a.Paths {
		clean, err := sanitizeCommitRelPath(raw)
		if err != nil {
			return err
		}
		if _, ok := seen[clean]; !ok {
			seen[clean] = struct{}{}
			normalized = append(normalized, clean)
		}
	}
	sort.Strings(normalized)
	a.Paths = normalized
	return nil
}

func sanitizeCommitRelPath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" || strings.ContainsAny(p, "\x00\r\n:*?[]") {
		return "", fmt.Errorf("некорректный путь или pathspec-метасимволы %q в commit_paths", raw)
	}
	if strings.HasPrefix(p, "-") {
		return "", fmt.Errorf("путь %q не может начинаться с '-'", raw)
	}
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) || (len(p) >= 2 && p[1] == ':') {
		return "", fmt.Errorf("путь %q должен быть относительным к корню репозитория", raw)
	}
	slashed := strings.ReplaceAll(p, `\`, "/")
	for seg := range strings.SplitSeq(slashed, "/") {
		if seg == ".." {
			return "", fmt.Errorf("путь %q содержит запрещенный сегмент '..'", raw)
		}
	}
	cleaned := path.Clean(slashed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "-") {
		return "", fmt.Errorf("путь %q выходит за пределы репозитория или начинается с '-'", raw)
	}
	for seg := range strings.SplitSeq(cleaned, "/") {
		if strings.EqualFold(seg, ".git") {
			return "", fmt.Errorf("путь %q затрагивает служебный каталог .git", raw)
		}
	}
	baseLower := strings.ToLower(path.Base(cleaned))
	if baseLower == ".env" || strings.HasPrefix(baseLower, ".env.") || baseLower == "credentials.json" || baseLower == ".netrc" {
		return "", fmt.Errorf("путь %q относится к защищенным файлам секретов", raw)
	}
	return cleaned, nil
}

func validateRebuildAction(a *OperatorAction) error {
	if len(a.Targets) == 0 {
		a.Targets = []string{"auto"}
	}
	seen := make(map[string]struct{}, len(a.Targets))
	normalized := make([]string, 0, len(a.Targets))
	for _, raw := range a.Targets {
		t := strings.ToLower(strings.TrimSpace(raw))
		switch t {
		case "auto", "install-local", "reload-cp":
		default:
			return fmt.Errorf("недопустимая цель rebuild %q (допустимы: auto, install-local, reload-cp)", raw)
		}
		if _, ok := seen[t]; !ok {
			seen[t] = struct{}{}
			normalized = append(normalized, t)
		}
	}
	sort.Strings(normalized)
	a.Targets = normalized
	return nil
}

func validateGitPushAction(a *OperatorAction) error {
	a.Remote = strings.TrimSpace(a.Remote)
	if a.Remote == "" {
		a.Remote = "origin"
	}
	if !reOperatorRemote.MatchString(a.Remote) {
		return fmt.Errorf("некорректное имя remote %q для git_push", a.Remote)
	}
	a.Branch = strings.TrimSpace(a.Branch)
	if !isValidGitPushBranchName(a.Branch) {
		return fmt.Errorf("некорректное имя ветки %q для git_push", a.Branch)
	}
	return nil
}

func isValidGitPushBranchName(branch string) bool {
	if branch == "" || branch == "HEAD" || !reOperatorBranch.MatchString(branch) {
		return false
	}
	if strings.Contains(branch, "..") || strings.Contains(branch, "//") ||
		strings.HasSuffix(branch, "/") || strings.HasSuffix(branch, ".") {
		return false
	}
	for seg := range strings.SplitSeq(branch, "/") {
		if seg == "" || strings.HasPrefix(seg, ".") || strings.HasSuffix(seg, ".lock") {
			return false
		}
	}
	return true
}

func scanOperatorTextForSecrets(field, text string) error {
	sc, err := getOperatorQueueScanner()
	if err != nil {
		return fmt.Errorf("fail-closed: сканер секретов недоступен: %w", err)
	}
	if findings := sc.DetectSecrets(text); len(findings) > 0 {
		rules := make([]string, 0, len(findings))
		for _, f := range findings {
			rules = append(rules, f.RuleID)
		}
		return fmt.Errorf("fail-closed: обнаружен возможный секрет в поле %s (%s)", field, strings.Join(rules, ", "))
	}
	return nil
}

func operatorActionCanonicalKey(a OperatorAction) string {
	switch a.Kind {
	case OpKindApplyBundle:
		return "apply_bundle:" + a.ChangeSlug
	case OpKindPruneWorktree:
		return "prune_worktree:" + a.WorktreePath
	case OpKindCommitPaths:
		return "commit_paths:" + strings.Join(a.Paths, "\x00") + "\x00" + a.CommitMessage
	case OpKindRebuild:
		return "rebuild:" + strings.Join(a.Targets, ",")
	case OpKindGitPush:
		return "git_push:" + a.Remote + ":" + a.Branch
	default:
		return string(a.Kind) + ":" + a.ID
	}
}

func operatorActionDeterministicID(a OperatorAction) string {
	sum := sha256.Sum256([]byte(operatorActionCanonicalKey(a)))
	return "op-" + hex.EncodeToString(sum[:])[:12]
}

func checkPathAndParentNotSymlink(targetPath string) error {
	parentDir := filepath.Dir(targetPath)
	if pInfo, err := os.Lstat(parentDir); err == nil {
		if pInfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("fail-closed: родительский каталог %s является символической ссылкой", parentDir)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	info, err := os.Lstat(targetPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("fail-closed: файл %s является символической ссылкой", targetPath)
	}
	if info.IsDir() {
		return fmt.Errorf("fail-closed: путь %s является каталогом", targetPath)
	}
	return nil
}

func withOperatorQueueLock(ctx context.Context, repoDir string, fn func(qPath string) error) error {
	commonDir, err := ResolveGitCommonDir(ctx, repoDir)
	if err != nil {
		return fmt.Errorf("определение общего каталога Git: %w", err)
	}
	lockPath := filepath.Join(commonDir, operatorQueueLockName)
	if err := checkPathAndParentNotSymlink(lockPath); err != nil {
		return err
	}
	fl := flock.New(lockPath)
	locked, err := fl.TryLockContext(ctx, 25*time.Millisecond)
	if err != nil {
		return fmt.Errorf("блокировка очереди оператора %s: %w", lockPath, err)
	}
	if !locked {
		return fmt.Errorf("не удалось захватить блокировку очереди оператора %s", lockPath)
	}
	defer func() { _ = fl.Unlock() }()
	return fn(filepath.Join(commonDir, operatorQueueFileName))
}

func loadOperatorQueueFromPath(qPath string) (OperatorQueue, error) {
	if err := checkPathAndParentNotSymlink(qPath); err != nil {
		return OperatorQueue{}, err
	}
	root, err := os.OpenRoot(filepath.Dir(qPath))
	if err != nil {
		return OperatorQueue{}, fmt.Errorf("открытие каталога очереди %s: %w", filepath.Dir(qPath), err)
	}
	defer func() { _ = root.Close() }()

	raw, err := root.ReadFile(filepath.Base(qPath))
	if err != nil {
		if os.IsNotExist(err) {
			return OperatorQueue{Version: operatorQueueVersion, Actions: []OperatorAction{}}, nil
		}
		return OperatorQueue{}, fmt.Errorf("чтение очереди оператора %s: %w", qPath, err)
	}
	var q OperatorQueue
	if err := json.Unmarshal(raw, &q); err != nil {
		return OperatorQueue{}, fmt.Errorf("разбор очереди оператора %s: %w", qPath, err)
	}
	if q.Version == 0 {
		q.Version = operatorQueueVersion
	}
	if q.Actions == nil {
		q.Actions = []OperatorAction{}
	}
	for i := range q.Actions {
		if err := ValidateOperatorAction(&q.Actions[i]); err != nil {
			return OperatorQueue{}, fmt.Errorf("некорректная запись очереди [%d]: %w", i, err)
		}
		id := strings.TrimSpace(q.Actions[i].ID)
		if id == "" {
			q.Actions[i].ID = operatorActionDeterministicID(q.Actions[i])
		} else if !reOperatorID.MatchString(id) {
			return OperatorQueue{}, fmt.Errorf("некорректный идентификатор действия [%d]: %q", i, id)
		}
	}
	return q, nil
}

func saveOperatorQueueToPath(qPath string, q OperatorQueue) error {
	if err := checkPathAndParentNotSymlink(qPath); err != nil {
		return err
	}
	q.Version = operatorQueueVersion
	if q.Actions == nil {
		q.Actions = []OperatorAction{}
	}
	raw, err := json.MarshalIndent(q, "", "  ")
	if err != nil {
		return fmt.Errorf("сериализация очереди оператора: %w", err)
	}
	raw = append(raw, '\n')
	if err := atomicWriteFile(qPath, raw, 0o600); err != nil {
		return fmt.Errorf("атомарная запись очереди оператора %s: %w", qPath, err)
	}
	return nil
}

// LoadOperatorQueue читает и fail-closed валидирует очередь операторских действий.
func LoadOperatorQueue(ctx context.Context, repoDir string) (OperatorQueue, error) {
	qPath, err := OperatorQueuePath(ctx, repoDir)
	if err != nil {
		return OperatorQueue{}, err
	}
	return loadOperatorQueueFromPath(qPath)
}

// EnqueueOperatorAction валидирует, дедуплицирует и атомарно добавляет действие в очередь оператора под flock.
func EnqueueOperatorAction(ctx context.Context, repoDir string, action OperatorAction) (OperatorAction, error) {
	if err := ValidateOperatorAction(&action); err != nil {
		return OperatorAction{}, err
	}
	action.ID = operatorActionDeterministicID(action)
	action.CreatedAt = time.Now().UTC().Format(time.RFC3339)

	err := withOperatorQueueLock(ctx, repoDir, func(qPath string) error {
		q, err := loadOperatorQueueFromPath(qPath)
		if err != nil {
			return err
		}
		key := operatorActionCanonicalKey(action)
		replaced := false
		for i := range q.Actions {
			if operatorActionCanonicalKey(q.Actions[i]) == key || q.Actions[i].ID == action.ID {
				q.Actions[i] = action
				replaced = true
				break
			}
		}
		if !replaced {
			q.Actions = append(q.Actions, action)
		}
		return saveOperatorQueueToPath(qPath, q)
	})
	if err != nil {
		return OperatorAction{}, err
	}
	return action, nil
}

// RemoveOperatorAction удаляет одно действие из очереди по ID и атомарно сохраняет состояние под flock.
func RemoveOperatorAction(ctx context.Context, repoDir, id string) (bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return false, errors.New("идентификатор действия не задан")
	}
	removed := false
	err := withOperatorQueueLock(ctx, repoDir, func(qPath string) error {
		q, err := loadOperatorQueueFromPath(qPath)
		if err != nil {
			return err
		}
		filtered := make([]OperatorAction, 0, len(q.Actions))
		for _, a := range q.Actions {
			if a.ID == id {
				removed = true
				continue
			}
			filtered = append(filtered, a)
		}
		if !removed {
			return nil
		}
		q.Actions = filtered
		return saveOperatorQueueToPath(qPath, q)
	})
	return removed, err
}

// ClearOperatorQueue полностью очищает очередь операторских действий под flock.
func ClearOperatorQueue(ctx context.Context, repoDir string) (int, error) {
	count := 0
	err := withOperatorQueueLock(ctx, repoDir, func(qPath string) error {
		q, err := loadOperatorQueueFromPath(qPath)
		if err != nil {
			return err
		}
		count = len(q.Actions)
		if count == 0 {
			return nil
		}
		q.Actions = []OperatorAction{}
		return saveOperatorQueueToPath(qPath, q)
	})
	return count, err
}

// CountPendingOperatorActions возвращает число ожидающих действий оператора (read-only, best-effort).
func CountPendingOperatorActions(ctx context.Context, repoDir string) int {
	q, err := LoadOperatorQueue(ctx, repoDir)
	if err != nil {
		return 0
	}
	return len(q.Actions)
}
