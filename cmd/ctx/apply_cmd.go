package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// ApplyPlan описывает вычисленный набор локальных сборочных и операторских действий для ctx apply.
type ApplyPlan struct {
	HeadSHA          string                     `json:"head_sha,omitempty"`
	LastAppliedSHA   string                     `json:"last_applied_sha,omitempty"`
	NeedInstallLocal bool                       `json:"need_install_local"`
	NeedReloadCP     bool                       `json:"need_reload_cp"`
	ChangedLocal     []string                   `json:"changed_local,omitempty"`
	ChangedCP        []string                   `json:"changed_cp,omitempty"`
	QueuedActions    []ctxclient.OperatorAction `json:"queued_actions,omitempty"`
	PendingBundles   []string                   `json:"pending_bundles,omitempty"`
}

var (
	applyLocalPrefixes = []string{
		"cmd/ctx/",
		"cmd/harnessd/",
		"cmd/harness-hook/",
		"internal/ctxclient/",
		"internal/harness/",
		"internal/openspec/",
		"internal/hookwire/",
		"internal/adapters/",
		"internal/security/",
		"internal/backup/",
		"internal/contracts/",
		"internal/ctxpaths/",
		"internal/gitops/",
		"internal/hubclient/",
		"internal/tui/",
		"internal/adrparser/",
		".agents/skills/ctx/",
	}
	applyLocalExact = map[string]bool{
		"go.mod":                           true,
		"go.sum":                           true,
		"Makefile":                         true,
		"embed_skills.go":                  true,
		"scripts/launch-harnessd-local.sh": true,
	}
	applyCPPrefixes = []string{
		"cmd/ctx-serve/",
		"internal/api/",
		"internal/store/",
		"internal/jobs/",
		"internal/sources/",
		"internal/contextpack/",
		"internal/openviking/",
		"internal/contracts/",
		"internal/mcp/",
		"internal/security/",
		"internal/service/",
		"internal/web/",
		"internal/openspec/",
		"internal/backup/",
		"internal/notify/",
		"internal/adrparser/",
		"internal/ctxpaths/",
		"deploy/docker/",
	}
	applyCPExact = map[string]bool{
		"go.mod": true,
		"go.sum": true,
	}
)

// PlanApplyActions определяет по списку измененных файлов, нужно ли пересобрать
// локальные бинарники (`make install-local`) и/или перезагрузить Docker control-plane (`make reload-cp`).
func PlanApplyActions(changedFiles []string, forceAll bool) ApplyPlan {
	plan := ApplyPlan{}
	if forceAll {
		plan.NeedInstallLocal = true
		plan.NeedReloadCP = true
	}
	seenLocal := make(map[string]struct{})
	seenCP := make(map[string]struct{})
	for _, raw := range changedFiles {
		p := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(raw)), "./")
		if p == "" {
			continue
		}
		if matchesApplyTarget(p, applyLocalPrefixes, applyLocalExact) {
			plan.NeedInstallLocal = true
			if _, ok := seenLocal[p]; !ok {
				seenLocal[p] = struct{}{}
				plan.ChangedLocal = append(plan.ChangedLocal, p)
			}
		}
		if matchesApplyTarget(p, applyCPPrefixes, applyCPExact) {
			plan.NeedReloadCP = true
			if _, ok := seenCP[p]; !ok {
				seenCP[p] = struct{}{}
				plan.ChangedCP = append(plan.ChangedCP, p)
			}
		}
	}
	sort.Strings(plan.ChangedLocal)
	sort.Strings(plan.ChangedCP)
	return plan
}

func matchesApplyTarget(p string, prefixes []string, exact map[string]bool) bool {
	if exact[p] {
		return true
	}
	for _, pref := range prefixes {
		if strings.HasPrefix(p, pref) {
			return true
		}
	}
	return false
}

// ApplyCmd реализует операторскую команду `ctx apply` для безопасного обновления локальных
// бинарников, Docker control-plane и применения подготовленных комплектов bundle/.
type ApplyCmd struct {
	Dir      string `default:"." help:"Каталог репозитория"`
	StateDir string `env:"SDD_HARNESS_STATE_DIR" help:"Каталог состояния CTX Daemon (по умолчанию ~/.ctx/state)"`
	Bundle   bool   `name:"bundle" help:"Применить подготовленный комплект openspec/changes/<slug>/bundle/ в целевой worktree и удалить bundle/"`
	Change   string `name:"change" help:"Имя изменения OpenSpec для режима --bundle (автоопределение, если комплект один)"`
	DryRun   bool   `name:"dry-run" help:"Только показать план без выполнения команд и записи файлов"`
	Yes      bool   `short:"y" help:"Выполнить запланированные операторские действия без интерактивного вопроса [y/N]"`
	All      bool   `help:"Принудительно запланировать обе цели (install-local и reload-cp)"`
	Force    bool   `help:"Игнорировать предупреждения об активных агентах и незакрытых маркерах аудита"`
	JSON     bool   `name:"json" help:"Вывести план/результат в формате JSON"`
}

func (c *ApplyCmd) Run(cli *CLI) error {
	ctx := context.Background()
	if c.Bundle {
		return runApplyBundle(ctx, cli, c)
	}
	repoDir, err := resolveGitRepoRootForApply(ctx, c.Dir)
	if err != nil {
		return err
	}
	plan, stampPath, err := buildUnifiedApplyPlan(ctx, repoDir, c)
	if err != nil {
		return err
	}

	if c.DryRun {
		if c.JSON {
			return writeApplyJSON(cli, plan)
		}
		printApplyPlan(cli, plan, true)
		return nil
	}

	if !plan.NeedInstallLocal && !plan.NeedReloadCP && len(plan.QueuedActions) == 0 {
		if c.JSON {
			return writeApplyJSON(cli, map[string]any{"status": "up_to_date", "plan": plan})
		}
		fmt.Fprintf(cli.stdout(), "Локальный стенд уже актуален на %s.\n", shortApplySHA(plan.HeadSHA))
		if len(plan.PendingBundles) > 0 {
			fmt.Fprintf(cli.stdout(), "Обнаружены комплекты bundle/: %s (применить: ctx apply --bundle).\n", strings.Join(plan.PendingBundles, ", "))
		}
		return nil
	}

	if err := checkApplySafetyGuards(ctx, cli, repoDir, c, plan); err != nil {
		return err
	}
	if !c.JSON {
		printApplyPlan(cli, plan, false)
	}
	if hasMutatingQueuedActions(plan.QueuedActions) {
		ok, err := confirmQueuedApply(cli, c, plan)
		if err != nil {
			return err
		}
		if !ok {
			if c.JSON {
				return writeApplyJSON(cli, map[string]any{"status": "canceled", "plan": plan})
			}
			fmt.Fprintln(cli.stdout(), "Отменено.")
			return nil
		}
	}

	executed, finalPlan, err := executeUnifiedApplyPlan(ctx, cli, repoDir, stampPath, c, plan)
	if err != nil {
		return err
	}
	if c.JSON {
		return writeApplyJSON(cli, map[string]any{"status": "applied", "executed": executed, "plan": finalPlan})
	}
	fmt.Fprintf(cli.stdout(), "Стенд обновлен до %s (выполнено: %s).\n", shortApplySHA(finalPlan.HeadSHA), strings.Join(executed, ", "))
	return nil
}

func writeApplyJSON(cli *CLI, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(raw))
	return nil
}

func buildUnifiedApplyPlan(ctx context.Context, repoDir string, c *ApplyCmd) (ApplyPlan, string, error) {
	headSHA, err := ctxclient.GitHeadSHA(ctx, repoDir)
	if err != nil {
		return ApplyPlan{}, "", fmt.Errorf("не удалось определить HEAD в %s: %w", repoDir, err)
	}
	stampPath, err := applyStampPath(ctx, repoDir)
	if err != nil {
		return ApplyPlan{}, "", err
	}
	var lastSHA string
	if raw, rErr := os.ReadFile(stampPath); rErr == nil {
		lastSHA = strings.TrimSpace(string(raw))
	}
	q, err := ctxclient.LoadOperatorQueue(ctx, repoDir)
	if err != nil {
		return ApplyPlan{}, "", err
	}

	var changed []string
	forceAll := c.All
	if !forceAll {
		if lastSHA == "" {
			if files, dErr := gitChangedFilesBetweenRefs(ctx, repoDir, "HEAD~1", "HEAD"); dErr == nil && len(files) > 0 {
				changed = files
			} else if rootFiles, rErr := gitRootCommitFiles(ctx, repoDir); rErr == nil {
				changed = rootFiles
			} else {
				forceAll = true
			}
		} else if lastSHA != headSHA {
			if files, dErr := gitChangedFilesBetweenRefs(ctx, repoDir, lastSHA, headSHA); dErr == nil {
				changed = files
			} else {
				forceAll = true
			}
		}
	}

	plan := PlanApplyActions(changed, forceAll)
	plan.HeadSHA = headSHA
	plan.LastAppliedSHA = lastSHA
	plan.QueuedActions = sortQueuedOperatorActions(q.Actions)
	mergeQueuedRebuildTargets(&plan, plan.QueuedActions)
	if bundles, bErr := discoverPendingBundles(ctx, repoDir, ""); bErr == nil && len(bundles) > 0 {
		for _, b := range bundles {
			plan.PendingBundles = append(plan.PendingBundles, b.Slug)
		}
		sort.Strings(plan.PendingBundles)
	}
	return plan, stampPath, nil
}

func checkApplySafetyGuards(ctx context.Context, cli *CLI, repoDir string, c *ApplyCmd, plan ApplyPlan) error {
	if c.Force {
		return nil
	}
	if markers := readUnresolvedAuditMarkersForApply(c.StateDir); len(markers) > 0 {
		return fmt.Errorf("обнаружены незакрытые маркеры аудита CTX Daemon (%d: %s); сначала выполните `ctx unlock` или передайте --force",
			len(markers), strings.Join(markers, ", "))
	}
	if plan.NeedInstallLocal || hasQueuedKind(plan.QueuedActions, ctxclient.OpKindPruneWorktree) {
		if working := fetchWorkingAgentLeasesForApply(ctx, cli.clientForDir(repoDir)); len(working) > 0 {
			return fmt.Errorf("обнаружены активные работающие агенты (%s); дождитесь завершения ходов перед перезапуском CTX Daemon или удалением worktree, либо передайте --force",
				strings.Join(working, ", "))
		}
	}
	return nil
}

func executeUnifiedApplyPlan(ctx context.Context, cli *CLI, repoDir, stampPath string, c *ApplyCmd, plan ApplyPlan) ([]string, ApplyPlan, error) {
	var executed []string
	initialHead := plan.HeadSHA
	committed := false

	// 1. Pre-rebuild действия очереди: apply_bundle -> prune_worktree -> commit_paths.
	for _, a := range plan.QueuedActions {
		if a.Kind == ctxclient.OpKindRebuild || a.Kind == ctxclient.OpKindGitPush {
			continue
		}
		label, err := executeQueuedAction(ctx, repoDir, a)
		if err != nil {
			return executed, plan, err
		}
		if _, rErr := ctxclient.RemoveOperatorAction(ctx, repoDir, a.ID); rErr != nil {
			return executed, plan, rErr
		}
		executed = append(executed, label)
		if a.Kind == ctxclient.OpKindCommitPaths {
			committed = true
			if refreshed, hErr := ctxclient.GitHeadSHA(ctx, repoDir); hErr == nil {
				plan.HeadSHA = refreshed
			}
		}
	}

	// Если commit_paths продвинул HEAD и в очереди есть rebuild(auto), пересчитываем нужные цели сборки.
	if committed && plan.HeadSHA != initialHead && hasQueuedAutoRebuild(plan.QueuedActions) {
		baseRef := plan.LastAppliedSHA
		if baseRef == "" {
			baseRef = initialHead
		}
		if changed, dErr := gitChangedFilesBetweenRefs(ctx, repoDir, baseRef, plan.HeadSHA); dErr == nil {
			recalc := PlanApplyActions(changed, false)
			plan.NeedInstallLocal = plan.NeedInstallLocal || recalc.NeedInstallLocal
			plan.NeedReloadCP = plan.NeedReloadCP || recalc.NeedReloadCP
			plan.ChangedLocal = recalc.ChangedLocal
			plan.ChangedCP = recalc.ChangedCP
		}
	}

	// 2. Пересборка локальных бинарников / control-plane.
	if plan.NeedInstallLocal {
		if err := runMakeTarget(ctx, repoDir, "install-local", cli, c.JSON); err != nil {
			return executed, plan, fmt.Errorf("make install-local: %w", err)
		}
		executed = append(executed, "install-local")
	}
	if plan.NeedReloadCP {
		if err := runMakeTarget(ctx, repoDir, "reload-cp", cli, c.JSON); err != nil {
			return executed, plan, fmt.Errorf("make reload-cp: %w", err)
		}
		executed = append(executed, "reload-cp")
	}
	if plan.NeedInstallLocal || plan.NeedReloadCP {
		if err := ctxclient.WriteApplyStamp(stampPath, plan.HeadSHA); err != nil {
			return executed, plan, fmt.Errorf("запись маркера %s: %w", stampPath, err)
		}
	}
	for _, a := range plan.QueuedActions {
		if a.Kind != ctxclient.OpKindRebuild {
			continue
		}
		if _, rErr := ctxclient.RemoveOperatorAction(ctx, repoDir, a.ID); rErr != nil {
			return executed, plan, rErr
		}
	}

	// 3. Post-rebuild действия очереди: git_push.
	for _, a := range plan.QueuedActions {
		if a.Kind != ctxclient.OpKindGitPush {
			continue
		}
		label, err := executeQueuedAction(ctx, repoDir, a)
		if err != nil {
			return executed, plan, err
		}
		if _, rErr := ctxclient.RemoveOperatorAction(ctx, repoDir, a.ID); rErr != nil {
			return executed, plan, rErr
		}
		executed = append(executed, label)
	}
	return executed, plan, nil
}

func printApplyPlan(cli *CLI, plan ApplyPlan, dryRun bool) {
	prefix := "План ctx apply"
	if dryRun {
		prefix = "План ctx apply (dry-run)"
	}
	fmt.Fprintf(cli.stdout(), "%s (HEAD=%s", prefix, shortApplySHA(plan.HeadSHA))
	if plan.LastAppliedSHA != "" {
		fmt.Fprintf(cli.stdout(), ", last=%s", shortApplySHA(plan.LastAppliedSHA))
	}
	fmt.Fprintln(cli.stdout(), "):")
	if !plan.NeedInstallLocal && !plan.NeedReloadCP && len(plan.QueuedActions) == 0 && len(plan.PendingBundles) == 0 {
		fmt.Fprintln(cli.stdout(), "  - Обновление не требуется (значимых изменений не обнаружено).")
		return
	}
	for i, a := range plan.QueuedActions {
		fmt.Fprintf(cli.stdout(), "  %d. [%s] %s -- %s\n", i+1, a.ID, formatOperatorActionSummary(a), a.Reason)
	}
	if plan.NeedInstallLocal {
		fmt.Fprintf(cli.stdout(), "  - make install-local (файлов: %d)\n", len(plan.ChangedLocal))
	}
	if plan.NeedReloadCP {
		fmt.Fprintf(cli.stdout(), "  - make reload-cp (файлов: %d)\n", len(plan.ChangedCP))
	}
	if len(plan.PendingBundles) > 0 {
		fmt.Fprintf(cli.stdout(), "  - Обнаружены комплекты bundle/: %s (применить: ctx apply --bundle)\n", strings.Join(plan.PendingBundles, ", "))
	}
}

func applyStampPath(ctx context.Context, repoDir string) (string, error) {
	commonDir, err := ctxclient.ResolveGitCommonDir(ctx, repoDir)
	if err != nil {
		return "", fmt.Errorf("git rev-parse --git-common-dir: %w", err)
	}
	return filepath.Join(commonDir, "sdd-last-applied-sha"), nil
}

func gitChangedFilesBetweenRefs(ctx context.Context, repoDir, fromRef, toRef string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "git", "diff", "--name-only", "-z", fromRef+".."+toRef)
	cmd.Dir = repoDir
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var files []string
	for raw := range strings.SplitSeq(string(out), "\x00") {
		p := strings.TrimSpace(raw)
		if p != "" {
			files = append(files, p)
		}
	}
	return files, nil
}

func readUnresolvedAuditMarkersForApply(stateDir string) []string {
	stateDir = defaultStateDir(stateDir)
	markersDir := filepath.Join(stateDir, "audit_spool", "markers")
	entries, err := os.ReadDir(markersDir)
	if err != nil {
		return nil
	}
	var out []string
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		raw, rErr := os.ReadFile(filepath.Join(markersDir, ent.Name()))
		if rErr != nil {
			out = append(out, strings.TrimSuffix(ent.Name(), ".json"))
			continue
		}
		var m harness.PendingActionMarker
		if json.Unmarshal(raw, &m) == nil && strings.TrimSpace(m.ActionID) != "" {
			out = append(out, m.ActionID)
		} else {
			out = append(out, strings.TrimSuffix(ent.Name(), ".json"))
		}
	}
	sort.Strings(out)
	return out
}

func fetchWorkingAgentLeasesForApply(ctx context.Context, client *ctxclient.Client) []string {
	if client == nil || strings.TrimSpace(client.BaseURL) == "" {
		return nil
	}
	lCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, err := client.DoJSON(lCtx, "GET", "/api/v1/leases?active_only=true", nil)
	if err != nil {
		return nil
	}
	var resp struct {
		Leases []ctxclient.BriefLeaseSummary `json:"leases"`
	}
	if json.Unmarshal(raw, &resp) != nil {
		return nil
	}
	var working []string
	for _, l := range resp.Leases {
		if strings.EqualFold(strings.TrimSpace(l.State), store.AgentLeaseStateWorking) {
			working = append(working, fmt.Sprintf("%s (%s/%s)", l.WorktreeKey, l.ActorID, l.AgentKind))
		}
	}
	sort.Strings(working)
	return working
}

func runMakeTarget(ctx context.Context, repoDir, target string, cli *CLI, jsonMode bool) error {
	cmd := exec.CommandContext(ctx, "make", target)
	cmd.Dir = repoDir
	if jsonMode {
		cmd.Stdout = cli.stderr()
	} else {
		cmd.Stdout = cli.stdout()
	}
	cmd.Stderr = cli.stderr()
	return cmd.Run()
}

func shortApplySHA(sha string) string {
	sha = strings.TrimSpace(sha)
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}
