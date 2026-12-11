package ctxclient

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

// NextStepID определяет детерминированное действие пошагового жизненного цикла.
type NextStepID string

const (
	NextStepSyncDrift     NextStepID = "sync_drift"
	NextStepRepinSpec     NextStepID = "repin_spec"
	NextStepStartFeature  NextStepID = "start_feature"
	NextStepWriteSpec     NextStepID = "write_spec"
	NextStepFixSpec       NextStepID = "fix_spec"
	NextStepAdvanceImpl   NextStepID = "advance_implement"
	NextStepLaunchAgent   NextStepID = "launch_agent"
	NextStepRunChecks     NextStepID = "run_checks"
	NextStepCommitChanges NextStepID = "commit_changes"
	NextStepArchiveChange NextStepID = "archive_change"
)

// NextStep представляет единственное наиболее приоритетное действие жизненного цикла для активного worktree.
type NextStep struct {
	ID         NextStepID `json:"id"`
	Title      string     `json:"title"`
	Reason     string     `json:"reason"`
	Phase      string     `json:"phase"`
	ChangeName string     `json:"change_name,omitempty"`
	CLICommand string     `json:"cli_command"`
}

// NextStepInput содержит состояние, оцениваемое функцией ComputeNextStep.
type NextStepInput struct {
	WorktreePath     string
	Branch           string
	Session          *harness.SessionBinding
	Drifted          bool
	LocalSpecDrifted bool
	Changes          []OpenSpecChangeInfo
	GitFiles         []GitFileStatus
	ChecksPassed     bool
}

// StartFeatureOptions задает параметры создания связанного SDD-worktree и изменения OpenSpec за один шаг.
type StartFeatureOptions struct {
	Repo       string
	Name       string
	Why        string
	Capability string
	Language   string
	BaseRef    string
	ParentDir  string
	Actor      string
	Ticket     string
	Project    string
	Wave       int
	OwnedPaths []string
	DependsOn  []string
	NoLog      bool
}

// StartFeatureResult описывает worktree и изменение OpenSpec, созданные функцией StartFeature.
type StartFeatureResult struct {
	Slug            string   `json:"slug"`
	Branch          string   `json:"branch"`
	WorktreeDir     string   `json:"worktree_dir"`
	ChangeDir       string   `json:"change_dir"`
	TaskID          string   `json:"task_id,omitempty"`
	SyncError       string   `json:"sync_error,omitempty"`
	OverlapWarnings []string `json:"overlap_warnings,omitempty"`
}

var branchSlugPrefixes = []string{
	"feat/", "fix/", "chore/", "docs/", "refactor/",
	"feat-", "fix-", "chore-", "docs-", "refactor-",
}

func extractSlugCandidates(branch, worktreePath string) []string {
	var candidates []string
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" || raw == "HEAD" || raw == "DETACHED" {
			return
		}
		candidates = append(candidates, raw)
		if norm := NormalizeSlug(raw); norm != "" && norm != raw {
			candidates = append(candidates, norm)
		}
		lower := strings.ToLower(raw)
		for _, pref := range branchSlugPrefixes {
			if strings.HasPrefix(lower, pref) {
				trimmed := strings.TrimSpace(raw[len(pref):])
				if trimmed != "" {
					candidates = append(candidates, trimmed)
					if norm := NormalizeSlug(trimmed); norm != "" && norm != trimmed {
						candidates = append(candidates, norm)
					}
				}
			}
		}
	}
	add(branch)
	if worktreePath != "" {
		add(filepath.Base(filepath.Clean(worktreePath)))
	}
	return candidates
}

func changeModTime(ch OpenSpecChangeInfo) time.Time {
	var latest time.Time
	if ch.Dir == "" {
		return latest
	}
	if st, err := os.Stat(ch.Dir); err == nil {
		latest = st.ModTime()
	}
	_ = filepath.WalkDir(ch.Dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // skip unreadable entries while computing latest mtime
		}
		if info, statErr := d.Info(); statErr == nil && info.ModTime().After(latest) {
			latest = info.ModTime()
		}
		return nil
	})
	return latest
}

// ResolveActiveChange определяет активное изменение OpenSpec в строгом порядке приоритета:
//  1. Точное совпадение с session.SpecSlug (если задано).
//  2. Совпадение с нормализованным slug ветки или каталога worktree (без префиксов feat/, fix/, chore/ и т.д.).
//  3. Последнее измененное активное изменение (детерминированный запасной вариант).
func ResolveActiveChange(worktreePath, branch string, session *harness.SessionBinding, changes []OpenSpecChangeInfo) *OpenSpecChangeInfo {
	if len(changes) == 0 {
		return nil
	}

	// 1. Точное совпадение с session.SpecSlug.
	if session != nil && strings.TrimSpace(session.SpecSlug) != "" {
		want := strings.TrimSpace(session.SpecSlug)
		for i := range changes {
			if changes[i].Name == want {
				return &changes[i]
			}
		}
	}

	// 2. Совпадение со slug ветки или базового имени worktree.
	candidates := extractSlugCandidates(branch, worktreePath)
	for _, cand := range candidates {
		for i := range changes {
			if changes[i].Name == cand {
				return &changes[i]
			}
		}
	}

	// 3. Последнее измененное активное изменение.
	bestIdx := 0
	bestTime := changeModTime(changes[0])
	for i := 1; i < len(changes); i++ {
		mt := changeModTime(changes[i])
		if mt.After(bestTime) {
			bestTime = mt
			bestIdx = i
		}
	}
	return &changes[bestIdx]
}

// IsScaffoldPlaceholder сообщает, содержит ли активное изменение OpenSpec
// нетронутый шаблон, сгенерированный функцией ScaffoldOpenSpecChange.
func IsScaffoldPlaceholder(change *OpenSpecChangeInfo) bool {
	if change == nil || strings.TrimSpace(change.Dir) == "" {
		return false
	}
	proposalRaw, errP := os.ReadFile(filepath.Join(change.Dir, "proposal.md"))
	designRaw, errD := os.ReadFile(filepath.Join(change.Dir, "design.md"))
	if errP != nil || errD != nil {
		return false
	}
	hasDesignPlaceholder := strings.Contains(string(designRaw), "Describe component boundaries, contracts, and persistence for ") ||
		strings.Contains(string(designRaw), "Опишите границы компонентов, контракты и хранение данных для ")
	hasProposalPlaceholder := (strings.Contains(string(proposalRaw), "- Add capability ") &&
		strings.Contains(string(proposalRaw), "- Changes outside the ")) ||
		(strings.Contains(string(proposalRaw), "- Добавить возможность ") &&
			strings.Contains(string(proposalRaw), "- Изменения за пределами области "))
	return hasDesignPlaceholder && hasProposalPlaceholder
}

// ComputeNextStep детерминированно оценивает состояние worktree и возвращает
// единственное приоритетное действие жизненного цикла для CLI (ctx next и inlinehelper).
func ComputeNextStep(in NextStepInput) NextStep {
	phase := string(contracts.PhaseSpec)
	if in.Session != nil && strings.TrimSpace(string(in.Session.Phase)) != "" {
		phase = string(in.Session.Phase)
	}
	active := ResolveActiveChange(in.WorktreePath, in.Branch, in.Session, in.Changes)
	changeName := ""
	if active != nil {
		changeName = active.Name
	}

	// 1. Рассинхронизация спецификации всегда имеет высший приоритет.
	if in.Drifted || (in.Session != nil && in.Session.SpecDrifted) {
		return NextStep{
			ID:         NextStepSyncDrift,
			Title:      "Синхронизировать изменения спецификации в .context",
			Reason:     "Подтвержденная спецификация изменилась; синхронизируйте .context/ перед дальнейшими правками",
			Phase:      phase,
			ChangeName: changeName,
			CLICommand: "ctx next --run",
		}
	}

	// 2. Активного изменения OpenSpec еще нет.
	if active == nil {
		return NextStep{
			ID:         NextStepStartFeature,
			Title:      "Начать новую фичу (worktree + OpenSpec)",
			Reason:     "В этом worktree не найдено активного изменения OpenSpec",
			Phase:      phase,
			CLICommand: "ctx start <slug>",
		}
	}

	// 3. В активном изменении есть ошибки валидации.
	if len(active.Issues) > 0 {
		return NextStep{
			ID:         NextStepFixSpec,
			Title:      fmt.Sprintf("Исправить ошибки валидации OpenSpec (%d)", len(active.Issues)),
			Reason:     active.Issues[0].String(),
			Phase:      phase,
			ChangeName: active.Name,
			CLICommand: "ctx spec validate --change " + active.Name,
		}
	}

	// 4. Незаполненный шаблон в фазе spec.
	if phase == string(contracts.PhaseSpec) && IsScaffoldPlaceholder(active) {
		return NextStep{
			ID:         NextStepWriteSpec,
			Title:      "Открыть агента для написания спецификации",
			Reason:     fmt.Sprintf("Изменение OpenSpec %s все еще содержит исходные заготовки шаблона", active.Name),
			Phase:      phase,
			ChangeName: active.Name,
			CLICommand: "ctx go",
		}
	}

	// 5. Спецификация заполнена и валидна в фазе spec -> переходим к implement.
	if phase == string(contracts.PhaseSpec) {
		return NextStep{
			ID:         NextStepAdvanceImpl,
			Title:      "Проверить спецификацию и перейти к implement",
			Reason:     fmt.Sprintf("Изменение OpenSpec %s прошло валидацию без ошибок", active.Name),
			Phase:      phase,
			ChangeName: active.Name,
			CLICommand: "ctx worktree phase implement",
		}
	}

	// 5b. В фазе implement локальная спецификация изменена вслед за реализацией -> переприкрепить SHA-256.
	if phase == string(contracts.PhaseImplement) && in.LocalSpecDrifted {
		return NextStep{
			ID:         NextStepRepinSpec,
			Title:      "Переприкрепить обновленную локальную спецификацию",
			Reason:     fmt.Sprintf("Файлы openspec/changes/%s/specs/ изменены относительно закрепленного SHA-256; проверьте diff и подтвердите переприкрепление", active.Name),
			Phase:      phase,
			ChangeName: active.Name,
			CLICommand: "ctx spec repin " + active.Name,
		}
	}

	// 6. Фаза implement с незавершенными задачами или без изменений кода.
	if phase == string(contracts.PhaseImplement) {
		if active.TotalTasks > 0 && active.DoneTasks < active.TotalTasks {
			return NextStep{
				ID:         NextStepLaunchAgent,
				Title:      "Продолжить реализацию с агентом",
				Reason:     fmt.Sprintf("Выполнено %d/%d задач в %s", active.DoneTasks, active.TotalTasks, active.Name),
				Phase:      phase,
				ChangeName: active.Name,
				CLICommand: "ctx go",
			}
		}
		if len(in.GitFiles) == 0 && !in.ChecksPassed {
			return NextStep{
				ID:         NextStepLaunchAgent,
				Title:      "Продолжить реализацию с агентом",
				Reason:     fmt.Sprintf("Для %s еще нет изменений в коде", active.Name),
				Phase:      phase,
				ChangeName: active.Name,
				CLICommand: "ctx go",
			}
		}
	}

	// 7. Проверки верификации еще не пройдены.
	if !in.ChecksPassed {
		return NextStep{
			ID:         NextStepRunChecks,
			Title:      "Запустить проверки .ctx/checks.json",
			Reason:     "Проверьте реализацию перед коммитом или архивированием",
			Phase:      phase,
			ChangeName: active.Name,
			CLICommand: "ctx next --run",
		}
	}

	// 8. Проверки пройдены, но остались незакоммиченные изменения.
	if len(in.GitFiles) > 0 {
		return NextStep{
			ID:         NextStepCommitChanges,
			Title:      "Закоммитить проверенные изменения",
			Reason:     fmt.Sprintf("Незакоммиченных файлов готово к коммиту: %d", len(in.GitFiles)),
			Phase:      phase,
			ChangeName: active.Name,
			CLICommand: "git status",
		}
	}

	// 9. Проверки пройдены и рабочее дерево чистое -> архивируем изменение OpenSpec.
	return NextStep{
		ID:         NextStepArchiveChange,
		Title:      "Архивировать завершенное изменение OpenSpec",
		Reason:     "Проверки пройдены и дерево git чистое для " + active.Name,
		Phase:      phase,
		ChangeName: active.Name,
		CLICommand: "ctx spec archive " + active.Name,
	}
}

// InspectNextStep проверяет каталог worktree на диске и вычисляет рекомендуемый NextStep.
func InspectNextStep(ctx context.Context, worktreeDir string, checksPassed bool) (NextStep, *OpenSpecChangeInfo, error) {
	absDir, err := filepath.Abs(worktreeDir)
	if err != nil {
		return NextStep{}, nil, err
	}
	branch, _ := GitCurrentBranch(ctx, absDir)
	session, _ := LoadSessionBinding(absDir)
	drifted := session != nil && session.SpecDrifted
	if briefBytes, err := os.ReadFile(harness.StateFilePath(absDir, "brief.md")); err == nil {
		if strings.Contains(string(briefBytes), "SPEC DRIFT DETECTED") {
			drifted = true
		}
	}
	changes, err := ListOpenSpecChanges(absDir)
	if err != nil {
		return NextStep{}, nil, err
	}
	gitFiles, _ := GitStatus(ctx, absDir)
	localDrifted := false
	if session != nil && (session.Phase == contracts.PhaseImplement || session.Phase == contracts.PhaseReview) && session.SpecSlug != "" && session.SpecSHA256 != "" {
		if _, liveSHA, ok := openspec.ChangeSpecBundle(absDir, session.SpecSlug); ok && !strings.EqualFold(liveSHA, session.SpecSHA256) {
			localDrifted = true
		}
	}
	in := NextStepInput{
		WorktreePath:     absDir,
		Branch:           branch,
		Session:          session,
		Drifted:          drifted,
		LocalSpecDrifted: localDrifted,
		Changes:          changes,
		GitFiles:         gitFiles,
		ChecksPassed:     checksPassed,
	}
	step := ComputeNextStep(in)
	active := ResolveActiveChange(absDir, branch, session, changes)
	return step, active, nil
}

// StartFeature создает связанный git worktree feat/<slug> в phase=spec с привязкой к <slug>
// и генерирует валидный каркас openspec/changes/<slug>/ в одном атомарном сценарии.
func StartFeature(ctx context.Context, client *Client, opts StartFeatureOptions) (*StartFeatureResult, error) {
	rawName := strings.TrimSpace(opts.Name)
	if rawName == "" {
		return nil, errors.New("необходимо указать название или slug фичи")
	}
	if strings.Contains(rawName, "..") || strings.ContainsAny(rawName, `/\`) {
		return nil, fmt.Errorf("некорректное имя фичи %q: разделители пути и '..' запрещены", rawName)
	}
	slug := NormalizeSlug(rawName)
	if slug == "" {
		return nil, fmt.Errorf("некорректное имя фичи %q: должно содержать буквы или цифры", rawName)
	}

	repoDir := strings.TrimSpace(opts.Repo)
	if repoDir == "" {
		repoDir = "."
	}
	repoAbs, err := filepath.Abs(repoDir)
	if err != nil {
		return nil, err
	}

	mainRoot := repoAbs
	if wts, wtErr := ListWorktrees(ctx, repoAbs, ""); wtErr == nil {
		for _, wt := range wts {
			if wt.IsMain && wt.Path != "" {
				mainRoot = wt.Path
				break
			}
		}
	}
	parentDir := strings.TrimSpace(opts.ParentDir)
	if parentDir == "" {
		parentDir = filepath.Join(mainRoot, ".worktrees")
	}

	baseRef := strings.TrimSpace(opts.BaseRef)
	if baseRef == "" {
		baseRef = "HEAD"
	}
	branch := "feat/" + slug

	// Best-effort резолв реального actor_id с control-plane, чтобы .ctx/session.json не оставался на placeholder "dev".
	actor := strings.TrimSpace(opts.Actor)
	isPlaceholderActor := func(a string) bool {
		return a == "" || a == "dev" || a == "agent-host" || a == "unknown"
	}
	resolvedActor := !isPlaceholderActor(actor)
	if client != nil && strings.TrimSpace(client.BaseURL) != "" && !resolvedActor {
		meCtx, meCancel := context.WithTimeout(ctx, 2*time.Second)
		if me, err := client.Me(meCtx); err == nil && me != nil && strings.TrimSpace(me.ID) != "" {
			actor = strings.TrimSpace(me.ID)
			resolvedActor = true
		}
		meCancel()
	}

	prep, err := PrepareWorktree(ctx, client, PrepareWorktreeOptions{
		Repo:    repoAbs,
		Branch:  branch,
		BaseRef: baseRef,
		Dir:     parentDir,
		Phase:   contracts.PhaseSpec,
		Actor:   actor,
	})
	if err != nil {
		return nil, err
	}

	// Сначала создаем каркас OpenSpec: при ошибке откатываем worktree и ветку без создания orphan-задачи на сервере.
	rollbackStart := func() {
		_ = RemoveWorktree(ctx, repoAbs, prep.TargetDir, true)
		_, _, _ = runGit(ctx, repoAbs, "branch", "-D", branch)
	}
	changeDir, err := ScaffoldOpenSpecChangeWithLang(prep.TargetDir, slug, opts.Capability, rawName, opts.Why, opts.Language)
	if err != nil {
		rollbackStart()
		return nil, fmt.Errorf("создание каркаса openspec %q: %w", slug, err)
	}
	if opts.Wave > 0 || len(opts.OwnedPaths) > 0 || len(opts.DependsOn) > 0 {
		if fmErr := prependProposalWaveFrontmatter(filepath.Join(changeDir, "proposal.md"), opts.Wave, opts.OwnedPaths, opts.DependsOn); fmErr != nil {
			rollbackStart()
			return nil, fmt.Errorf("запись wave frontmatter в proposal.md: %w", fmErr)
		}
	}

	// Создание или привязка серверной задачи в CTX Hub: fail-fast с откатом при сбое CreateTask/PatchTask/--ticket,
	// и явное предупреждение SyncError при недоступности Hub на ListTasksByChangeSlug без --ticket.
	assignee := ""
	if resolvedActor {
		assignee = actor
	}
	taskID, syncErr, taskErr := syncStartFeatureTask(ctx, client, startTaskSyncOptions{
		Slug:     slug,
		RawName:  rawName,
		Why:      opts.Why,
		Ticket:   opts.Ticket,
		Project:  opts.Project,
		MainRoot: mainRoot,
		Assignee: assignee,
	})
	if taskErr != nil {
		rollbackStart()
		return nil, taskErr
	}

	// Привязываем локальную сессию к новому slug фичи (и task_id) и пересоздаем .ctx/brief.md, сохраняя .ctx/materials/.
	binding := prep.Binding
	binding.SpecSlug = slug
	binding.SpecTitle = rawName
	if actor != "" {
		binding.ActorID = actor
	}
	if taskID != "" {
		binding.TaskID = taskID
	}
	if _, err := harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot:      prep.TargetDir,
		SessionID:         binding.SessionID,
		Phase:             binding.Phase,
		SpecSlug:          binding.SpecSlug,
		SpecTitle:         binding.SpecTitle,
		SpecSHA256:        binding.SpecSHA256,
		TaskID:            binding.TaskID,
		PreserveMaterials: true,
	}); err != nil {
		return nil, fmt.Errorf("материализация .context в %s: %w", prep.TargetDir, err)
	}
	if err := SaveSessionBinding(prep.TargetDir, binding); err != nil {
		return nil, fmt.Errorf("сохранение привязки сессии в %s: %w", prep.TargetDir, err)
	}
	if taskID != "" {
		_ = os.WriteFile(filepath.Join(changeDir, ".task-id"), []byte(taskID+"\n"), 0o644)
		if !opts.NoLog && client != nil {
			logClient := *client
			isAgentClient := strings.EqualFold(strings.TrimSpace(logClient.ExecutorKind), contracts.ExecutorAgent) ||
				strings.TrimSpace(logClient.AgentKind) != ""
			if isAgentClient && strings.TrimSpace(logClient.SessionID) == "" {
				logClient.SessionID = binding.SessionID
			}
			noteBody := fmt.Sprintf("Создан worktree %s (phase=spec) для изменения %s.", branch, slug)
			eventKey := "lifecycle:start:" + LifecycleKeyHash(taskID, slug)
			EmitLifecycleStatusNoteBestEffort(ctx, &logClient, prep.TargetDir, taskID, eventKey, noteBody)
		}
	}

	// Проверяем кросс-worktree пересечения owned_paths и зависимости blocked_by сразу на старте.
	var overlapWarnings []string
	waveRoots := []string{prep.TargetDir, mainRoot}
	if wts, wtErr := ListWorktrees(ctx, repoAbs, ""); wtErr == nil {
		for _, wt := range wts {
			if strings.TrimSpace(wt.Path) != "" {
				waveRoots = append(waveRoots, wt.Path)
			}
		}
	}
	if wp, wpErr := openspec.AnalyzeActiveWavesAcrossRoots(waveRoots); wpErr == nil {
		for _, ov := range wp.PathOverlaps {
			if ov.ChangeA == slug || ov.ChangeB == slug {
				other := ov.ChangeB
				if other == slug {
					other = ov.ChangeA
				}
				overlapWarnings = append(overlapWarnings, fmt.Sprintf("пересечение owned_paths с активной веткой %s (%s <-> %s)", other, ov.PathA, ov.PathB))
			}
		}
		for _, n := range wp.Waves {
			if n.Change == slug && len(n.BlockedBy) > 0 {
				overlapWarnings = append(overlapWarnings, "зависимость blocked_by: "+strings.Join(n.BlockedBy, ", "))
			}
		}
	}

	return &StartFeatureResult{
		Slug:            slug,
		Branch:          branch,
		WorktreeDir:     prep.TargetDir,
		ChangeDir:       changeDir,
		TaskID:          taskID,
		SyncError:       syncErr,
		OverlapWarnings: overlapWarnings,
	}, nil
}

type startTaskSyncOptions struct {
	Slug     string
	RawName  string
	Why      string
	Ticket   string
	Project  string
	MainRoot string
	Assignee string
}

func syncStartFeatureTask(ctx context.Context, client *Client, opts startTaskSyncOptions) (string, string, error) {
	ticket := strings.TrimSpace(opts.Ticket)
	hasHub := client != nil && strings.TrimSpace(client.BaseURL) != ""
	if ticket != "" {
		if !hasHub {
			return "", "", fmt.Errorf("привязка --ticket %q требует настроенного CTX Hub", ticket)
		}
		taskCtx, taskCancel := context.WithTimeout(ctx, 3*time.Second)
		defer taskCancel()
		project := strings.TrimSpace(opts.Project)
		if project == "" {
			project = filepath.Base(opts.MainRoot)
		}
		id, err := client.ResolveProjectTask(taskCtx, project, ticket, opts.RawName)
		if err != nil {
			return "", "", fmt.Errorf("привязка задачи по тикету %s в CTX Hub (ResolveProjectTask): %w", ticket, err)
		}
		id = strings.TrimSpace(id)
		if id == "" {
			return "", "", fmt.Errorf("привязка задачи по тикету %s в CTX Hub (ResolveProjectTask): пустой идентификатор задачи", ticket)
		}
		cur, gErr := client.GetTask(taskCtx, id)
		if gErr != nil {
			return "", "", fmt.Errorf("чтение задачи %s в CTX Hub (GetTask): %w", id, gErr)
		}
		if cur == nil {
			return "", "", fmt.Errorf("чтение задачи %s в CTX Hub (GetTask): пустой ответ сервера", id)
		}
		patch := PatchTaskRequest{ExpectedRevision: cur.Revision}
		needPatch := false
		if strings.TrimSpace(cur.ChangeSlug) == "" {
			cs := opts.Slug
			patch.ChangeSlug = &cs
			needPatch = true
		}
		if strings.TrimSpace(cur.Description) == "" && strings.TrimSpace(opts.Why) != "" {
			desc := strings.TrimSpace(opts.Why)
			patch.Description = &desc
			needPatch = true
		}
		if strings.TrimSpace(cur.AssigneeActorID) == "" && opts.Assignee != "" {
			a := opts.Assignee
			patch.AssigneeActorID = &a
			needPatch = true
		}
		if cur.Status == "" || cur.Status == contracts.TaskStatusTodo {
			st := contracts.TaskStatusInProgress
			ph := contracts.PhaseSpec
			patch.Status = &st
			patch.Phase = &ph
			needPatch = true
		}
		if needPatch {
			if _, pErr := client.PatchTask(taskCtx, id, patch); pErr != nil {
				return "", "", fmt.Errorf("обновление задачи %s в CTX Hub (PatchTask): %w", id, pErr)
			}
		}
		return id, "", nil
	}

	if !hasHub {
		return "", "", nil
	}
	taskCtx, taskCancel := context.WithTimeout(ctx, 3*time.Second)
	defer taskCancel()
	existing, listErr := client.ListTasksByChangeSlug(taskCtx, opts.Slug)
	if listErr != nil {
		return "", fmt.Sprintf("ListTasksByChangeSlug: %v", listErr), nil
	}
	for _, t := range existing {
		if strings.EqualFold(strings.TrimSpace(t.ChangeSlug), opts.Slug) &&
			t.Status != contracts.TaskStatusDone && t.Status != contracts.TaskStatusArchived {
			return t.ID, "", nil
		}
	}
	created, cErr := client.CreateTask(taskCtx, CreateTaskRequest{
		ChangeSlug:      opts.Slug,
		Title:           opts.RawName,
		Description:     strings.TrimSpace(opts.Why),
		Status:          contracts.TaskStatusInProgress,
		Phase:           contracts.PhaseSpec,
		AssigneeActorID: opts.Assignee,
	})
	if cErr != nil {
		return "", "", fmt.Errorf("создание задачи для %q в CTX Hub (CreateTask): %w", opts.Slug, cErr)
	}
	if created == nil || strings.TrimSpace(created.ID) == "" {
		return "", "", fmt.Errorf("создание задачи для %q в CTX Hub (CreateTask): пустой идентификатор задачи", opts.Slug)
	}
	return strings.TrimSpace(created.ID), "", nil
}

func prependProposalWaveFrontmatter(proposalPath string, wave int, ownedPaths, dependsOn []string) error {
	cleanOwned := cleanFrontmatterList(ownedPaths)
	cleanDeps := cleanFrontmatterList(dependsOn)
	if wave <= 0 && len(cleanOwned) == 0 && len(cleanDeps) == 0 {
		return nil
	}
	var fm strings.Builder
	fm.WriteString("---\n")
	if wave > 0 {
		fm.WriteString(fmt.Sprintf("wave: %d\n", wave))
	}
	if len(cleanOwned) > 0 {
		fm.WriteString("owned_paths:\n")
		for _, p := range cleanOwned {
			fm.WriteString("  - " + p + "\n")
		}
	}
	if len(cleanDeps) > 0 {
		fm.WriteString("depends_on:\n")
		for _, d := range cleanDeps {
			fm.WriteString("  - " + d + "\n")
		}
	}
	fm.WriteString("---\n")
	existing, err := os.ReadFile(proposalPath)
	if err != nil {
		return err
	}
	combined := fm.String() + string(existing)
	if _, _, err := openspec.ParseProposalWaveMetadata(combined); err != nil {
		return err
	}
	return os.WriteFile(proposalPath, []byte(combined), 0o644)
}

func cleanFrontmatterList(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
