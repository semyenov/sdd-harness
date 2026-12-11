package ctxclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contextpack"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

var (
	ErrMainWorktree  = errors.New("cannot remove main git worktree")
	ErrWorktreeDirty = errors.New("worktree has uncommitted changes")
)

// WorktreeInfo объединяет метаданные нативного `git worktree list --porcelain` с
// локальной сессией SDD, дрейфом, статусом git и состоянием сокета harnessd.
type WorktreeInfo struct {
	Path       string
	Branch     string
	HeadSHA    string
	IsMain     bool
	Bare       bool
	Detached   bool
	Session    *harness.SessionBinding
	Drifted    bool
	DirtyCount int
	HarnessdOK bool
}

// PrepareWorktreeOptions настраивает создание нового git worktree, привязанного к SDD.
type PrepareWorktreeOptions struct {
	Repo       string
	Branch     string
	BaseRef    string
	Dir        string
	Phase      contracts.SDDPhase
	SpecSlug   string
	PinnedPath string
	Actor      string
}

// PrepareWorktreeResult сообщает путь к подготовленному worktree и привязку сессии.
type PrepareWorktreeResult struct {
	TargetDir string
	Binding   harness.SessionBinding
}

// LoadSessionBinding читает <worktreeRoot>/.ctx/session.json (с fallback на устаревший .context/session.json).
func LoadSessionBinding(worktreeRoot string) (*harness.SessionBinding, error) {
	p := harness.SessionFilePath(worktreeRoot)
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var b harness.SessionBinding
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

// SaveSessionBinding записывает <worktreeRoot>/.ctx/session.json, гарантируя исключение .ctx/ из git.
func SaveSessionBinding(worktreeRoot string, b harness.SessionBinding) error {
	if err := harness.EnsureGitExclude(worktreeRoot, harness.StateDirName+"/"); err != nil {
		return err
	}
	ctxDir := filepath.Join(worktreeRoot, harness.StateDirName)
	if err := os.MkdirAll(ctxDir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(ctxDir, "session.json"), append(raw, '\n'), 0o600); err != nil {
		return err
	}
	// Удаляем устаревший .context/session.json, если он остался от прошлой версии, чтобы не было расхождения.
	_ = os.Remove(filepath.Join(worktreeRoot, harness.LegacyStateDirName, "session.json"))
	return nil
}

// ListWorktrees обнаруживает git worktree через `git -C <repoDir> worktree list --porcelain`
// и обогащает каждую запись данными .context/session.json, дрейфом брифа, числом изменений и статусом harnessd.
func ListWorktrees(ctx context.Context, repoDir, sockPath string) ([]WorktreeInfo, error) {
	return listWorktreesWithOptions(ctx, repoDir, sockPath, true)
}

func listWorktreesWithOptions(ctx context.Context, repoDir, sockPath string, includeGitStatus bool) ([]WorktreeInfo, error) {
	if strings.TrimSpace(repoDir) == "" {
		repoDir = "."
	}
	out, stderr, err := runGit(ctx, repoDir, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("git worktree list: %w: %s", err, strings.TrimSpace(stderr))
	}

	sockOK := false
	if strings.TrimSpace(sockPath) != "" {
		if _, err := os.Stat(sockPath); err == nil {
			sockOK = true
		}
	}

	var list []WorktreeInfo
	var cur *WorktreeInfo
	flush := func() {
		if cur == nil {
			return
		}
		if len(list) == 0 {
			cur.IsMain = true
		}
		cur.HarnessdOK = sockOK
		list = append(list, *cur)
		cur = nil
	}

	for rawLine := range strings.SplitSeq(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			flush()
			continue
		}
		switch {
		case strings.HasPrefix(line, "worktree "):
			flush()
			after, _ := strings.CutPrefix(line, "worktree ")
			cur = &WorktreeInfo{Path: strings.TrimSpace(after)}
		case cur == nil:
			continue
		case strings.HasPrefix(line, "HEAD "):
			after, _ := strings.CutPrefix(line, "HEAD ")
			cur.HeadSHA = strings.TrimSpace(after)
		case strings.HasPrefix(line, "branch "):
			after, _ := strings.CutPrefix(line, "branch ")
			ref := strings.TrimSpace(after)
			cur.Branch = strings.TrimPrefix(ref, "refs/heads/")
		case line == "bare":
			cur.Bare = true
		case line == "detached":
			cur.Detached = true
			if cur.Branch == "" {
				cur.Branch = "DETACHED"
			}
		}
	}
	flush()

	if len(list) == 0 {
		return list, nil
	}
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i := range list {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			enrichWorktree(ctx, &list[i], includeGitStatus)
		})
	}
	wg.Wait()
	return list, nil
}

func enrichWorktree(ctx context.Context, wt *WorktreeInfo, includeGitStatus bool) {
	if wt.Path == "" || wt.Bare {
		return
	}
	if sess, err := LoadSessionBinding(wt.Path); err == nil {
		wt.Session = sess
		if sess.SpecDrifted {
			wt.Drifted = true
		}
	}
	if briefBytes, err := os.ReadFile(harness.StateFilePath(wt.Path, "brief.md")); err == nil {
		if strings.Contains(string(briefBytes), "SPEC DRIFT DETECTED") {
			wt.Drifted = true
		}
	}
	if includeGitStatus {
		stCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if files, err := GitStatus(stCtx, wt.Path); err == nil {
			wt.DirtyCount = len(files)
		}
	}
}

// PrepareWorktree создает новый связанный git worktree, загружает опциональные метаданные спецификации из
// control-plane, материализует .context/ и записывает .context/session.json.
func PrepareWorktree(ctx context.Context, client *Client, opts PrepareWorktreeOptions) (*PrepareWorktreeResult, error) {
	if strings.TrimSpace(opts.Repo) == "" {
		return nil, errors.New("repo path is required")
	}
	if strings.TrimSpace(opts.Branch) == "" {
		return nil, errors.New("branch name is required")
	}
	baseRef := strings.TrimSpace(opts.BaseRef)
	if baseRef == "" {
		baseRef = "HEAD"
	}
	parentDir := strings.TrimSpace(opts.Dir)
	if parentDir == "" {
		parentDir = filepath.Join(opts.Repo, ".worktrees")
	}
	phase := opts.Phase
	if phase == "" {
		phase = contracts.PhaseImplement
	}
	actor := strings.TrimSpace(opts.Actor)
	if actor == "" {
		actor = "dev"
	}

	targetDir := filepath.Join(parentDir, strings.ReplaceAll(opts.Branch, "/", "-"))
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return nil, err
	}
	if _, stderr, err := runGit(ctx, opts.Repo, "worktree", "add", "-b", opts.Branch, targetDir, baseRef); err != nil {
		return nil, fmt.Errorf("git worktree add: %w\n%s", err, strings.TrimSpace(stderr))
	}

	targetDir = canonicalPath(targetDir)

	binding := harness.SessionBinding{
		SessionID:      uuid.NewString(),
		ActorID:        actor,
		RepoName:       filepath.Base(opts.Repo),
		WorktreeRoot:   targetDir,
		Phase:          phase,
		PinnedSpecPath: opts.PinnedPath,
	}

	var specBody string
	if strings.TrimSpace(opts.SpecSlug) != "" {
		if client == nil {
			return nil, errors.New("control-plane client required to fetch spec")
		}
		sp, err := client.GetSpec(ctx, opts.SpecSlug)
		if err != nil {
			return nil, fmt.Errorf("fetch spec %q: %w", opts.SpecSlug, err)
		}
		applySpecToBinding(&binding, sp)
		specBody = sp.BodyText
	}

	materials := fetchContextMaterials(ctx, client, targetDir, binding.SpecSlug, binding.SpecTitle, opts.Branch)
	if _, err := harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot: targetDir,
		SessionID:    binding.SessionID,
		Phase:        binding.Phase,
		SpecSlug:     binding.SpecSlug,
		SpecTitle:    binding.SpecTitle,
		SpecSHA256:   binding.SpecSHA256,
		SpecBody:     specBody,
		Materials:    materials,
	}); err != nil {
		return nil, err
	}
	if err := SaveSessionBinding(targetDir, binding); err != nil {
		return nil, err
	}
	return &PrepareWorktreeResult{
		TargetDir: targetDir,
		Binding:   binding,
	}, nil
}

// PhaseUpdateOptions задает параметры обновления SDD-фазы worktree.
type PhaseUpdateOptions struct {
	Spec                string
	RequireApprovedSpec bool
}

// UpdateWorktreePhase обновляет фазу SDD для worktree в .context/session.json и
// повторно материализует .context/brief.md, не нарушая git status.
func UpdateWorktreePhase(worktreeRoot string, phase contracts.SDDPhase) (*harness.SessionBinding, error) {
	return updateWorktreePhase(worktreeRoot, phase, "", false)
}

// UpdateWorktreePhaseWithSpec обновляет фазу SDD и при необходимости закрепляет указанное
// активное изменение OpenSpec при переходе в фазу implement.
func UpdateWorktreePhaseWithSpec(worktreeRoot string, phase contracts.SDDPhase, changeName string) (*harness.SessionBinding, error) {
	return updateWorktreePhase(worktreeRoot, phase, changeName, false)
}

// UpdateWorktreePhaseWithOptions обновляет фазу SDD с учетом заданных опций, включая
// fail-fast проверку утвержденной спецификации при переходе в фазу implement.
func UpdateWorktreePhaseWithOptions(worktreeRoot string, phase contracts.SDDPhase, opts PhaseUpdateOptions) (*harness.SessionBinding, error) {
	return updateWorktreePhase(worktreeRoot, phase, opts.Spec, opts.RequireApprovedSpec)
}

// ClearArchivedSpecBinding очищает поля спецификации в .context/session.json и возвращает
// фазу spec, если worktree был привязан к заархивированному изменению OpenSpec.
func ClearArchivedSpecBinding(worktreeRoot, archivedChange string) (bool, error) {
	archivedChange = strings.TrimSpace(archivedChange)
	if archivedChange == "" {
		return false, nil
	}
	absRoot, err := filepath.Abs(worktreeRoot)
	if err != nil {
		return false, err
	}
	binding, err := LoadSessionBinding(absRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if strings.TrimSpace(binding.SpecSlug) != archivedChange {
		return false, nil
	}
	binding.Phase = contracts.PhaseSpec
	binding.WorktreeRoot = absRoot
	binding.SpecSlug = ""
	binding.SpecID = ""
	binding.SpecTitle = ""
	binding.SpecSHA256 = ""
	binding.PinnedSpecPath = ""
	binding.SpecApproved = false
	binding.SpecDrifted = false
	_ = os.Remove(filepath.Join(absRoot, harness.StateDirName, "spec.md"))
	_ = os.Remove(filepath.Join(absRoot, harness.LegacyStateDirName, "spec.md"))
	if _, err := harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot:      absRoot,
		SessionID:         binding.SessionID,
		Phase:             binding.Phase,
		LatestSeq:         binding.LastSeenSeq,
		TaskID:            binding.TaskID,
		TaskKey:           binding.TaskKey,
		TaskTitle:         binding.TaskTitle,
		TaskRepoName:      binding.TaskRepoName,
		TaskRepoRole:      binding.TaskRepoRole,
		TaskDocPath:       binding.TaskDocPath,
		TaskURI:           binding.TaskURI,
		PreserveMaterials: true,
	}); err != nil {
		return false, err
	}
	if err := SaveSessionBinding(absRoot, *binding); err != nil {
		return false, err
	}
	return true, nil
}

func updateWorktreePhase(worktreeRoot string, phase contracts.SDDPhase, changeName string, requireApprovedSpec bool) (*harness.SessionBinding, error) {
	switch phase {
	case contracts.PhaseSpec, contracts.PhaseImplement, contracts.PhaseReview:
	default:
		return nil, fmt.Errorf("invalid SDD phase %q", phase)
	}
	absRoot, err := filepath.Abs(worktreeRoot)
	if err != nil {
		return nil, err
	}
	binding, err := LoadSessionBinding(absRoot)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, err
		}
		binding = &harness.SessionBinding{
			SessionID:    uuid.NewString(),
			ActorID:      "dev",
			RepoName:     filepath.Base(absRoot),
			WorktreeRoot: absRoot,
		}
	}
	prevSlug := strings.TrimSpace(binding.SpecSlug)
	binding.Phase = phase
	binding.WorktreeRoot = absRoot

	specBody := ""
	if raw, err := os.ReadFile(harness.StateFilePath(absRoot, "spec.md")); err == nil {
		specBody = string(raw)
	}
	if phase == contracts.PhaseImplement {
		var slug, title, sha, body string
		var ok bool
		trimmedChange := strings.TrimSpace(changeName)
		if trimmedChange != "" {
			slug, title, sha, body, ok = resolveNamedLocalOpenSpec(absRoot, trimmedChange)
			if !ok {
				return nil, fmt.Errorf("cannot pin OpenSpec change %q", trimmedChange)
			}
		} else if prevSlug != "" {
			slug, title, sha, body, ok = resolveNamedLocalOpenSpec(absRoot, prevSlug)
			if !ok && isArchivedLocalOpenSpec(absRoot, prevSlug) {
				active := listValidLocalOpenSpecs(absRoot)
				switch len(active) {
				case 0:
					return nil, fmt.Errorf("pinned spec %q was archived and no valid active OpenSpec change exists under openspec/changes/", prevSlug)
				case 1:
					slug, title, sha, body, ok = resolveNamedLocalOpenSpec(absRoot, active[0])
				default:
					return nil, fmt.Errorf("pinned spec %q was archived and multiple active OpenSpec changes exist (%s); specify --spec <change>", prevSlug, strings.Join(active, ", "))
				}
			}
		} else if !binding.SpecApproved || binding.SpecSHA256 == "" {
			active := listValidLocalOpenSpecs(absRoot)
			switch len(active) {
			case 1:
				slug, title, sha, body, ok = resolveNamedLocalOpenSpec(absRoot, active[0])
			default:
				if len(active) > 1 {
					return nil, fmt.Errorf("multiple active OpenSpec changes exist (%s); specify --spec <change>", strings.Join(active, ", "))
				}
			}
		}
		if ok {
			if binding.SpecSlug != slug {
				binding.SpecID = ""
				binding.PinnedSpecPath = ""
			}
			binding.SpecSlug = slug
			binding.SpecTitle = title
			binding.SpecSHA256 = sha
			binding.SpecApproved = true
			binding.SpecDrifted = false
			specBody = body
		}
		if requireApprovedSpec && (!binding.SpecApproved || strings.TrimSpace(binding.SpecSlug) == "" || strings.TrimSpace(binding.SpecSHA256) == "") {
			if prevSlug != "" {
				changeDir := filepath.Join(absRoot, "openspec", "changes", prevSlug)
				if st, statErr := os.Stat(changeDir); statErr == nil && st.IsDir() {
					return nil, fmt.Errorf("переход в phase implement отклонен: спецификация %q не прошла валидацию или не утверждена; проверьте ее через `ctx agent spec validate --change %s` или укажите валидное изменение через `--spec <change>`", prevSlug, prevSlug)
				}
			}
			return nil, errors.New("переход в phase implement отклонен: отсутствует утвержденная привязка спецификации; укажите валидное изменение через `--spec <change>`, проверьте спецификацию через `ctx agent spec validate` или синхронизируйте ее через `ctx worktree sync` / `ctx worktree prepare`")
		}
	}
	preserveMaterials := prevSlug == strings.TrimSpace(binding.SpecSlug)
	if _, err := harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot:      absRoot,
		SessionID:         binding.SessionID,
		Phase:             binding.Phase,
		SpecSlug:          binding.SpecSlug,
		SpecTitle:         binding.SpecTitle,
		SpecSHA256:        binding.SpecSHA256,
		SpecBody:          specBody,
		SpecDrifted:       binding.SpecDrifted,
		LatestSeq:         binding.LastSeenSeq,
		TaskID:            binding.TaskID,
		TaskKey:           binding.TaskKey,
		TaskTitle:         binding.TaskTitle,
		TaskRepoName:      binding.TaskRepoName,
		TaskRepoRole:      binding.TaskRepoRole,
		TaskDocPath:       binding.TaskDocPath,
		TaskURI:           binding.TaskURI,
		PreserveMaterials: preserveMaterials,
	}); err != nil {
		return nil, err
	}
	if err := SaveSessionBinding(absRoot, *binding); err != nil {
		return nil, err
	}
	return binding, nil
}

// ArchiveChangeOptions управляет единой архивацией OpenSpec, сбросом привязки сессии и синхронизацией контекста.
type ArchiveChangeOptions struct {
	WorktreeDir string
	ChangeName  string
	NoSync      bool
}

// ArchiveChangeResult содержит итоги архивации OpenSpec, очистки привязки и синхронизации control-plane.
type ArchiveChangeResult struct {
	ArchiveDir     string
	BindingCleared bool
	SyncTriggered  bool
	SyncError      string
}

// ArchiveChange выполняет единый сценарий архивации изменения OpenSpec:
// переносит изменение в openspec/changes/archive/ и вливает дельты в openspec/specs/,
// очищает архивную привязку в .context/session.json (сохраняя .context/materials/)
// и инициирует синхронизацию источников control-plane (если не задан NoSync).
func ArchiveChange(ctx context.Context, client *Client, opts ArchiveChangeOptions) (*ArchiveChangeResult, error) {
	dir := strings.TrimSpace(opts.WorktreeDir)
	if dir == "" {
		dir = "."
	}
	change := strings.TrimSpace(opts.ChangeName)
	if change == "" {
		return nil, errors.New("change name is required")
	}
	dst, err := openspec.ArchiveChange(dir, change)
	if err != nil {
		return nil, err
	}
	cleared, err := ClearArchivedSpecBinding(dir, change)
	if err != nil {
		return nil, fmt.Errorf("очистка архивной привязки сессии: %w", err)
	}
	res := &ArchiveChangeResult{
		ArchiveDir:     dst,
		BindingCleared: cleared,
	}
	if !opts.NoSync && client != nil && strings.TrimSpace(client.BaseURL) != "" {
		syncCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if _, syncErr := client.SyncSources(syncCtx, SyncSourcesRequest{}); syncErr != nil {
			res.SyncError = syncErr.Error()
		} else {
			res.SyncTriggered = true
		}
	}
	return res, nil
}

// RepinLocalSpec валидирует обновленное локальное изменение OpenSpec, обновляет .context/spec.md
// и закрепленный SpecSHA256 в .context/session.json с сохранением существующих .context/materials/.
// Возвращает обновленную привязку и прежний SpecSHA256.
func RepinLocalSpec(worktreeRoot, changeName string) (*harness.SessionBinding, string, error) {
	absRoot, err := filepath.Abs(worktreeRoot)
	if err != nil {
		return nil, "", err
	}
	binding, err := LoadSessionBinding(absRoot)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, "", err
		}
		binding = &harness.SessionBinding{
			SessionID:    uuid.NewString(),
			ActorID:      "dev",
			RepoName:     filepath.Base(absRoot),
			WorktreeRoot: absRoot,
			Phase:        contracts.PhaseImplement,
		}
	}
	target := strings.TrimSpace(changeName)
	if target == "" {
		target = strings.TrimSpace(binding.SpecSlug)
	}
	if target == "" {
		active := listValidLocalOpenSpecs(absRoot)
		switch len(active) {
		case 0:
			return nil, "", errors.New("не найдено валидных активных изменений в openspec/changes/")
		case 1:
			target = active[0]
		default:
			return nil, "", fmt.Errorf("найдено несколько активных изменений OpenSpec (%s); укажите <change> явно", strings.Join(active, ", "))
		}
	}
	if issues := openspec.ValidateChange(absRoot, target); len(issues) > 0 {
		return nil, "", fmt.Errorf("изменение OpenSpec %q не прошло валидацию (%d ошибок): %s", target, len(issues), issues[0].String())
	}
	slug, title, sha, body, ok := resolveNamedLocalOpenSpec(absRoot, target)
	if !ok {
		return nil, "", fmt.Errorf("не удалось переприкрепить изменение OpenSpec %q", target)
	}
	prevSHA := binding.SpecSHA256
	binding.WorktreeRoot = absRoot
	if binding.SpecSlug != slug {
		binding.SpecID = ""
		binding.PinnedSpecPath = ""
	}
	binding.SpecSlug = slug
	binding.SpecTitle = title
	binding.SpecSHA256 = sha
	binding.SpecApproved = true
	binding.SpecDrifted = false

	if _, err := harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot:      absRoot,
		SessionID:         binding.SessionID,
		Phase:             binding.Phase,
		SpecSlug:          binding.SpecSlug,
		SpecTitle:         binding.SpecTitle,
		SpecSHA256:        binding.SpecSHA256,
		SpecBody:          body,
		SpecDrifted:       false,
		LatestSeq:         binding.LastSeenSeq,
		TaskID:            binding.TaskID,
		TaskKey:           binding.TaskKey,
		TaskTitle:         binding.TaskTitle,
		TaskRepoName:      binding.TaskRepoName,
		TaskRepoRole:      binding.TaskRepoRole,
		TaskDocPath:       binding.TaskDocPath,
		TaskURI:           binding.TaskURI,
		PreserveMaterials: true,
	}); err != nil {
		return nil, "", err
	}
	if err := SaveSessionBinding(absRoot, *binding); err != nil {
		return nil, "", err
	}
	return binding, prevSHA, nil
}

// LocalOpenSpecSHA256 возвращает дайджест, используемый для закрепления именованного локального изменения OpenSpec.
func LocalOpenSpecSHA256(worktreeRoot, changeName string) (string, bool) {
	_, _, sha, _, ok := resolveNamedLocalOpenSpec(worktreeRoot, changeName)
	return sha, ok
}

// resolveNamedLocalOpenSpec валидирует конкретное активное изменение в openspec/changes/<changeName>
// и возвращает объединенное тело спецификации возможностей и дайджест SHA-256.
func resolveNamedLocalOpenSpec(worktreeRoot, changeName string) (slug, title, sha, body string, ok bool) {
	changeName = strings.TrimSpace(changeName)
	if changeName == "" || changeName == "archive" || strings.Contains(changeName, "/") || strings.Contains(changeName, "\\") {
		return "", "", "", "", false
	}
	if len(openspec.ValidateChange(worktreeRoot, changeName)) > 0 {
		return "", "", "", "", false
	}
	combined, digest, ok := openspec.ChangeSpecBundle(worktreeRoot, changeName)
	if !ok {
		return "", "", "", "", false
	}
	return changeName, "OpenSpec change: " + changeName, digest, combined, true
}

func listValidLocalOpenSpecs(worktreeRoot string) []string {
	changesDir := filepath.Join(worktreeRoot, "openspec", "changes")
	entries, err := os.ReadDir(changesDir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() && e.Name() != "archive" && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	var valid []string
	for _, name := range names {
		if _, _, _, _, ok := resolveNamedLocalOpenSpec(worktreeRoot, name); ok {
			valid = append(valid, name)
		}
	}
	return valid
}

func findArchivedLocalOpenSpecDirs(worktreeRoot, slug string) []string {
	slug = strings.TrimSpace(slug)
	if slug == "" || slug == "." || slug == ".." || strings.ContainsAny(slug, `/\`) {
		return nil
	}
	archiveDir := filepath.Join(worktreeRoot, "openspec", "changes", "archive")
	entries, err := os.ReadDir(archiveDir)
	if err != nil {
		return nil
	}
	var matched []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if e.Name() == slug || isDatedArchiveDirName(e.Name(), slug) {
			matched = append(matched, e.Name())
		}
	}
	return matched
}

func isDatedArchiveDirName(name, slug string) bool {
	if len(name) != 11+len(slug) {
		return false
	}
	if name[4] != '-' || name[7] != '-' || name[10] != '-' {
		return false
	}
	for _, idx := range []int{0, 1, 2, 3, 5, 6, 8, 9} {
		if name[idx] < '0' || name[idx] > '9' {
			return false
		}
	}
	return name[11:] == slug
}

func isArchivedLocalOpenSpec(worktreeRoot, slug string) bool {
	return len(findArchivedLocalOpenSpecDirs(worktreeRoot, slug)) > 0
}

// SyncWorktreeContext загружает закрепленную (или явно запрошенную) спецификацию из control-plane,
// сбрасывает SpecDrifted, обновляет .ctx/session.json и повторно материализует .ctx/{brief.md,spec.md}.
// Загрузка материалов из /api/v1/context/pack выполняется в режиме best-effort для сохранения обратной совместимости.
func SyncWorktreeContext(ctx context.Context, client *Client, worktreeRoot, specSlug string) (*harness.SessionBinding, error) {
	binding, _, err := syncWorktreeContext(ctx, client, worktreeRoot, specSlug)
	return binding, err
}

// SyncWorktreeContextStrict выполняет то же обновление локального .ctx/, но также возвращает ошибку
// сборки контекст-пакета (POST /api/v1/context/pack), если она произошла, чтобы финализация не рапортовала
// об успешном обновлении локального контекста при сбое control-plane.
func SyncWorktreeContextStrict(ctx context.Context, client *Client, worktreeRoot, specSlug string) (*harness.SessionBinding, error) {
	binding, packErr, err := syncWorktreeContext(ctx, client, worktreeRoot, specSlug)
	if err != nil {
		return binding, err
	}
	if packErr != nil {
		return binding, fmt.Errorf("fetch context pack: %w", packErr)
	}
	return binding, nil
}

func syncWorktreeContext(ctx context.Context, client *Client, worktreeRoot, specSlug string) (*harness.SessionBinding, error, error) {
	absRoot, err := filepath.Abs(worktreeRoot)
	if err != nil {
		return nil, nil, err
	}
	binding, err := LoadSessionBinding(absRoot)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, nil, err
		}
		binding = &harness.SessionBinding{
			SessionID:    uuid.NewString(),
			ActorID:      "dev",
			RepoName:     filepath.Base(absRoot),
			WorktreeRoot: absRoot,
			Phase:        contracts.PhaseImplement,
		}
	}

	slug := strings.TrimSpace(specSlug)
	if slug == "" {
		slug = binding.SpecSlug
	}

	var specBody string
	if slug != "" && client != nil {
		sp, err := client.GetSpec(ctx, slug)
		if err != nil {
			if !(IsStatus(err, 404) && specSlug == "") {
				return nil, nil, fmt.Errorf("fetch spec %q: %w", slug, err)
			}
		} else {
			applySpecToBinding(binding, sp)
			specBody = sp.BodyText
		}
	}
	if specBody == "" {
		if raw, err := os.ReadFile(harness.StateFilePath(absRoot, "spec.md")); err == nil {
			specBody = string(raw)
		}
	}

	materials, packErr := fetchContextMaterialsWithError(ctx, client, absRoot, binding.SpecSlug, binding.SpecTitle, "")
	binding.SpecDrifted = false
	binding.WorktreeRoot = absRoot
	if _, err := harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot:      absRoot,
		SessionID:         binding.SessionID,
		Phase:             binding.Phase,
		SpecSlug:          binding.SpecSlug,
		SpecTitle:         binding.SpecTitle,
		SpecSHA256:        binding.SpecSHA256,
		SpecBody:          specBody,
		SpecDrifted:       false,
		LatestSeq:         binding.LastSeenSeq,
		TaskID:            binding.TaskID,
		TaskKey:           binding.TaskKey,
		TaskTitle:         binding.TaskTitle,
		TaskRepoName:      binding.TaskRepoName,
		TaskRepoRole:      binding.TaskRepoRole,
		TaskDocPath:       binding.TaskDocPath,
		TaskURI:           binding.TaskURI,
		Materials:         materials,
		PreserveMaterials: packErr != nil,
	}); err != nil {
		return nil, packErr, err
	}
	if err := SaveSessionBinding(absRoot, *binding); err != nil {
		return nil, packErr, err
	}
	return binding, packErr, nil
}

// fetchContextMaterials запрашивает гибридный пакет контекста задачи у control-plane (best-effort)
// и адаптирует его в элементы harness.ContextMaterial для материализации в .ctx/materials/.
func fetchContextMaterials(ctx context.Context, client *Client, worktreeRoot, specSlug, specTitle, branch string) []harness.ContextMaterial {
	materials, err := fetchContextMaterialsWithError(ctx, client, worktreeRoot, specSlug, specTitle, branch)
	if err != nil {
		return nil
	}
	return materials
}

func fetchContextMaterialsWithError(ctx context.Context, client *Client, worktreeRoot, specSlug, specTitle, branch string) ([]harness.ContextMaterial, error) {
	if client == nil || strings.TrimSpace(client.BaseURL) == "" {
		return nil, nil
	}
	query := deriveTaskQuery(worktreeRoot, specSlug, specTitle, branch)
	pack, err := client.BuildContextPack(ctx, contextpack.Request{
		Query:    query,
		SpecSlug: specSlug,
		Limit:    contextpack.DefaultLimit,
		MaxBytes: contextpack.DefaultMaxBytes,
	})
	if err != nil {
		return nil, err
	}
	if pack == nil || len(pack.Materials) == 0 {
		return nil, nil
	}
	out := make([]harness.ContextMaterial, 0, len(pack.Materials))
	for _, m := range pack.Materials {
		out = append(out, harness.ContextMaterial{
			Ref:       m.MaterialID,
			Title:     m.Title,
			Source:    fmt.Sprintf("%s (%s)", m.Zone, m.Reason),
			VikingURI: m.VikingURI,
			SHA256:    m.BlobSHA256,
			Body:      m.BodyText,
		})
	}
	return out, nil
}

func deriveTaskQuery(worktreeRoot, specSlug, specTitle, branch string) string {
	var parts []string
	if s := strings.TrimSpace(specSlug); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(specTitle); s != "" && !strings.EqualFold(s, specSlug) {
		parts = append(parts, s)
	}
	if b := strings.TrimSpace(branch); b != "" && b != "main" && b != "master" && b != "develop" && b != "HEAD" {
		isCfgBase := false
		if cfg, err := openspec.LoadConfig(worktreeRoot); err == nil && cfg != nil && cfg.BaseBranch != "" && b == cfg.BaseBranch {
			isCfgBase = true
		}
		if !isCfgBase {
			parts = append(parts, strings.NewReplacer("/", " ", "-", " ", "_", " ").Replace(b))
		}
	}
	// Извлекаем заголовок / первые строки из активного openspec/changes/*/proposal.md, если он есть.
	changesDir := filepath.Join(worktreeRoot, "openspec", "changes")
	if entries, err := os.ReadDir(changesDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() || e.Name() == "archive" {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(changesDir, e.Name(), "proposal.md"))
			if err != nil {
				continue
			}
			for line := range strings.SplitSeq(string(raw), "\n") {
				line = strings.TrimSpace(line)
				if after, ok := strings.CutPrefix(line, "# "); ok {
					parts = append(parts, strings.TrimSpace(after))
					break
				}
			}
			break
		}
	}
	q := strings.TrimSpace(strings.Join(parts, " "))
	if len(q) > 240 {
		q = q[:240]
	}
	return q
}

// RemoveWorktree безопасно удаляет связанный git worktree после проверки, что это не основной
// worktree, и проверки отсутствия незафиксированных изменений, если не задан forceDirty.
func RemoveWorktree(ctx context.Context, repoDir, targetPath string, forceDirty bool) error {
	if strings.TrimSpace(targetPath) == "" {
		return errors.New("worktree path is required")
	}
	worktrees, err := ListWorktrees(ctx, repoDir, "")
	if err != nil {
		return err
	}
	targetAbs := strings.TrimSpace(targetPath)
	if !filepath.IsAbs(targetAbs) && strings.TrimSpace(repoDir) != "" {
		targetAbs = filepath.Join(repoDir, targetAbs)
	}
	targetClean := canonicalPath(targetAbs)
	var matched *WorktreeInfo
	for i := range worktrees {
		if canonicalPath(worktrees[i].Path) == targetClean {
			matched = &worktrees[i]
			break
		}
	}
	if matched != nil && matched.IsMain {
		return ErrMainWorktree
	}
	if !forceDirty {
		if files, err := GitStatus(ctx, targetClean); err == nil && len(files) > 0 {
			return fmt.Errorf("%w (%d modified/untracked files)", ErrWorktreeDirty, len(files))
		}
	}
	args := []string{"worktree", "remove"}
	if forceDirty {
		args = append(args, "--force")
	}
	args = append(args, targetClean)
	if _, stderr, err := runGit(ctx, repoDir, args...); err != nil {
		return fmt.Errorf("git worktree remove: %w: %s", err, strings.TrimSpace(stderr))
	}
	// После git worktree remove в каталоге могут остаться только gitignored-артефакты (.ctx/.context/.DS_Store).
	// Удаляем остаток, чтобы в .worktrees/ не копились пустые оболочки.
	if entries, rErr := os.ReadDir(targetClean); rErr == nil {
		onlyHarnessJunk := true
		for _, e := range entries {
			switch e.Name() {
			case harness.StateDirName, harness.LegacyStateDirName, ".DS_Store":
			default:
				onlyHarnessJunk = false
			}
		}
		if onlyHarnessJunk {
			_ = os.RemoveAll(targetClean)
		}
	}
	return nil
}

func applySpecToBinding(b *harness.SessionBinding, sp *store.SpecRecord) {
	b.SpecID = sp.ID
	b.SpecSlug = sp.Slug
	b.SpecTitle = sp.Title
	b.SpecSHA256 = sp.ApprovedSHA256
	if b.SpecSHA256 == "" {
		b.SpecSHA256 = sp.CurrentSHA256
	}
	b.SpecApproved = sp.Status == contracts.SpecApproved
	b.SpecDrifted = false
}

func canonicalPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = filepath.Clean(p)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	return abs
}
