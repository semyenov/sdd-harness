package inlinehelper

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func dirExists(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func findMainWorktreeRoot(dir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	wts, err := ctxclient.ListWorktrees(ctx, dir, "")
	if err == nil {
		for _, wt := range wts {
			if wt.IsMain && dirExists(wt.Path) {
				return wt.Path
			}
		}
	}
	return ""
}

func resolveSurvivingRepoRoot(workDir, cfgWorkDir string, brief *ctxclient.BriefSummary) string {
	cleanWD := filepath.Clean(strings.TrimSpace(workDir))
	if absWD, err := filepath.Abs(cleanWD); err == nil {
		cleanWD = absWD
	}
	if cfg := strings.TrimSpace(cfgWorkDir); cfg != "" {
		if absCfg, err := filepath.Abs(cfg); err == nil && absCfg != cleanWD && dirExists(absCfg) {
			if root := findMainWorktreeRoot(absCfg); root != "" {
				return root
			}
		}
	}
	if brief != nil {
		for _, wt := range brief.LinkedWorktrees {
			p := strings.TrimSpace(wt.Path)
			if p == "" {
				continue
			}
			absP := filepath.Clean(p)
			if a, err := filepath.Abs(absP); err == nil {
				absP = a
			}
			if absP == cleanWD || !dirExists(absP) {
				continue
			}
			if root := findMainWorktreeRoot(absP); root != "" {
				return root
			}
		}
	}
	for cur := filepath.Dir(cleanWD); cur != "" && cur != cleanWD; {
		if dirExists(cur) {
			if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
				if root := findMainWorktreeRoot(cur); root != "" {
					return root
				}
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}

func (m *Model) loadSnapshotCmd() tea.Cmd {
	if wd := strings.TrimSpace(m.workDir); wd != "" {
		if absWD, err := filepath.Abs(wd); err != nil || !dirExists(absWD) {
			if root := resolveSurvivingRepoRoot(m.workDir, m.cfg.WorkDir, m.brief); root != "" {
				m.workDir = root
			}
		}
	}
	workDir := m.workDir
	stateDir := m.effectiveStateDir()
	cl := m.cfg.Client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		brief, err := ctxclient.BuildBrief(ctx, cl, workDir)
		if err != nil {
			return snapshotMsg{err: err}
		}
		markers, note := inspectAuditSpoolReadOnly(stateDir)
		var items []reviewItem
		if cl != nil && brief.ControlPlane.Reachable {
			var (
				propItems []reviewItem
				specItems []reviewItem
				wg        sync.WaitGroup
			)
			wg.Go(func() {
				pCtx, pCancel := context.WithTimeout(ctx, 4*time.Second)
				defer pCancel()
				if props, pErr := cl.ListProposals(pCtx, contracts.ProposalPending); pErr == nil {
					for _, p := range props {
						propItems = append(propItems, reviewItem{
							IsSpec:    false,
							ID:        p.ID,
							ShortID:   shortID(p.ID),
							Kind:      string(p.Kind),
							Title:     p.Title,
							SHA:       p.BlobSHA256,
							Body:      p.BodyText,
							ProjectID: p.ProjectID,
							RepoName:  p.RepoName,
							WebURL:    p.WebURL,
						})
					}
				}
			})
			wg.Go(func() {
				sCtx, sCancel := context.WithTimeout(ctx, 4*time.Second)
				defer sCancel()
				if specs, sErr := cl.ListSpecs(sCtx); sErr == nil {
					for _, sp := range specs {
						if sp.Status != contracts.SpecApproved {
							specItems = append(specItems, reviewItem{
								IsSpec:    true,
								ID:        sp.Slug,
								ShortID:   sp.Slug,
								Kind:      "spec/" + string(sp.Status),
								Title:     sp.Title,
								SHA:       sp.CurrentSHA256,
								Revision:  sp.Revision,
								Body:      sp.BodyText,
								ProjectID: sp.ProjectID,
								RepoName:  sp.RepoName,
								WebURL:    sp.WebURL,
							})
						}
					}
				}
			})
			wg.Wait()
			items = append(items, propItems...)
			items = append(items, specItems...)
		}
		return snapshotMsg{brief: brief, reviewItems: items, unresolvedMarkers: markers, unlockNote: note}
	}
}

func (m *Model) startFeatureCmd(slug, why string) tea.Cmd {
	workDir := m.workDir
	parentDir := m.cfg.WorktreeParentDir
	cl := m.cfg.Client
	return func() tea.Msg {
		res, err := ctxclient.StartFeature(context.Background(), cl, ctxclient.StartFeatureOptions{
			Repo:      workDir,
			Name:      slug,
			Why:       why,
			BaseRef:   "HEAD",
			ParentDir: parentDir,
		})
		if err != nil {
			return actionDoneMsg{notice: err.Error(), isErr: true, goToMenu: true}
		}
		return actionDoneMsg{startRes: res}
	}
}

func inspectAuditSpoolReadOnly(stateDir string) ([]harness.PendingActionMarker, *harness.UnlockNote) {
	spoolRoot := filepath.Join(strings.TrimSpace(stateDir), "audit_spool")
	info, err := os.Stat(spoolRoot)
	if err != nil || !info.IsDir() {
		return nil, nil
	}
	markersDir := filepath.Join(spoolRoot, "markers")
	entries, err := os.ReadDir(markersDir)
	if err != nil {
		return nil, nil
	}
	var markers []harness.PendingActionMarker
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		raw, rErr := os.ReadFile(filepath.Join(markersDir, entry.Name()))
		if rErr != nil {
			continue
		}
		var mk harness.PendingActionMarker
		if err := json.Unmarshal(raw, &mk); err != nil {
			continue
		}
		if strings.TrimSpace(mk.ActionID) == "" {
			mk.ActionID = strings.TrimSuffix(entry.Name(), ".json")
		}
		markers = append(markers, mk)
	}
	sort.Slice(markers, func(i, j int) bool {
		if !markers[i].CreatedAt.Equal(markers[j].CreatedAt) {
			return markers[i].CreatedAt.Before(markers[j].CreatedAt)
		}
		return markers[i].ActionID < markers[j].ActionID
	})
	if len(markers) == 0 {
		return nil, nil
	}
	rawNote, err := os.ReadFile(filepath.Join(spoolRoot, "unlock_note.json"))
	if err != nil {
		return markers, nil
	}
	var note harness.UnlockNote
	if err := json.Unmarshal(rawNote, &note); err != nil || strings.TrimSpace(note.Explanation) == "" {
		return markers, nil
	}
	if len(note.MarkerIDs) > 0 {
		active := make(map[string]bool, len(markers))
		for _, m := range markers {
			active[m.ActionID] = true
		}
		matched := false
		for _, id := range note.MarkerIDs {
			if active[id] {
				matched = true
				break
			}
		}
		if !matched {
			return markers, nil
		}
	}
	return markers, &note
}

func (m *Model) doctorCmd() tea.Cmd {
	workDir := m.workDir
	baseURL := strings.TrimSpace(m.cfg.ControlPlaneURL)
	if baseURL == "" && m.cfg.Client != nil {
		baseURL = strings.TrimSpace(m.cfg.Client.BaseURL)
	}
	sockPath := m.effectiveSockPath()
	stateDir := m.effectiveStateDir()
	explicitToken := strings.TrimSpace(m.cfg.ExplicitToken)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		rep := ctxclient.RunDoctor(ctx, ctxclient.DoctorOptions{
			Dir:           workDir,
			BaseURL:       baseURL,
			ExplicitToken: explicitToken,
			ExecutorKind:  contracts.ExecutorHuman,
			SockPath:      sockPath,
			StateDir:      stateDir,
		})
		var details []string
		if rep.TokenSource != "" {
			details = append(details, "источник токена: "+rep.TokenSource)
		}
		var failCount, warnCount int
		for _, ch := range rep.Checks {
			tag := "OK  "
			switch ch.Status {
			case ctxclient.DoctorStatusWarn:
				tag = "WARN"
				warnCount++
			case ctxclient.DoctorStatusFail:
				tag = "FAIL"
				failCount++
			}
			line := fmt.Sprintf("[%s] %s: %s", tag, ch.Name, ch.Summary)
			if strings.TrimSpace(ch.Hint) != "" {
				line += " (" + ch.Hint + ")"
			}
			details = append(details, line)
		}
		if failCount > 0 {
			return actionDoneMsg{
				notice:  fmt.Sprintf("Диагностика среды: ошибок %d, предупреждений %d.", failCount, warnCount),
				detail:  details,
				isErr:   true,
				refresh: true,
			}
		}
		if warnCount > 0 {
			return actionDoneMsg{
				notice:  fmt.Sprintf("Диагностика среды: OK (предупреждений: %d).", warnCount),
				detail:  details,
				refresh: true,
			}
		}
		return actionDoneMsg{
			notice:  "Диагностика среды: все проверки пройдены.",
			detail:  details,
			refresh: true,
		}
	}
}

func (m *Model) syncCmd() tea.Cmd {
	workDir := m.workDir
	cl := m.cfg.Client
	return func() tea.Msg {
		if cl == nil {
			return actionDoneMsg{notice: "control-plane не настроен.", isErr: true}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if _, err := cl.SyncSources(ctx, ctxclient.SyncSourcesRequest{}); err != nil {
			return actionDoneMsg{notice: fmt.Sprintf("Ошибка sync control-plane: %v", err), isErr: true}
		}
		if _, err := ctxclient.SyncWorktreeContext(ctx, cl, workDir, ""); err != nil {
			return actionDoneMsg{notice: fmt.Sprintf("control-plane поставлен в очередь, но .ctx/ не обновлен: %v", err), refresh: true}
		}
		return actionDoneMsg{notice: "Синхронизация control-plane запущена, локальный .ctx/ обновлен.", refresh: true}
	}
}

func (m *Model) approveItemCmd(item reviewItem) tea.Cmd {
	cl := m.cfg.Client
	itemURL := m.canonicalReviewURL(item)
	return func() tea.Msg {
		if cl == nil {
			return actionDoneMsg{notice: "control-plane не настроен.", isErr: true, goToMenu: true}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if item.IsSpec {
			sp, err := cl.GetSpec(ctx, item.ID)
			if err != nil {
				return actionDoneMsg{notice: err.Error(), isErr: true}
			}
			approved, err := cl.ApproveSpec(ctx, sp.Slug, sp.CurrentSHA256, sp.Revision)
			if err != nil {
				return actionDoneMsg{notice: err.Error(), isErr: true}
			}
			return actionDoneMsg{
				notice:          fmt.Sprintf("Утверждена спецификация %s (rev=%d).", approved.Slug, approved.Revision),
				detail:          []string{"URL: " + itemURL},
				refresh:         true,
				handledReviewID: approved.Slug,
			}
		}
		approved, err := cl.ApproveProposal(ctx, item.ID, item.SHA)
		if err != nil {
			return actionDoneMsg{notice: err.Error(), isErr: true}
		}
		return actionDoneMsg{
			notice:          fmt.Sprintf("Утверждено предложение %s (%s).", shortID(approved.ID), approved.Title),
			detail:          []string{"URL: " + itemURL},
			refresh:         true,
			handledReviewID: approved.ID,
		}
	}
}

func (m *Model) rejectProposalCmd(item reviewItem) tea.Cmd {
	cl := m.cfg.Client
	itemURL := m.canonicalReviewURL(item)
	return func() tea.Msg {
		if cl == nil {
			return actionDoneMsg{notice: "control-plane не настроен.", isErr: true, goToMenu: true}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		rejected, err := cl.RejectProposal(ctx, item.ID, item.SHA, "")
		if err != nil {
			return actionDoneMsg{notice: err.Error(), isErr: true}
		}
		return actionDoneMsg{
			notice:          fmt.Sprintf("Отклонено предложение %s (%s).", shortID(rejected.ID), rejected.Title),
			detail:          []string{"URL: " + itemURL},
			refresh:         true,
			handledReviewID: rejected.ID,
		}
	}
}

func (m *Model) initRepoCmd() tea.Cmd {
	workDir := m.workDir
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		res, err := ctxclient.InitRepoHooks(ctx, ctxclient.InitRepoOptions{RepoDir: workDir})
		if err != nil {
			return actionDoneMsg{
				notice: fmt.Sprintf("Ошибка инициализации репозитория: %v", err),
				isErr:  true,
			}
		}
		var details []string
		if res != nil {
			if res.AgyHooksPath != "" {
				details = append(details, "agy: "+res.AgyHooksPath)
			}
			if res.CodexHooksPath != "" {
				details = append(details, "codex: "+res.CodexHooksPath)
			}
		}
		return actionDoneMsg{
			notice:  "Репозиторий инициализирован (хуки .agents/.codex созданы).",
			detail:  details,
			refresh: true,
		}
	}
}

func (m *Model) discoverRepoCmd() tea.Cmd {
	workDir := m.workDir
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		rep, err := openspec.DiscoverRepository(ctx, workDir)
		if err != nil {
			return actionDoneMsg{
				notice: fmt.Sprintf("Ошибка Brownfield Discovery: %v", err),
				isErr:  true,
			}
		}
		var details []string
		if len(rep.Languages) > 0 {
			langs := make([]string, 0, min(4, len(rep.Languages)))
			for i := 0; i < len(rep.Languages) && i < 4; i++ {
				langs = append(langs, fmt.Sprintf("%s (%d)", rep.Languages[i].Language, rep.Languages[i].Files))
			}
			details = append(details, "Языки: "+strings.Join(langs, ", "))
		}
		if len(rep.Modules) > 0 {
			details = append(details, fmt.Sprintf("Модулей: %d, тестовых файлов: %d", len(rep.Modules), rep.Tests.TestFiles))
		} else if rep.Tests.TestFiles > 0 {
			details = append(details, fmt.Sprintf("Тестовых файлов: %d", rep.Tests.TestFiles))
		}
		if len(rep.State.MissingArtifacts) > 0 {
			details = append(details, "Не хватает артефактов: "+strings.Join(rep.State.MissingArtifacts, ", "))
			details = append(details, "Подсказка: запустите агента на step-00-brownfield-discover.md")
		}
		return actionDoneMsg{
			notice:  fmt.Sprintf("Brownfield Discovery: статус %s.", rep.State.Status),
			detail:  details,
			refresh: true,
		}
	}
}
