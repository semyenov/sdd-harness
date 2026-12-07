package ctxclient

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

// MaxParallelWaves ограничивает максимальное число параллельных активных волн (включая уже поднятые worktree).
const MaxParallelWaves = 4

var reValidWaveSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,127}$`)

// WaveStatusItem объединяет узел OpenSpec-волны с его живым worktree, прогрессом tasks.md и конфликтами merge-tree.
type WaveStatusItem struct {
	Change              string                 `json:"change"`
	Wave                int                    `json:"wave,omitempty"`
	OwnedPaths          []string               `json:"owned_paths,omitempty"`
	DependsOn           []string               `json:"depends_on,omitempty"`
	BlockedBy           []string               `json:"blocked_by,omitempty"`
	MissingDependencies []string               `json:"missing_dependencies,omitempty"`
	ParseError          string                 `json:"parse_error,omitempty"`
	Ready               bool                   `json:"ready"`
	HasWorktree         bool                   `json:"has_worktree"`
	WorktreePath        string                 `json:"worktree_path,omitempty"`
	Branch              string                 `json:"branch,omitempty"`
	Phase               string                 `json:"phase,omitempty"`
	DoneTasks           int                    `json:"done_tasks,omitempty"`
	TotalTasks          int                    `json:"total_tasks,omitempty"`
	DirtyCount          int                    `json:"dirty_count,omitempty"`
	BehindMain          int                    `json:"behind_main,omitempty"`
	HasReviewSnapshot   bool                   `json:"has_review_snapshot,omitempty"`
	ReviewSnapshotShort string                 `json:"review_snapshot_short,omitempty"`
	Conflicts           []BriefConflictWarning `json:"conflicts,omitempty"`
}

// WaveStatusReport объединяет план волн OpenSpec с живыми worktree и read-only проверкой конфликтов merge-tree.
type WaveStatusReport struct {
	RepoRoot     string                     `json:"repo_root"`
	BaseBranch   string                     `json:"base_branch,omitempty"`
	Waves        []WaveStatusItem           `json:"waves"`
	Cycles       [][]string                 `json:"cycles,omitempty"`
	PathOverlaps []openspec.WavePathOverlap `json:"path_overlaps,omitempty"`
}

// WaveUpOptions задает параметры пакетного запуска параллельных волн (`ctx wave up`).
type WaveUpOptions struct {
	Repo          string
	Slugs         []string
	BaseRef       string
	ParentDir     string
	Why           string
	Actor         string
	ReuseExisting bool
}

// WaveUpItem описывает один подготовленный worktree волны.
type WaveUpItem struct {
	Slug        string `json:"slug"`
	Branch      string `json:"branch"`
	WorktreeDir string `json:"worktree_dir"`
	ChangeDir   string `json:"change_dir,omitempty"`
	TaskID      string `json:"task_id,omitempty"`
	Reused      bool   `json:"reused,omitempty"`
}

// WaveUpResult суммирует созданные и переиспользованные worktree волн.
type WaveUpResult struct {
	RepoRoot string       `json:"repo_root"`
	Waves    []WaveUpItem `json:"waves"`
}

// WaveMergeOptions задает параметры последовательного слияния волн (`ctx wave merge`).
type WaveMergeOptions struct {
	Repo         string
	Slugs        []string
	CommitPrefix string
	SnapshotSHA  string
	Cleanup      bool
	NoSync       bool
}

// WaveMergeItem описывает итог слияния одной волны.
type WaveMergeItem struct {
	Slug          string              `json:"slug"`
	WorktreeDir   string              `json:"worktree_dir,omitempty"`
	Branch        string              `json:"branch,omitempty"`
	Merged        bool                `json:"merged"`
	AlreadyMerged bool                `json:"already_merged,omitempty"`
	CommitSHA     string              `json:"commit_sha,omitempty"`
	CleanedUp     bool                `json:"cleaned_up,omitempty"`
	Error         string              `json:"error,omitempty"`
	Result        *FinishChangeResult `json:"result,omitempty"`
}

// WaveMergeResult суммирует итоги пакетного последовательного слияния волн.
type WaveMergeResult struct {
	RepoRoot    string          `json:"repo_root"`
	MergedCount int             `json:"merged_count"`
	FailedSlug  string          `json:"failed_slug,omitempty"`
	Waves       []WaveMergeItem `json:"waves"`
}

// BuildWavePlan проверяет существование каталога и git-репозитория, определяет корень репозитория
// (включая запуск из подкаталогов и связанных worktree) и строит единый граф волн поверх mainRoot и активных worktree.
func BuildWavePlan(ctx context.Context, repoDir string) (openspec.WavePlanReport, error) {
	mainRoot, wts, err := resolveWaveRepoAndWorktrees(ctx, repoDir)
	if err != nil {
		return openspec.WavePlanReport{}, err
	}
	plan, err := analyzeUnifiedWavePlan(mainRoot, wts)
	if err != nil {
		return openspec.WavePlanReport{}, fmt.Errorf("анализ волн OpenSpec в %s: %w", mainRoot, err)
	}
	return plan, nil
}

// BuildWaveStatus объединяет единый граф волн (mainRoot + активные связанные worktree),
// живые worktree (ListWorktrees), прогресс tasks.md и read-only предпроверку конфликтов GitMergeTreeCheckRefs.
func BuildWaveStatus(ctx context.Context, repoDir string) (*WaveStatusReport, error) {
	mainRoot, wts, err := resolveWaveRepoAndWorktrees(ctx, repoDir)
	if err != nil {
		return nil, err
	}

	plan, err := analyzeUnifiedWavePlan(mainRoot, wts)
	if err != nil {
		return nil, fmt.Errorf("анализ волн OpenSpec в %s: %w", mainRoot, err)
	}

	baseBranch := detectBaseBranch(ctx, mainRoot)
	items := make([]WaveStatusItem, 0, len(plan.Waves))
	matchedWT := make(map[string]bool)

	for _, node := range plan.Waves {
		item := WaveStatusItem{
			Change:              node.Change,
			Wave:                node.Wave,
			OwnedPaths:          append([]string(nil), node.OwnedPaths...),
			DependsOn:           append([]string(nil), node.DependsOn...),
			BlockedBy:           append([]string(nil), node.BlockedBy...),
			MissingDependencies: append([]string(nil), node.MissingDependencies...),
			ParseError:          node.ParseError,
			Ready:               node.Ready,
		}
		if wt := findWorktreeForWave(wts, node.Change); wt != nil {
			matchedWT[canonicalPath(wt.Path)] = true
			populateWaveItemFromWorktree(ctx, &item, wt)
		} else if _, tasks, tErr := ListChangeTasks(mainRoot, node.Change); tErr == nil {
			item.TotalTasks = len(tasks)
			for _, t := range tasks {
				if t.Checked {
					item.DoneTasks++
				}
			}
		}
		items = append(items, item)
	}

	// Запасной проход на случай редкого дубликата worktree с несопоставленным путем.
	for i := range wts {
		wt := &wts[i]
		if wt.IsMain || wt.Bare {
			continue
		}
		wtPath := canonicalPath(wt.Path)
		if matchedWT[wtPath] {
			continue
		}
		slug := inferWaveSlugFromWorktree(wt)
		if slug == "" {
			continue
		}
		item := WaveStatusItem{
			Change: slug,
			Ready:  true,
		}
		populateWaveItemFromWorktree(ctx, &item, wt)
		items = append(items, item)
	}

	sort.Slice(items, func(i, j int) bool {
		wi, wj := items[i].Wave, items[j].Wave
		if wi != wj {
			if wi == 0 {
				return false
			}
			if wj == 0 {
				return true
			}
			return wi < wj
		}
		return items[i].Change < items[j].Change
	})

	// Read-only предпроверка конфликтов merge-tree против базовой ветки и попарно между активными волнами.
	if len(items) > 0 {
		mtCtx, mtCancel := context.WithTimeout(ctx, 5*time.Second)
		defer mtCancel()
		checkPair := func(a, b string) (*MergeTreeResult, bool) {
			if mtCtx.Err() != nil {
				return nil, false
			}
			if a == "" || b == "" || a == "DETACHED" || b == "DETACHED" || a == "HEAD" || b == "HEAD" || a == b {
				return nil, false
			}
			res, mErr := GitMergeTreeCheckRefs(mtCtx, mainRoot, a, b)
			if mErr != nil || res == nil || res.Clean {
				return nil, false
			}
			return res, true
		}

		for i := range items {
			b := items[i].Branch
			if !items[i].HasWorktree || b == "" || b == "DETACHED" || b == "HEAD" || b == baseBranch {
				continue
			}
			if baseBranch != "" {
				if res, conflicted := checkPair(baseBranch, b); conflicted {
					items[i].Conflicts = append(items[i].Conflicts, BriefConflictWarning{
						TargetBranch: baseBranch,
						Files:        res.ConflictFiles,
					})
				}
			}
		}
		for i := range items {
			bi := items[i].Branch
			if !items[i].HasWorktree || bi == "" || bi == "DETACHED" || bi == "HEAD" || bi == baseBranch {
				continue
			}
			for j := i + 1; j < len(items); j++ {
				bj := items[j].Branch
				if !items[j].HasWorktree || bj == "" || bj == "DETACHED" || bj == "HEAD" || bj == baseBranch || bj == bi {
					continue
				}
				if res, conflicted := checkPair(bi, bj); conflicted {
					items[i].Conflicts = append(items[i].Conflicts, BriefConflictWarning{
						TargetBranch: bj,
						Files:        res.ConflictFiles,
					})
					items[j].Conflicts = append(items[j].Conflicts, BriefConflictWarning{
						TargetBranch: bi,
						Files:        res.ConflictFiles,
					})
				}
			}
		}
	}

	return &WaveStatusReport{
		RepoRoot:     mainRoot,
		BaseBranch:   baseBranch,
		Waves:        items,
		Cycles:       plan.Cycles,
		PathOverlaps: plan.PathOverlaps,
	}, nil
}

// StartWaveBatch валидирует лимит параллелизма (<= MaxParallelWaves с учетом уже активных worktree),
// зависимости и пересечения owned_paths по единому графу волн, после чего создает связанные worktree.
func StartWaveBatch(ctx context.Context, client *Client, opts WaveUpOptions) (*WaveUpResult, error) {
	slugs, err := normalizeWaveSlugs(opts.Slugs)
	if err != nil {
		return nil, err
	}
	if len(slugs) > MaxParallelWaves {
		return nil, fmt.Errorf("превышен лимит параллельных волн: запрошено %d, максимум %d за один запуск", len(slugs), MaxParallelWaves)
	}

	mainRoot, wts, err := resolveWaveRepoAndWorktrees(ctx, opts.Repo)
	if err != nil {
		return nil, err
	}

	baseRef := opts.BaseRef
	if baseRef == "" {
		baseRef = "HEAD"
	}
	baseRef, err = ValidateGitBaseRef(ctx, mainRoot, baseRef)
	if err != nil {
		return nil, err
	}

	plan, err := analyzeUnifiedWavePlan(mainRoot, wts)
	if err != nil {
		return nil, fmt.Errorf("анализ волн OpenSpec в %s: %w", mainRoot, err)
	}

	targetSet := make(map[string]struct{}, len(slugs))
	for _, s := range slugs {
		targetSet[s] = struct{}{}
	}

	// Проверяем циклы зависимостей с участием целевых волн.
	for _, cyc := range plan.Cycles {
		for _, member := range cyc {
			if _, ok := targetSet[member]; ok {
				return nil, fmt.Errorf("обнаружен цикл зависимостей depends_on с участием волны %q: %s", member, strings.Join(cyc, " -> "))
			}
		}
	}

	nodeByChange := make(map[string]openspec.WaveNodeReport, len(plan.Waves))
	for _, n := range plan.Waves {
		nodeByChange[n.Change] = n
	}

	// Проверяем готовность каждой запрошенной волны из объединенного графа волн.
	for _, slug := range slugs {
		if node, ok := nodeByChange[slug]; ok {
			if node.ParseError != "" {
				return nil, fmt.Errorf("волна %q содержит ошибку frontmatter: %s", slug, node.ParseError)
			}
			if len(node.BlockedBy) > 0 {
				return nil, fmt.Errorf("волна %q заблокирована невыполненными зависимостями depends_on: %s", slug, strings.Join(node.BlockedBy, ", "))
			}
			if len(node.MissingDependencies) > 0 {
				return nil, fmt.Errorf("волна %q ссылается на отсутствующие зависимости depends_on: %s", slug, strings.Join(node.MissingDependencies, ", "))
			}
		}
	}

	// Подсчитываем уже активные worktree и собираем их slug для проверки owned_paths и общего лимита concurrency.
	activeWTCount := 0
	activeWTWaves := make(map[string]struct{})
	for i := range wts {
		wt := &wts[i]
		if wt.IsMain || wt.Bare {
			continue
		}
		activeWTCount++
		if s := inferWaveSlugFromWorktree(wt); s != "" {
			activeWTWaves[s] = struct{}{}
		}
	}

	for _, ov := range plan.PathOverlaps {
		_, aTarget := targetSet[ov.ChangeA]
		_, bTarget := targetSet[ov.ChangeB]
		_, aActive := activeWTWaves[ov.ChangeA]
		_, bActive := activeWTWaves[ov.ChangeB]
		if (aTarget && bTarget) || (aTarget && bActive) || (bTarget && aActive) {
			return nil, fmt.Errorf("конфликт owned_paths между параллельными волнами %q (%s) и %q (%s); разделите владение путями или задайте depends_on", ov.ChangeA, ov.PathA, ov.ChangeB, ov.PathB)
		}
	}

	// Предпроверка уже существующих worktree до создания новых (fail-closed).
	existingBySlug := make(map[string]*WorktreeInfo, len(slugs))
	for _, slug := range slugs {
		if wt := findWorktreeForWave(wts, slug); wt != nil {
			if !opts.ReuseExisting {
				return nil, fmt.Errorf("worktree для волны %q уже существует: %s (%s)", slug, canonicalPath(wt.Path), wt.Branch)
			}
			existingBySlug[slug] = wt
		}
	}

	// Проверяем суммарный лимит параллельных волн: активные worktree + net-new волны <= MaxParallelWaves.
	newWaves := len(slugs) - len(existingBySlug)
	if activeWTCount+newWaves > MaxParallelWaves {
		return nil, fmt.Errorf("превышен лимит параллельных волн: активно %d worktree + %d новых = %d, максимум %d", activeWTCount, newWaves, activeWTCount+newWaves, MaxParallelWaves)
	}

	// Предпроверка существующих веток refs/heads/feat/<slug> до создания первого worktree (fail-closed).
	for _, slug := range slugs {
		if _, reused := existingBySlug[slug]; reused {
			continue
		}
		if _, _, refErr := runGit(ctx, mainRoot, "show-ref", "--verify", "--quiet", "refs/heads/feat/"+slug); refErr == nil {
			return nil, fmt.Errorf("ветка feat/%s уже существует в %s; удалите старую ветку или выберите другой slug", slug, mainRoot)
		}
	}

	res := &WaveUpResult{
		RepoRoot: mainRoot,
		Waves:    make([]WaveUpItem, 0, len(slugs)),
	}

	for _, slug := range slugs {
		if wt, ok := existingBySlug[slug]; ok {
			wtPath := canonicalPath(wt.Path)
			taskID := ""
			if wt.Session != nil {
				taskID = strings.TrimSpace(wt.Session.TaskID)
			}
			res.Waves = append(res.Waves, WaveUpItem{
				Slug:        slug,
				Branch:      wt.Branch,
				WorktreeDir: wtPath,
				ChangeDir:   filepath.Join(wtPath, "openspec", "changes", slug),
				TaskID:      taskID,
				Reused:      true,
			})
			continue
		}

		// Если изменение openspec/changes/<slug> (каталог с proposal.md) уже присутствует в baseRef,
		// создаем worktree поверх него без перезаписи каркаса.
		if hasExistingChangeInBaseRef(ctx, mainRoot, baseRef, slug) {
			item, err := startExistingWaveWorktree(ctx, client, mainRoot, slug, baseRef, opts.ParentDir, opts.Actor)
			if err != nil {
				return res, fmt.Errorf("запуск волны %q: %w", slug, err)
			}
			res.Waves = append(res.Waves, *item)
			continue
		}

		sf, err := StartFeature(ctx, client, StartFeatureOptions{
			Repo:      mainRoot,
			Name:      slug,
			Why:       opts.Why,
			BaseRef:   baseRef,
			ParentDir: opts.ParentDir,
			Actor:     opts.Actor,
		})
		if err != nil {
			return res, fmt.Errorf("запуск волны %q: %w", slug, err)
		}
		res.Waves = append(res.Waves, WaveUpItem{
			Slug:        sf.Slug,
			Branch:      sf.Branch,
			WorktreeDir: sf.WorktreeDir,
			ChangeDir:   sf.ChangeDir,
			TaskID:      sf.TaskID,
		})
	}
	return res, nil
}

// MergeWaveBatch последовательно сливает указанные волны в основную ветку в топологическом порядке depends_on
// через штатный FinishChange (Merge=true, sdd-merge.lock), останавливаясь fail-closed при первой ошибке или конфликте.
func MergeWaveBatch(ctx context.Context, client *Client, opts WaveMergeOptions) (*WaveMergeResult, error) {
	slugs, err := normalizeWaveSlugs(opts.Slugs)
	if err != nil {
		return nil, err
	}
	snapshotArg := strings.TrimSpace(opts.SnapshotSHA)
	if opts.SnapshotSHA != "" && snapshotArg == "" {
		return nil, errors.New("флаг --snapshot не должен быть пустым")
	}
	if snapshotArg != "" && len(slugs) > 1 {
		return nil, errors.New("флаг --snapshot можно передавать только при слиянии одной волны")
	}

	mainRoot, wts, err := resolveWaveRepoAndWorktrees(ctx, opts.Repo)
	if err != nil {
		return nil, err
	}

	res := &WaveMergeResult{
		RepoRoot: mainRoot,
		Waves:    make([]WaveMergeItem, 0, len(slugs)),
	}

	// Предпроверка существования всех целевых worktree и загрузка метаданных depends_on/wave для топологического порядка.
	wtBySlug := make(map[string]*WorktreeInfo, len(slugs))
	metaBySlug := make(map[string]openspec.WaveMetadata, len(slugs))
	for _, slug := range slugs {
		wt := findWorktreeForWave(wts, slug)
		if wt == nil {
			err := fmt.Errorf("связанный worktree для волны %q не найден в %s", slug, mainRoot)
			res.FailedSlug = slug
			res.Waves = append(res.Waves, WaveMergeItem{
				Slug:  slug,
				Error: err.Error(),
			})
			return res, err
		}
		wtPath := canonicalPath(wt.Path)
		wtBySlug[slug] = wt
		meta, parseErr := loadWaveMetadataForMerge(wtPath, mainRoot, slug)
		if parseErr != nil {
			err := fmt.Errorf("волна %q содержит ошибку frontmatter: %w", slug, parseErr)
			res.FailedSlug = slug
			res.Waves = append(res.Waves, WaveMergeItem{
				Slug:        slug,
				WorktreeDir: wtPath,
				Branch:      wt.Branch,
				Error:       err.Error(),
			})
			return res, err
		}
		metaBySlug[slug] = meta
	}

	orderedSlugs, orderErr := topoSortMergeBatch(slugs, metaBySlug, openspec.ReadArchivedWaveSlugs(mainRoot), mainRoot)
	if orderErr != nil {
		return res, orderErr
	}

	for _, slug := range orderedSlugs {
		wt := wtBySlug[slug]
		wtPath := canonicalPath(wt.Path)

		var commitMsg string
		activeDir := filepath.Join(wtPath, "openspec", "changes", slug)
		_, activeErr := os.Stat(activeDir)
		isActive := activeErr == nil
		dirty, statusErr := GitStatus(ctx, wtPath)
		if statusErr != nil {
			res.FailedSlug = slug
			res.Waves = append(res.Waves, WaveMergeItem{
				Slug:        slug,
				WorktreeDir: wtPath,
				Branch:      wt.Branch,
				Error:       statusErr.Error(),
			})
			return res, fmt.Errorf("слияние волны %q: %w", slug, statusErr)
		}
		hasDirty := len(filterUntrackedHarnessDirs(dirty)) > 0

		if isActive || hasDirty {
			prefix := strings.TrimSpace(opts.CommitPrefix)
			if prefix == "" {
				err := fmt.Errorf("волна %q содержит незакоммиченные изменения или активную спецификацию; укажите --commit-prefix (например --commit-prefix feat) для автокоммита перед слиянием", slug)
				res.FailedSlug = slug
				res.Waves = append(res.Waves, WaveMergeItem{
					Slug:        slug,
					WorktreeDir: wtPath,
					Branch:      wt.Branch,
					Error:       err.Error(),
				})
				return res, err
			}
			// Fail-closed: перед архивацией и коммитом в рамках wave merge обязательно наличие проверенного ReviewSnapshot.
			if _, snapErr := LoadReviewSnapshot(wtPath); snapErr != nil {
				var err error
				if os.IsNotExist(snapErr) {
					err = fmt.Errorf("для волны %q не зафиксирован снимок ревью (.ctx/review-snapshot.json); выполните `ctx agent diff --dir %s --stat` перед слиянием", slug, wtPath)
				} else {
					err = fmt.Errorf("некорректный снимок ревью волны %q: %w", slug, snapErr)
				}
				res.FailedSlug = slug
				res.Waves = append(res.Waves, WaveMergeItem{
					Slug:        slug,
					WorktreeDir: wtPath,
					Branch:      wt.Branch,
					Error:       err.Error(),
				})
				return res, err
			}
			if strings.HasSuffix(prefix, ":") || strings.HasSuffix(prefix, "/") || strings.HasSuffix(prefix, "-") {
				commitMsg = prefix + " " + slug
			} else {
				commitMsg = prefix + ": " + slug
			}
		}

		finishRes, fErr := FinishChange(ctx, client, FinishChangeOptions{
			WorktreeDir:   wtPath,
			ChangeName:    slug,
			CommitMessage: commitMsg,
			SnapshotSHA:   snapshotArg,
			Merge:         true,
			Cleanup:       opts.Cleanup,
			NoSync:        opts.NoSync,
		})
		if fErr != nil {
			res.FailedSlug = slug
			res.Waves = append(res.Waves, WaveMergeItem{
				Slug:        slug,
				WorktreeDir: wtPath,
				Branch:      wt.Branch,
				Error:       fErr.Error(),
				Result:      finishRes,
			})
			return res, fmt.Errorf("слияние волны %q: %w", slug, fErr)
		}

		item := WaveMergeItem{
			Slug:          slug,
			WorktreeDir:   wtPath,
			Branch:        finishRes.Branch,
			Merged:        finishRes.Merged,
			AlreadyMerged: finishRes.AlreadyMerged,
			CommitSHA:     finishRes.CommitSHA,
			CleanedUp:     finishRes.CleanedUp,
			Result:        finishRes,
		}
		res.Waves = append(res.Waves, item)
		if finishRes.Merged {
			res.MergedCount++
		}
	}

	return res, nil
}

func resolveWaveRepoAndWorktrees(ctx context.Context, repoDir string) (string, []WorktreeInfo, error) {
	dir := strings.TrimSpace(repoDir)
	if dir == "" {
		dir = "."
	}
	absDir := canonicalPath(dir)
	info, statErr := os.Stat(absDir)
	if statErr != nil {
		return "", nil, fmt.Errorf("каталог %s недоступен: %w", absDir, statErr)
	}
	if !info.IsDir() {
		return "", nil, fmt.Errorf("путь %s не является каталогом", absDir)
	}
	wts, wtErr := ListWorktrees(ctx, absDir, "")
	if wtErr != nil {
		return "", nil, fmt.Errorf("получить список worktree в %s: %w", absDir, wtErr)
	}
	mainRoot := absDir
	for _, wt := range wts {
		if wt.IsMain && !wt.Bare {
			mainRoot = canonicalPath(wt.Path)
			break
		}
	}
	return mainRoot, wts, nil
}

func analyzeUnifiedWavePlan(mainRoot string, wts []WorktreeInfo) (openspec.WavePlanReport, error) {
	archived := openspec.ReadArchivedWaveSlugs(mainRoot)
	active := make(map[string]openspec.WaveAnalysisInput)

	changesDir := filepath.Join(mainRoot, "openspec", "changes")
	entries, err := os.ReadDir(changesDir)
	if err != nil && !os.IsNotExist(err) {
		return openspec.WavePlanReport{}, err
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "archive" || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		name := e.Name()
		active[name] = readWaveAnalysisInput(filepath.Join(changesDir, name, "proposal.md"))
	}

	// Наслаиваем живые proposal.md из всех активных связанных worktree, чтобы циклы, блокировки
	// и пересечения owned_paths вычислялись по полному объединенному набору волн.
	for i := range wts {
		wt := &wts[i]
		if wt.IsMain || wt.Bare {
			continue
		}
		wtPath := canonicalPath(wt.Path)
		slug := inferWaveSlugFromWorktree(wt)
		if slug == "" {
			continue
		}
		proposalPath := filepath.Join(wtPath, "openspec", "changes", slug, "proposal.md")
		if _, statErr := os.Stat(proposalPath); statErr == nil {
			active[slug] = readWaveAnalysisInput(proposalPath)
		} else if _, exists := active[slug]; !exists {
			active[slug] = openspec.WaveAnalysisInput{}
		}
	}

	return openspec.AnalyzeWaveMetadata(active, archived), nil
}

func readWaveAnalysisInput(proposalPath string) openspec.WaveAnalysisInput {
	var item openspec.WaveAnalysisInput
	raw, err := os.ReadFile(proposalPath)
	if err != nil {
		return item
	}
	meta, hasMeta, pErr := openspec.ParseProposalWaveMetadata(string(raw))
	if pErr != nil {
		item.ParseError = pErr.Error()
	} else if hasMeta {
		item.Metadata = meta
	}
	return item
}

func loadWaveMetadataForMerge(wtPath, mainRoot, slug string) (openspec.WaveMetadata, error) {
	candidates := []string{
		filepath.Join(wtPath, "openspec", "changes", slug, "proposal.md"),
	}
	if matches, gErr := filepath.Glob(filepath.Join(wtPath, "openspec", "changes", "archive", "*-"+slug, "proposal.md")); gErr == nil && len(matches) > 0 {
		sort.Strings(matches)
		candidates = append(candidates, matches[len(matches)-1])
	}
	candidates = append(candidates, filepath.Join(mainRoot, "openspec", "changes", slug, "proposal.md"))
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		meta, hasMeta, pErr := openspec.ParseProposalWaveMetadata(string(raw))
		if pErr != nil {
			return openspec.WaveMetadata{}, pErr
		}
		if hasMeta {
			return meta, nil
		}
		return openspec.WaveMetadata{}, nil
	}
	return openspec.WaveMetadata{}, nil
}

func topoSortMergeBatch(slugs []string, metaBySlug map[string]openspec.WaveMetadata, archived map[string]struct{}, mainRoot string) ([]string, error) {
	cliOrder := make(map[string]int, len(slugs))
	for i, s := range slugs {
		cliOrder[s] = i
	}
	inDegree := make(map[string]int, len(slugs))
	dependents := make(map[string][]string, len(slugs))

	for _, slug := range slugs {
		seenDep := make(map[string]struct{})
		for _, dep := range metaBySlug[slug].DependsOn {
			if _, dup := seenDep[dep]; dup {
				continue
			}
			seenDep[dep] = struct{}{}
			if dep == slug {
				return nil, fmt.Errorf("обнаружен цикл зависимостей depends_on в пакете слияния: %s -> %s", slug, slug)
			}
			if _, inBatch := cliOrder[dep]; inBatch {
				dependents[dep] = append(dependents[dep], slug)
				inDegree[slug]++
				continue
			}
			if _, isArch := archived[dep]; isArch {
				continue
			}
			return nil, fmt.Errorf("волна %q зависит от невыполненной зависимости depends_on %q (не заархивирована в %s и отсутствует в текущем пакете слияния)", slug, dep, mainRoot)
		}
	}

	waveLess := func(a, b string) bool {
		wa, wb := metaBySlug[a].Wave, metaBySlug[b].Wave
		if wa != wb {
			if wa == 0 {
				return false
			}
			if wb == 0 {
				return true
			}
			return wa < wb
		}
		return cliOrder[a] < cliOrder[b]
	}

	ready := make([]string, 0, len(slugs))
	for _, s := range slugs {
		if inDegree[s] == 0 {
			ready = append(ready, s)
		}
	}
	sort.Slice(ready, func(i, j int) bool { return waveLess(ready[i], ready[j]) })

	ordered := make([]string, 0, len(slugs))
	for len(ready) > 0 {
		u := ready[0]
		ready = ready[1:]
		ordered = append(ordered, u)
		for _, v := range dependents[u] {
			inDegree[v]--
			if inDegree[v] == 0 {
				ready = append(ready, v)
			}
		}
		sort.Slice(ready, func(i, j int) bool { return waveLess(ready[i], ready[j]) })
	}

	if len(ordered) != len(slugs) {
		var stuck []string
		for _, s := range slugs {
			if inDegree[s] > 0 {
				stuck = append(stuck, s)
			}
		}
		return nil, fmt.Errorf("обнаружен цикл зависимостей depends_on в пакете слияния с участием волн: %s", strings.Join(stuck, ", "))
	}
	return ordered, nil
}

func hasExistingChangeInBaseRef(ctx context.Context, mainRoot, baseRef, slug string) bool {
	treeType, _, err := runGit(ctx, mainRoot, "cat-file", "-t", baseRef+":openspec/changes/"+slug)
	if err != nil || strings.TrimSpace(treeType) != "tree" {
		return false
	}
	propType, _, err := runGit(ctx, mainRoot, "cat-file", "-t", baseRef+":openspec/changes/"+slug+"/proposal.md")
	return err == nil && strings.TrimSpace(propType) == "blob"
}

func startExistingWaveWorktree(ctx context.Context, client *Client, mainRoot, slug, baseRef, parentDir, actor string) (*WaveUpItem, error) {
	resolvedActor := strings.TrimSpace(actor)
	isPlaceholderActor := resolvedActor == "" || resolvedActor == "dev" || resolvedActor == "agent-host" || resolvedActor == "unknown"
	if client != nil && strings.TrimSpace(client.BaseURL) != "" && isPlaceholderActor {
		meCtx, meCancel := context.WithTimeout(ctx, 2*time.Second)
		if me, mErr := client.Me(meCtx); mErr == nil && me != nil && strings.TrimSpace(me.ID) != "" {
			resolvedActor = strings.TrimSpace(me.ID)
		}
		meCancel()
	}

	branch := "feat/" + slug
	prep, err := PrepareWorktree(ctx, client, PrepareWorktreeOptions{
		Repo:    mainRoot,
		Branch:  branch,
		BaseRef: baseRef,
		Dir:     parentDir,
		Phase:   contracts.PhaseSpec,
		Actor:   resolvedActor,
	})
	if err != nil {
		return nil, err
	}
	rollback := func() {
		if rmErr := RemoveWorktree(ctx, mainRoot, prep.TargetDir, true); rmErr == nil {
			_, _, _ = runGit(ctx, mainRoot, "branch", "-D", branch)
		}
	}

	binding := prep.Binding
	binding.SpecSlug = slug
	binding.SpecTitle = slug
	if rawID, rErr := os.ReadFile(filepath.Join(prep.TargetDir, "openspec", "changes", slug, ".task-id")); rErr == nil {
		if parsed, pErr := uuid.Parse(strings.TrimSpace(string(rawID))); pErr == nil {
			binding.TaskID = parsed.String()
		}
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
		rollback()
		return nil, fmt.Errorf("материализация .ctx в %s: %w", prep.TargetDir, err)
	}
	if err := SaveSessionBinding(prep.TargetDir, binding); err != nil {
		rollback()
		return nil, fmt.Errorf("сохранение привязки сессии в %s: %w", prep.TargetDir, err)
	}
	return &WaveUpItem{
		Slug:        slug,
		Branch:      branch,
		WorktreeDir: prep.TargetDir,
		ChangeDir:   filepath.Join(prep.TargetDir, "openspec", "changes", slug),
		TaskID:      binding.TaskID,
	}, nil
}

func normalizeWaveSlugs(rawSlugs []string) ([]string, error) {
	if len(rawSlugs) == 0 {
		return nil, errors.New("укажите хотя бы один slug волны")
	}
	seen := make(map[string]struct{}, len(rawSlugs))
	out := make([]string, 0, len(rawSlugs))
	for _, raw := range rawSlugs {
		if raw == "" || strings.TrimSpace(raw) == "" {
			return nil, fmt.Errorf("некорректный slug волны %q: пустое значение", raw)
		}
		if strings.Contains(raw, "..") || strings.ContainsAny(raw, `/\`) {
			return nil, fmt.Errorf("некорректный slug волны %q: разделители пути и '..' запрещены", raw)
		}
		if strings.HasPrefix(raw, "-") {
			return nil, fmt.Errorf("некорректный slug волны %q: ведущий дефис запрещен", raw)
		}
		for _, r := range raw {
			if unicode.IsControl(r) || unicode.IsSpace(r) {
				return nil, fmt.Errorf("некорректный slug волны %q: пробелы и управляющие символы запрещены", raw)
			}
		}
		s := strings.ToLower(raw)
		if !reValidWaveSlug.MatchString(s) {
			return nil, fmt.Errorf("некорректный slug волны %q: допустимы только [a-z0-9_-] начиная с буквы или цифры (до 128 символов)", raw)
		}
		if strings.EqualFold(s, "archive") {
			return nil, fmt.Errorf("некорректный slug волны %q: имя archive зарезервировано", raw)
		}
		if _, dup := seen[s]; dup {
			return nil, fmt.Errorf("дублирующийся slug волны %q", s)
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out, nil
}

func findWorktreeForWave(wts []WorktreeInfo, slug string) *WorktreeInfo {
	for i := range wts {
		wt := &wts[i]
		if wt.IsMain || wt.Bare {
			continue
		}
		if wt.Session != nil && strings.TrimSpace(wt.Session.SpecSlug) == slug {
			return wt
		}
	}
	for i := range wts {
		wt := &wts[i]
		if wt.IsMain || wt.Bare {
			continue
		}
		if wt.Session != nil && strings.TrimSpace(wt.Session.SpecSlug) != "" && strings.TrimSpace(wt.Session.SpecSlug) != slug {
			continue
		}
		if branchSlugMatchesChange(wt.Branch, slug) {
			return wt
		}
	}
	return nil
}

func inferWaveSlugFromWorktree(wt *WorktreeInfo) string {
	if wt == nil {
		return ""
	}
	if wt.Session != nil && strings.TrimSpace(wt.Session.SpecSlug) != "" {
		return strings.TrimSpace(wt.Session.SpecSlug)
	}
	b := strings.TrimSpace(wt.Branch)
	for _, pref := range []string{"feat/", "fix/", "chore/"} {
		if strings.HasPrefix(b, pref) {
			if s := strings.TrimPrefix(b, pref); s != "" {
				return s
			}
		}
	}
	if changes, err := ListOpenSpecChanges(wt.Path); err == nil && len(changes) > 0 {
		if active := ResolveActiveChange(wt.Path, wt.Branch, wt.Session, changes); active != nil {
			return active.Name
		}
	}
	return ""
}

func populateWaveItemFromWorktree(ctx context.Context, item *WaveStatusItem, wt *WorktreeInfo) {
	wtPath := canonicalPath(wt.Path)
	item.HasWorktree = true
	item.WorktreePath = wtPath
	item.Branch = wt.Branch
	item.Phase = string(contracts.PhaseSpec)
	if wt.Session != nil && strings.TrimSpace(string(wt.Session.Phase)) != "" {
		item.Phase = string(wt.Session.Phase)
	}
	if files, err := GitStatus(ctx, wtPath); err == nil {
		item.DirtyCount = len(filterUntrackedHarnessDirs(files))
	} else {
		item.DirtyCount = wt.DirtyCount
	}
	item.BehindMain = countCommitsBehindMain(ctx, wtPath)
	if _, tasks, err := ListChangeTasks(wtPath, item.Change); err == nil {
		item.TotalTasks = len(tasks)
		item.DoneTasks = 0
		for _, t := range tasks {
			if t.Checked {
				item.DoneTasks++
			}
		}
	}
	if snap, err := LoadReviewSnapshot(wtPath); err == nil && snap != nil {
		item.HasReviewSnapshot = true
		item.ReviewSnapshotShort = shortHexPrefix(snap.SnapshotSHA256)
	}
}
