package ctxclient

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// TaskStage представляет явный 5-этапный конвейер SDD, отображаемый в TUI.
type TaskStage string

const (
	StageTask   TaskStage = "TASK"
	StageSpec   TaskStage = "SPEC"
	StageImpl   TaskStage = "IMPL"
	StageVerify TaskStage = "VERIFY"
	StageDone   TaskStage = "DONE"
)

// WorkspaceTaskItem представляет одну активную задачу или worktree в управляемом мультирепозиторном портфеле.
type WorkspaceTaskItem struct {
	ID             string // стабильный уникальный ключ (канонический workDir + "::" + changeName)
	Title          string
	Slug           string
	TaskKey        string
	RepoName       string
	RepoRole       string // analytics | architecture | code
	RepoPath       string
	WorkDir        string // директория worktree (code) или директория репозитория (analytics/architecture)
	Branch         string
	IsMain         bool
	DirtyCount     int
	Drifted        bool
	Phase          contracts.SDDPhase
	Stage          TaskStage
	ChangeName     string
	ChangeDir      string
	DoneTasks      int
	TotalTasks     int
	SpecIssues     int
	TaskDocPath    string
	TaskURI        string
	TargetRepoPath string
	Session        *harness.SessionBinding
}

// CreateRepoTaskOptions настраивает создание задачи/изменения OpenSpec в любом управляемом репозитории.
type CreateRepoTaskOptions struct {
	Repo           ManagedRepo
	Title          string
	TaskKey        string
	Why            string
	TaskURI        string
	TargetRepoPath string
	BaseRef        string
	ParentDir      string
	Actor          string
}

// CreateRepoTaskResult описывает созданную задачу, рабочую директорию и сохраненную привязку сессии.
type CreateRepoTaskResult struct {
	Slug        string
	TaskKey     string
	Title       string
	Repo        ManagedRepo
	WorkDir     string
	Branch      string
	ChangeDir   string
	TaskDocPath string
	Binding     harness.SessionBinding
}

// TransitionTaskOptions настраивает перевод задачи в реализацию кода.
type TransitionTaskOptions struct {
	SourceDir     string
	ChangeName    string
	TargetRepo    ManagedRepo
	TargetPhase   contracts.SDDPhase
	BaseRef       string
	ParentDir     string
	Actor         string
	ValidateFirst bool
}

// TransitionTaskResult описывает завершенный или заблокированный переход к реализации.
type TransitionTaskResult struct {
	WorktreeDir      string
	Branch           string
	ChangeName       string
	Phase            contracts.SDDPhase
	Binding          harness.SessionBinding
	MaterializedDocs int
	ValidationIssues []openspec.Issue
}

// ComputeTaskStage отображает состояние worktree/репозитория на один из 5 явных этапов конвейера SDD.
func ComputeTaskStage(role string, phase contracts.SDDPhase, change *OpenSpecChangeInfo, dirtyCount int, checksPassed bool) TaskStage {
	if role == RepoRoleAnalytics || role == RepoRoleArchitecture {
		if change == nil {
			return StageTask
		}
		if IsScaffoldPlaceholder(change) {
			return StageTask
		}
		return StageSpec
	}

	if change == nil {
		if phase == contracts.PhaseImplement {
			if checksPassed && dirtyCount == 0 {
				return StageDone
			}
			if checksPassed || dirtyCount > 0 {
				return StageVerify
			}
			return StageImpl
		}
		return StageTask
	}

	switch phase {
	case contracts.PhaseReview:
		if checksPassed && dirtyCount == 0 {
			return StageDone
		}
		return StageVerify
	case contracts.PhaseImplement:
		if checksPassed && dirtyCount == 0 && (change.TotalTasks == 0 || change.DoneTasks >= change.TotalTasks) {
			return StageDone
		}
		if checksPassed || (change.TotalTasks > 0 && change.DoneTasks >= change.TotalTasks && dirtyCount > 0) {
			return StageVerify
		}
		return StageImpl
	default:
		if IsScaffoldPlaceholder(change) {
			return StageTask
		}
		return StageSpec
	}
}

// CreateRepoTask создает задачу/изменение OpenSpec в любом настроенном управляемом репозитории
// (`analytics`, `architecture` или `code`) с безопасной для кириллицы транслитерацией slug и
// сохранением метаданных привязки задачи в `.context/session.json` и `proposal.md`.
func CreateRepoTask(ctx context.Context, client *Client, opts CreateRepoTaskOptions) (*CreateRepoTaskResult, error) {
	repo, err := NormalizeManagedRepo(opts.Repo)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(opts.Title)
	taskKey := strings.TrimSpace(opts.TaskKey)
	if title == "" {
		return nil, errors.New("task title is required")
	}
	if strings.Contains(title, "..") {
		return nil, fmt.Errorf("invalid task title %q: '..' is not allowed", title)
	}
	slug := NormalizeSlug(title)
	if slug == "" && taskKey != "" {
		slug = NormalizeSlug(taskKey)
	}
	if slug == "" {
		return nil, fmt.Errorf("invalid task title %q: must contain letters or digits", title)
	}
	if taskKey == "" {
		taskKey = slug
	}
	actor := strings.TrimSpace(opts.Actor)
	if actor == "" {
		actor = "dev"
	}
	targetRepoPath := ""
	if p := strings.TrimSpace(opts.TargetRepoPath); p != "" {
		targetRepoPath = canonicalPath(p)
	}

	taskDocRel := filepath.ToSlash(filepath.Join("openspec", "changes", slug, "proposal.md"))
	var workDir, branch string
	var binding harness.SessionBinding

	if repo.Role == RepoRoleCode {
		parentDir := strings.TrimSpace(opts.ParentDir)
		if parentDir == "" {
			mainRoot := repo.Path
			if wts, wtErr := ListWorktrees(ctx, repo.Path, ""); wtErr == nil {
				for _, wt := range wts {
					if wt.IsMain && wt.Path != "" {
						mainRoot = wt.Path
						break
					}
				}
			}
			parentDir = filepath.Join(mainRoot, ".worktrees")
		}
		baseRef := strings.TrimSpace(opts.BaseRef)
		if baseRef == "" {
			baseRef = strings.TrimSpace(repo.DefaultBaseRef)
		}
		if baseRef == "" {
			baseRef = "HEAD"
		}
		branch = "feat/" + slug
		prep, err := PrepareWorktree(ctx, client, PrepareWorktreeOptions{
			Repo:    repo.Path,
			Branch:  branch,
			BaseRef: baseRef,
			Dir:     parentDir,
			Phase:   contracts.PhaseSpec,
			Actor:   actor,
		})
		if err != nil {
			return nil, err
		}
		workDir = prep.TargetDir
		binding = prep.Binding
	} else {
		workDir = repo.Path
		if err := os.MkdirAll(workDir, 0o755); err != nil {
			return nil, fmt.Errorf("ensure repo dir %s: %w", workDir, err)
		}
		if br, brErr := GitCurrentBranch(ctx, workDir); brErr == nil {
			branch = br
		}
		if existing, loadErr := LoadSessionBinding(workDir); loadErr == nil && existing != nil {
			binding = *existing
		} else {
			binding = harness.SessionBinding{
				SessionID: uuid.NewString(),
				ActorID:   actor,
				RepoName:  repo.Name,
			}
		}
		binding.WorktreeRoot = workDir
		binding.Phase = contracts.PhaseSpec
	}

	changeDir, err := ScaffoldOpenSpecChange(workDir, slug, slug, title, opts.Why)
	if err != nil {
		if repo.Role == RepoRoleCode {
			_ = RemoveWorktree(ctx, repo.Path, workDir, true)
		}
		return nil, fmt.Errorf("scaffold openspec change %q: %w", slug, err)
	}

	if _, err := SharedTaskID(changeDir, true); err != nil {
		return nil, err
	}

	// Встраиваем метаданные привязки задачи в proposal.md, чтобы многозадачные репозитории сохраняли привязку для каждого изменения.
	if err := annotateProposalLinkage(filepath.Join(changeDir, "proposal.md"), taskKey, repo, opts.TaskURI, targetRepoPath); err != nil {
		return nil, err
	}

	binding.RepoName = repo.Name
	binding.WorktreeRoot = workDir
	binding.Phase = contracts.PhaseSpec
	binding.SpecSlug = slug
	binding.SpecTitle = title
	binding.TaskKey = taskKey
	binding.TaskTitle = title
	binding.TaskRepoName = repo.Name
	binding.TaskRepoRole = repo.Role
	binding.TaskRepoPath = repo.Path
	binding.TaskDocPath = taskDocRel
	binding.TaskURI = strings.TrimSpace(opts.TaskURI)
	if targetRepoPath != "" {
		binding.TargetRepoPath = targetRepoPath
	}

	materials := fetchContextMaterials(ctx, client, workDir, binding.SpecSlug, binding.SpecTitle, branch)
	if _, err := harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot: workDir,
		SessionID:    binding.SessionID,
		Phase:        binding.Phase,
		SpecSlug:     binding.SpecSlug,
		SpecTitle:    binding.SpecTitle,
		SpecSHA256:   binding.SpecSHA256,
		TaskKey:      binding.TaskKey,
		TaskTitle:    binding.TaskTitle,
		TaskRepoName: binding.TaskRepoName,
		TaskRepoRole: binding.TaskRepoRole,
		TaskDocPath:  binding.TaskDocPath,
		TaskURI:      binding.TaskURI,
		Materials:    materials,
	}); err != nil {
		return nil, fmt.Errorf("materialize .context in %s: %w", workDir, err)
	}
	if err := SaveSessionBinding(workDir, binding); err != nil {
		return nil, fmt.Errorf("save session binding in %s: %w", workDir, err)
	}

	return &CreateRepoTaskResult{
		Slug:        slug,
		TaskKey:     taskKey,
		Title:       title,
		Repo:        repo,
		WorkDir:     workDir,
		Branch:      branch,
		ChangeDir:   changeDir,
		TaskDocPath: taskDocRel,
		Binding:     binding,
	}, nil
}

// TransitionTaskToImplement выполняет один из двух переходов:
//  1. Переводит worktree кода из phase=spec в phase=implement после валидации его изменения OpenSpec, ИЛИ
//  2. Переводит задачу репозитория analytics/architecture в связанный worktree целевого репозитория кода,
//     сохраняя метаданные привязки задачи и материализуя связанный документ задачи и пакет контекста
//     в .context/materials/.
func TransitionTaskToImplement(ctx context.Context, client *Client, opts TransitionTaskOptions) (*TransitionTaskResult, error) {
	sourceDir := strings.TrimSpace(opts.SourceDir)
	if sourceDir == "" {
		return nil, errors.New("source directory is required")
	}
	sourceDir = canonicalPath(sourceDir)

	sourceSession, _ := LoadSessionBinding(sourceDir)
	sourceChanges, _ := ListOpenSpecChanges(sourceDir)
	sourceBranch, _ := GitCurrentBranch(ctx, sourceDir)

	changeName := strings.TrimSpace(opts.ChangeName)
	var sourceChange *OpenSpecChangeInfo
	if changeName != "" {
		for i := range sourceChanges {
			if sourceChanges[i].Name == changeName {
				sourceChange = &sourceChanges[i]
				break
			}
		}
		if sourceChange == nil && opts.ValidateFirst {
			return nil, fmt.Errorf("OpenSpec change %q is no longer active", changeName)
		}
	}
	if sourceChange == nil {
		sourceChange = ResolveActiveChange(sourceDir, sourceBranch, sourceSession, sourceChanges)
		if sourceChange != nil && changeName == "" {
			changeName = sourceChange.Name
		}
	}
	if changeName == "" && sourceSession != nil {
		changeName = strings.TrimSpace(sourceSession.SpecSlug)
	}

	targetPhase := opts.TargetPhase
	if targetPhase == "" {
		targetPhase = contracts.PhaseImplement
	}

	// Определяем, является ли это межрепозиторным переходом (analytics/architecture -> code)
	// или переходом на месте в worktree кода (spec -> implement).
	targetRepoPath := strings.TrimSpace(opts.TargetRepo.Path)
	if targetRepoPath == "" && sourceSession != nil {
		targetRepoPath = strings.TrimSpace(sourceSession.TargetRepoPath)
	}
	sourceRole := ""
	if sourceSession != nil {
		sourceRole = strings.ToLower(strings.TrimSpace(sourceSession.TaskRepoRole))
	}
	isCrossRepo := false
	if targetRepoPath != "" {
		canonTarget := canonicalPath(targetRepoPath)
		if sourceRole == RepoRoleAnalytics || sourceRole == RepoRoleArchitecture || canonTarget != sourceDir {
			// Проверяем, не является ли sourceDir уже worktree репозитория targetRepoPath.
			isWorktreeOfTarget := false
			if wts, err := ListWorktrees(ctx, canonTarget, ""); err == nil {
				for _, wt := range wts {
					if canonicalPath(wt.Path) == sourceDir {
						isWorktreeOfTarget = true
						break
					}
				}
			}
			if !isWorktreeOfTarget {
				isCrossRepo = true
			}
		}
	}

	// Случай 1: переход spec -> implement на месте в worktree кода.
	if !isCrossRepo {
		if opts.ValidateFirst && changeName != "" {
			if issues := openspec.ValidateChange(sourceDir, changeName); len(issues) > 0 {
				return &TransitionTaskResult{
					WorktreeDir:      sourceDir,
					Branch:           sourceBranch,
					ChangeName:       changeName,
					ValidationIssues: issues,
				}, fmt.Errorf("openspec validation failed with %d issue(s): %s", len(issues), issues[0].String())
			}
		}
		binding, err := updateWorktreePhase(sourceDir, targetPhase, changeName)
		if err != nil {
			return nil, err
		}
		return &TransitionTaskResult{
			WorktreeDir: sourceDir,
			Branch:      sourceBranch,
			ChangeName:  changeName,
			Phase:       binding.Phase,
			Binding:     *binding,
		}, nil
	}

	// Случай 2: межрепозиторный переход analytics/architecture -> репозиторий кода.
	targetRepoInput := opts.TargetRepo
	if strings.TrimSpace(targetRepoInput.Path) == "" {
		targetRepoInput.Path = targetRepoPath
	}
	if strings.TrimSpace(targetRepoInput.Role) == "" {
		targetRepoInput.Role = RepoRoleCode
	}
	targetRepo, err := NormalizeManagedRepo(targetRepoInput)
	if err != nil {
		return nil, fmt.Errorf("invalid target code repository: %w", err)
	}

	// Извлекаем метаданные привязки задачи из исходной сессии и/или proposal.md.
	taskKey := ""
	taskTitle := ""
	taskRepoName := filepath.Base(sourceDir)
	taskRepoRole := sourceRole
	taskRepoPath := sourceDir
	taskDocPath := ""
	taskURI := ""

	if sourceSession != nil && (sourceChange == nil || sourceSession.SpecSlug == sourceChange.Name) {
		taskKey = strings.TrimSpace(sourceSession.TaskKey)
		taskTitle = strings.TrimSpace(sourceSession.TaskTitle)
		if taskTitle == "" {
			taskTitle = strings.TrimSpace(sourceSession.SpecTitle)
		}
		if strings.TrimSpace(sourceSession.TaskRepoName) != "" {
			taskRepoName = strings.TrimSpace(sourceSession.TaskRepoName)
		}
		if strings.TrimSpace(sourceSession.TaskRepoRole) != "" {
			taskRepoRole = strings.TrimSpace(sourceSession.TaskRepoRole)
		}
		if strings.TrimSpace(sourceSession.TaskRepoPath) != "" {
			taskRepoPath = canonicalPath(sourceSession.TaskRepoPath)
		}
		taskDocPath = strings.TrimSpace(sourceSession.TaskDocPath)
		taskURI = strings.TrimSpace(sourceSession.TaskURI)
	}
	if sourceChange != nil {
		meta := parseProposalMetadata(filepath.Join(sourceChange.Dir, "proposal.md"))
		if meta.Title != "" && (taskTitle == "" || sourceSession == nil || sourceSession.SpecSlug != sourceChange.Name) {
			taskTitle = meta.Title
		}
		if meta.TaskKey != "" && (taskKey == "" || sourceSession == nil || sourceSession.SpecSlug != sourceChange.Name) {
			taskKey = meta.TaskKey
		}
		if meta.TaskURI != "" && taskURI == "" {
			taskURI = meta.TaskURI
		}
		if meta.RepoName != "" {
			taskRepoName = meta.RepoName
		}
		if meta.RepoRole != "" {
			taskRepoRole = meta.RepoRole
		}
		taskDocPath = filepath.ToSlash(filepath.Join("openspec", "changes", sourceChange.Name, "proposal.md"))
	}
	if taskRepoRole == "" {
		taskRepoRole = RepoRoleAnalytics
	}

	slug := NormalizeSlug(changeName)
	if slug == "" {
		slug = NormalizeSlug(taskTitle)
	}
	if slug == "" {
		slug = NormalizeSlug(taskKey)
	}
	if slug == "" {
		return nil, errors.New("cannot derive target worktree slug from source task")
	}
	if taskKey == "" {
		taskKey = slug
	}
	if taskTitle == "" {
		taskTitle = slug
	}
	if taskDocPath == "" && sourceChange != nil {
		taskDocPath = filepath.ToSlash(filepath.Join("openspec", "changes", sourceChange.Name, "proposal.md"))
	}

	// Валидируем исходный OpenSpec, если запрошено и изменение присутствует.
	if opts.ValidateFirst && sourceChange != nil {
		if issues := openspec.ValidateChange(sourceDir, sourceChange.Name); len(issues) > 0 {
			return &TransitionTaskResult{
				WorktreeDir:      sourceDir,
				Branch:           sourceBranch,
				ChangeName:       sourceChange.Name,
				ValidationIssues: issues,
			}, fmt.Errorf("source openspec validation failed with %d issue(s): %s", len(issues), issues[0].String())
		}
	}

	branch := "feat/" + slug
	actor := strings.TrimSpace(opts.Actor)
	if actor == "" {
		if sourceSession != nil && sourceSession.ActorID != "" {
			actor = sourceSession.ActorID
		} else {
			actor = "dev"
		}
	}

	// Активируем существующий worktree кода для feat/<slug>, если он уже есть, иначе создаем новый.
	var targetWorktree string
	var binding harness.SessionBinding
	existingWTs, _ := ListWorktrees(ctx, targetRepo.Path, "")
	for _, wt := range existingWTs {
		if wt.Branch == branch || (wt.Session != nil && wt.Session.SpecSlug == slug && !wt.IsMain) {
			targetWorktree = canonicalPath(wt.Path)
			if wt.Session != nil {
				binding = *wt.Session
			}
			break
		}
	}

	if targetWorktree == "" {
		parentDir := strings.TrimSpace(opts.ParentDir)
		if parentDir == "" {
			mainRoot := targetRepo.Path
			for _, wt := range existingWTs {
				if wt.IsMain && wt.Path != "" {
					mainRoot = wt.Path
					break
				}
			}
			parentDir = filepath.Join(mainRoot, ".worktrees")
		}
		baseRef := strings.TrimSpace(opts.BaseRef)
		if baseRef == "" {
			baseRef = strings.TrimSpace(targetRepo.DefaultBaseRef)
		}
		if baseRef == "" {
			baseRef = "HEAD"
		}
		prep, err := PrepareWorktree(ctx, client, PrepareWorktreeOptions{
			Repo:    targetRepo.Path,
			Branch:  branch,
			BaseRef: baseRef,
			Dir:     parentDir,
			Phase:   contracts.PhaseSpec,
			Actor:   actor,
		})
		if err != nil {
			return nil, fmt.Errorf("create code worktree in %s: %w", targetRepo.Name, err)
		}
		targetWorktree = prep.TargetDir
		binding = prep.Binding
	} else if binding.SessionID == "" {
		binding = harness.SessionBinding{
			SessionID:    uuid.NewString(),
			ActorID:      actor,
			RepoName:     targetRepo.Name,
			WorktreeRoot: targetWorktree,
		}
	}

	// Гарантируем наличие изменения OpenSpec в worktree кода (копируя исходное изменение при наличии или создавая каркас).
	dstChangeDir := filepath.Join(targetWorktree, "openspec", "changes", slug)
	if _, statErr := os.Stat(dstChangeDir); os.IsNotExist(statErr) {
		if sourceChange != nil && sourceChange.Dir != "" {
			if err := copyDir(sourceChange.Dir, dstChangeDir); err != nil {
				return nil, fmt.Errorf("copy openspec change into code worktree: %w", err)
			}
			cfgPath := filepath.Join(targetWorktree, "openspec", "config.yaml")
			if _, err := os.Stat(cfgPath); os.IsNotExist(err) {
				_ = os.MkdirAll(filepath.Dir(cfgPath), 0o755)
				_ = os.WriteFile(cfgPath, []byte("schema: spec-driven\n"), 0o644)
			}
		} else {
			why := fmt.Sprintf("Implement linked %s task %s (%s).", taskRepoRole, taskKey, taskTitle)
			if _, err := ScaffoldOpenSpecChange(targetWorktree, slug, slug, taskTitle, why); err != nil {
				return nil, fmt.Errorf("scaffold code openspec change: %w", err)
			}
		}
	}

	if sourceChange != nil && sourceChange.Dir != "" {
		if origin, e := SharedTaskID(sourceChange.Dir, false); e == nil {
			targetID, e := SharedTaskID(dstChangeDir, false)
			if errors.Is(e, os.ErrNotExist) {
				f, openErr := os.OpenFile(filepath.Join(dstChangeDir, ".task-id"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
				if openErr != nil {
					return nil, openErr
				}
				_, writeErr := fmt.Fprintln(f, origin)
				closeErr := f.Close()
				if writeErr != nil {
					return nil, writeErr
				}
				if closeErr != nil {
					return nil, closeErr
				}
			} else if e != nil || targetID != origin {
				return nil, fmt.Errorf("target change belongs to another shared task")
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			return nil, e
		}
	}
	// Собираем материалы: связанные документы задачи + best-effort пакет контекста от control-plane.
	var materials []harness.ContextMaterial
	if taskDocPath != "" {
		srcDocAbs := filepath.Join(taskRepoPath, filepath.FromSlash(taskDocPath))
		if raw, err := os.ReadFile(srcDocAbs); err == nil && len(raw) > 0 {
			materials = append(materials, harness.ContextMaterial{
				Ref:       "linked-task-doc",
				Title:     fmt.Sprintf("Linked Task %s (%s)", taskKey, taskRepoRole),
				Source:    fmt.Sprintf("%s:%s", taskRepoName, taskDocPath),
				VikingURI: taskURI,
				SHA256:    store.HashBytes(raw),
				Body:      string(raw),
			})
		}
	}
	if sourceChange != nil {
		for _, extraRel := range []string{"design.md", "tasks.md"} {
			extraAbs := filepath.Join(sourceChange.Dir, extraRel)
			if raw, err := os.ReadFile(extraAbs); err == nil && len(raw) > 0 {
				materials = append(materials, harness.ContextMaterial{
					Ref:       "linked-" + strings.TrimSuffix(extraRel, ".md"),
					Title:     fmt.Sprintf("Linked %s (%s)", extraRel, taskKey),
					Source:    fmt.Sprintf("%s:openspec/changes/%s/%s", taskRepoName, sourceChange.Name, extraRel),
					VikingURI: taskURI,
					SHA256:    store.HashBytes(raw),
					Body:      string(raw),
				})
			}
		}
	}
	cpMaterials := fetchContextMaterials(ctx, client, targetWorktree, slug, taskTitle, branch)
	materials = append(materials, cpMaterials...)

	// Определяем тело и SHA локальной спецификации OpenSpec, если она валидна.
	specBody := ""
	if sSlug, sTitle, sSHA, sBody, ok := resolveNamedLocalOpenSpec(targetWorktree, slug); ok {
		if binding.SpecSlug != sSlug || binding.SpecSHA256 != sSHA {
			binding.SpecID = ""
			binding.PinnedSpecPath = ""
		}
		binding.SpecSlug = sSlug
		binding.SpecTitle = sTitle
		binding.SpecSHA256 = sSHA
		binding.SpecApproved = true
		binding.SpecDrifted = false
		specBody = sBody
	} else {
		if opts.ValidateFirst && targetPhase == contracts.PhaseImplement {
			return nil, fmt.Errorf("cannot pin OpenSpec change %q in target worktree", slug)
		}
		binding.SpecSlug = slug
		binding.SpecTitle = taskTitle
		binding.SpecID = ""
		binding.SpecSHA256 = ""
		binding.SpecApproved = false
	}

	binding.RepoName = targetRepo.Name
	binding.WorktreeRoot = targetWorktree
	binding.Phase = targetPhase
	binding.TaskKey = taskKey
	binding.TaskTitle = taskTitle
	binding.TaskRepoName = taskRepoName
	binding.TaskRepoRole = taskRepoRole
	binding.TaskRepoPath = taskRepoPath
	binding.TaskDocPath = taskDocPath
	binding.TaskURI = taskURI
	binding.TargetRepoPath = targetRepo.Path

	matRes, err := harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot: targetWorktree,
		SessionID:    binding.SessionID,
		Phase:        binding.Phase,
		SpecSlug:     binding.SpecSlug,
		SpecTitle:    binding.SpecTitle,
		SpecSHA256:   binding.SpecSHA256,
		SpecBody:     specBody,
		SpecDrifted:  binding.SpecDrifted,
		LatestSeq:    binding.LastSeenSeq,
		TaskKey:      binding.TaskKey,
		TaskTitle:    binding.TaskTitle,
		TaskRepoName: binding.TaskRepoName,
		TaskRepoRole: binding.TaskRepoRole,
		TaskDocPath:  binding.TaskDocPath,
		TaskURI:      binding.TaskURI,
		Materials:    materials,
	})
	if err != nil {
		return nil, fmt.Errorf("materialize target .context: %w", err)
	}
	if err := SaveSessionBinding(targetWorktree, binding); err != nil {
		return nil, fmt.Errorf("save target session binding: %w", err)
	}

	// Записываем обратную привязку целевого репозитория кода в исходную сессию, если она есть.
	if sourceSession != nil && sourceSession.TargetRepoPath == "" {
		sourceSession.TargetRepoPath = targetRepo.Path
		_ = SaveSessionBinding(sourceDir, *sourceSession)
	}

	return &TransitionTaskResult{
		WorktreeDir:      targetWorktree,
		Branch:           branch,
		ChangeName:       slug,
		Phase:            binding.Phase,
		Binding:          binding,
		MaterializedDocs: matRes.MaterialCount,
	}, nil
}

// DiscoverManagedTasks сканирует все управляемые репозитории (`analytics`, `architecture`, `code`)
// и возвращает единый список записей WorkspaceTaskItem с worktree, активными изменениями,
// описывающими задачами, бейджами этапов и прогрессом чек-листов каждого репозитория.
func DiscoverManagedTasks(ctx context.Context, repos []ManagedRepo, sockPath string) []WorkspaceTaskItem {
	var items []WorkspaceTaskItem
	seenID := make(map[string]bool)

	addItem := func(it WorkspaceTaskItem) {
		if seenID[it.ID] {
			return
		}
		seenID[it.ID] = true
		items = append(items, it)
	}

	for _, rawRepo := range repos {
		repo, err := NormalizeManagedRepo(rawRepo)
		if err != nil {
			continue
		}
		if _, statErr := os.Stat(repo.Path); statErr != nil {
			continue
		}

		if repo.Role == RepoRoleAnalytics || repo.Role == RepoRoleArchitecture {
			sess, _ := LoadSessionBinding(repo.Path)
			changes, _ := ListOpenSpecChanges(repo.Path)
			branch, _ := GitCurrentBranch(ctx, repo.Path)
			dirty := 0
			if files, gErr := GitStatus(ctx, repo.Path); gErr == nil {
				dirty = len(files)
			}

			if len(changes) == 0 {
				title := repo.Name
				taskKey := ""
				taskDoc := ""
				taskURI := ""
				targetPath := ""
				phase := contracts.PhaseSpec
				if sess != nil {
					if sess.TaskTitle != "" {
						title = sess.TaskTitle
					} else if sess.SpecTitle != "" {
						title = sess.SpecTitle
					}
					taskKey = sess.TaskKey
					taskDoc = sess.TaskDocPath
					taskURI = sess.TaskURI
					targetPath = sess.TargetRepoPath
					if sess.Phase != "" {
						phase = sess.Phase
					}
				}
				addItem(WorkspaceTaskItem{
					ID:             repo.Path + "::",
					Title:          title,
					Slug:           NormalizeSlug(title),
					TaskKey:        taskKey,
					RepoName:       repo.Name,
					RepoRole:       repo.Role,
					RepoPath:       repo.Path,
					WorkDir:        repo.Path,
					Branch:         branch,
					IsMain:         true,
					DirtyCount:     dirty,
					Phase:          phase,
					Stage:          ComputeTaskStage(repo.Role, phase, nil, dirty, false),
					TaskDocPath:    taskDoc,
					TaskURI:        taskURI,
					TargetRepoPath: targetPath,
					Session:        sess,
				})
				continue
			}

			for i := range changes {
				ch := changes[i]
				meta := parseProposalMetadata(filepath.Join(ch.Dir, "proposal.md"))
				title := meta.Title
				if title == "" {
					title = ch.Name
				}
				taskKey := meta.TaskKey
				taskURI := meta.TaskURI
				targetPath := meta.TargetRepoPath
				taskDoc := filepath.ToSlash(filepath.Join("openspec", "changes", ch.Name, "proposal.md"))
				phase := contracts.PhaseSpec
				if sess != nil && (sess.SpecSlug == ch.Name || len(changes) == 1) {
					if taskKey == "" {
						taskKey = sess.TaskKey
					}
					if sess.TaskTitle != "" && meta.Title == "" {
						title = sess.TaskTitle
					}
					if taskURI == "" {
						taskURI = sess.TaskURI
					}
					if targetPath == "" {
						targetPath = sess.TargetRepoPath
					}
					if sess.TaskDocPath != "" {
						taskDoc = sess.TaskDocPath
					}
					if sess.Phase != "" {
						phase = sess.Phase
					}
				}
				addItem(WorkspaceTaskItem{
					ID:             repo.Path + "::" + ch.Name,
					Title:          title,
					Slug:           ch.Name,
					TaskKey:        taskKey,
					RepoName:       repo.Name,
					RepoRole:       repo.Role,
					RepoPath:       repo.Path,
					WorkDir:        repo.Path,
					Branch:         branch,
					IsMain:         true,
					DirtyCount:     dirty,
					Phase:          phase,
					Stage:          ComputeTaskStage(repo.Role, phase, &ch, dirty, false),
					ChangeName:     ch.Name,
					ChangeDir:      ch.Dir,
					DoneTasks:      ch.DoneTasks,
					TotalTasks:     ch.TotalTasks,
					SpecIssues:     len(ch.Issues),
					TaskDocPath:    taskDoc,
					TaskURI:        taskURI,
					TargetRepoPath: targetPath,
					Session:        sess,
				})
			}
			continue
		}

		// Репозиторий кода: обнаруживаем все git worktree.
		wts, err := ListWorktrees(ctx, repo.Path, sockPath)
		if err != nil {
			// Фоллбэк, если директория еще не является git-репозиторием.
			sess, _ := LoadSessionBinding(repo.Path)
			changes, _ := ListOpenSpecChanges(repo.Path)
			active := ResolveActiveChange(repo.Path, "", sess, changes)
			addItem(buildCodeTaskItem(repo, WorktreeInfo{Path: repo.Path, IsMain: true, Session: sess}, active))
			continue
		}
		for _, wt := range wts {
			if wt.Bare {
				continue
			}
			changes, _ := ListOpenSpecChanges(wt.Path)
			active := ResolveActiveChange(wt.Path, wt.Branch, wt.Session, changes)
			addItem(buildCodeTaskItem(repo, wt, active))
		}
	}

	// Детерминированный порядок: сначала связанные feature worktree и задачи analytics/arch, затем основные worktree, с сортировкой по repo+title.
	sort.SliceStable(items, func(i, j int) bool {
		// Держим неосновные worktree кода и задачи analytics/arch выше пустых основных репозиториев без активного изменения.
		iScore := itemPriority(items[i])
		jScore := itemPriority(items[j])
		if iScore != jScore {
			return iScore < jScore
		}
		if items[i].RepoName != items[j].RepoName {
			return items[i].RepoName < items[j].RepoName
		}
		return items[i].Title < items[j].Title
	})
	return items
}

func itemPriority(it WorkspaceTaskItem) int {
	if it.RepoRole == RepoRoleCode && !it.IsMain {
		return 0
	}
	if it.RepoRole == RepoRoleAnalytics || it.RepoRole == RepoRoleArchitecture {
		return 1
	}
	if it.ChangeName != "" {
		return 2
	}
	return 3
}

func buildCodeTaskItem(repo ManagedRepo, wt WorktreeInfo, active *OpenSpecChangeInfo) WorkspaceTaskItem {
	workDir := canonicalPath(wt.Path)
	phase := contracts.PhaseSpec
	taskKey := ""
	title := ""
	taskDoc := ""
	taskURI := ""
	targetPath := ""
	if wt.Session != nil {
		if wt.Session.Phase != "" {
			phase = wt.Session.Phase
		}
		taskKey = strings.TrimSpace(wt.Session.TaskKey)
		title = strings.TrimSpace(wt.Session.TaskTitle)
		if title == "" {
			title = strings.TrimSpace(wt.Session.SpecTitle)
		}
		taskDoc = strings.TrimSpace(wt.Session.TaskDocPath)
		taskURI = strings.TrimSpace(wt.Session.TaskURI)
		targetPath = strings.TrimSpace(wt.Session.TargetRepoPath)
	}
	changeName := ""
	changeDir := ""
	doneTasks := 0
	totalTasks := 0
	specIssues := 0
	if active != nil {
		changeName = active.Name
		changeDir = active.Dir
		doneTasks = active.DoneTasks
		totalTasks = active.TotalTasks
		specIssues = len(active.Issues)
		meta := parseProposalMetadata(filepath.Join(active.Dir, "proposal.md"))
		if taskKey == "" && meta.TaskKey != "" {
			taskKey = meta.TaskKey
		}
		if title == "" && meta.Title != "" {
			title = meta.Title
		}
		if taskURI == "" && meta.TaskURI != "" {
			taskURI = meta.TaskURI
		}
		if taskDoc == "" {
			taskDoc = filepath.ToSlash(filepath.Join("openspec", "changes", active.Name, "proposal.md"))
		}
	}
	if title == "" {
		if changeName != "" {
			title = changeName
		} else if wt.Branch != "" && wt.Branch != "HEAD" {
			title = wt.Branch
		} else {
			title = filepath.Base(workDir)
		}
	}
	slug := changeName
	if slug == "" {
		slug = NormalizeSlug(title)
	}

	return WorkspaceTaskItem{
		ID:             workDir + "::" + changeName,
		Title:          title,
		Slug:           slug,
		TaskKey:        taskKey,
		RepoName:       repo.Name,
		RepoRole:       repo.Role,
		RepoPath:       repo.Path,
		WorkDir:        workDir,
		Branch:         wt.Branch,
		IsMain:         wt.IsMain,
		DirtyCount:     wt.DirtyCount,
		Drifted:        wt.Drifted,
		Phase:          phase,
		Stage:          ComputeTaskStage(repo.Role, phase, active, wt.DirtyCount, false),
		ChangeName:     changeName,
		ChangeDir:      changeDir,
		DoneTasks:      doneTasks,
		TotalTasks:     totalTasks,
		SpecIssues:     specIssues,
		TaskDocPath:    taskDoc,
		TaskURI:        taskURI,
		TargetRepoPath: targetPath,
		Session:        wt.Session,
	}
}

type proposalMetadata struct {
	Title          string
	TaskKey        string
	RepoName       string
	RepoRole       string
	TaskURI        string
	TargetRepoPath string
}

func annotateProposalLinkage(proposalPath, taskKey string, repo ManagedRepo, taskURI, targetRepoPath string) error {
	raw, err := os.ReadFile(proposalPath)
	if err != nil {
		return err
	}
	content := strings.ReplaceAll(string(raw), "\r\n", "\n")
	var metaLines []string
	if taskKey != "" {
		metaLines = append(metaLines, "- Task Key: `"+taskKey+"`")
	}
	if repo.Name != "" {
		metaLines = append(metaLines, fmt.Sprintf("- Source Repo: `%s` (`%s`)", repo.Name, repo.Role))
	}
	if strings.TrimSpace(taskURI) != "" {
		metaLines = append(metaLines, "- Task URI: `"+strings.TrimSpace(taskURI)+"`")
	}
	if strings.TrimSpace(targetRepoPath) != "" {
		metaLines = append(metaLines, "- Target Repo: `"+strings.TrimSpace(targetRepoPath)+"`")
	}
	if len(metaLines) == 0 {
		return nil
	}
	block := "\n## Task Linkage\n\n" + strings.Join(metaLines, "\n") + "\n"
	lines := strings.SplitN(content, "\n", 2)
	if len(lines) == 2 {
		content = lines[0] + "\n" + block + lines[1]
	} else {
		content = content + block
	}
	return os.WriteFile(proposalPath, []byte(content), 0o644)
}

func parseProposalMetadata(proposalPath string) proposalMetadata {
	raw, err := os.ReadFile(proposalPath)
	if err != nil {
		return proposalMetadata{}
	}
	var meta proposalMetadata
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if meta.Title == "" && strings.HasPrefix(trimmed, "# ") {
			t := strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
			t = strings.TrimPrefix(t, "Proposal: ")
			meta.Title = strings.TrimSpace(t)
		}
		if strings.HasPrefix(trimmed, "- Task Key:") {
			meta.TaskKey = trimBackticks(strings.TrimPrefix(trimmed, "- Task Key:"))
		}
		if strings.HasPrefix(trimmed, "- Task URI:") {
			meta.TaskURI = trimBackticks(strings.TrimPrefix(trimmed, "- Task URI:"))
		}
		if strings.HasPrefix(trimmed, "- Target Repo:") {
			meta.TargetRepoPath = trimBackticks(strings.TrimPrefix(trimmed, "- Target Repo:"))
		}
		if strings.HasPrefix(trimmed, "- Source Repo:") {
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "- Source Repo:"))
			parts := strings.Split(rest, "(")
			if len(parts) > 0 {
				meta.RepoName = trimBackticks(parts[0])
			}
			if len(parts) > 1 {
				meta.RepoRole = trimBackticks(strings.TrimSuffix(parts[1], ")"))
			}
		}
	}
	return meta
}

func trimBackticks(s string) string {
	return strings.Trim(strings.TrimSpace(s), "`")
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, raw, 0o644)
	})
}
