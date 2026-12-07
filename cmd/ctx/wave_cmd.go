package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

// WaveCmd объединяет команды планирования и оркестрации параллельных волн (`ctx wave ...`).
type WaveCmd struct {
	Plan   WavePlanCmd   `cmd:"" help:"Показать DAG активных волн OpenSpec, готовность, циклы и пересечения owned_paths"`
	Status WaveStatusCmd `cmd:"" help:"Показать статус волн, связанных worktree, прогресс tasks.md и конфликты merge-tree"`
	Up     WaveUpCmd     `cmd:"" help:"Запустить от 1 до 4 независимых параллельных волн (worktree feat/<slug>)"`
	Merge  WaveMergeCmd  `cmd:"" help:"Последовательно слить готовые волны в main через FinishChange и sdd-merge.lock"`
}

// AgentWaveCmd предоставляет агентам строго read-only поднабор команд волн (`ctx agent wave plan|status`).
type AgentWaveCmd struct {
	Plan   WavePlanCmd   `cmd:"" help:"Показать read-only DAG активных волн OpenSpec и пересечения owned_paths"`
	Status WaveStatusCmd `cmd:"" help:"Показать read-only статус волн, worktree и конфликтов merge-tree"`
}

type WavePlanCmd struct {
	Dir  string `default:"." help:"Каталог репозитория или worktree"`
	JSON bool   `name:"json" help:"Вывести план волн в формате JSON"`
}

func (c *WavePlanCmd) Run(cli *CLI) error {
	plan, err := ctxclient.BuildWavePlan(context.Background(), c.Dir)
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(plan, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	if len(plan.Waves) == 0 && len(plan.Cycles) == 0 && len(plan.PathOverlaps) == 0 {
		fmt.Fprintln(cli.stdout(), "Активных изменений OpenSpec для планирования волн нет.")
		return nil
	}
	fmt.Fprintf(cli.stdout(), "План волн (%d):\n", len(plan.Waves))
	for _, w := range plan.Waves {
		state := "ready"
		if w.ParseError != "" {
			state = "frontmatter_error=" + w.ParseError
		} else if len(w.BlockedBy) > 0 {
			state = "blocked_by=" + strings.Join(w.BlockedBy, ",")
		} else if len(w.MissingDependencies) > 0 {
			state = "missing_deps=" + strings.Join(w.MissingDependencies, ",")
		}
		waveTag := ""
		if w.Wave > 0 {
			waveTag = fmt.Sprintf("wave=%d, ", w.Wave)
		}
		owned := ""
		if len(w.OwnedPaths) > 0 {
			owned = " | owned=" + strings.Join(w.OwnedPaths, ",")
		}
		fmt.Fprintf(cli.stdout(), "  - %s [%s%s]%s\n", w.Change, waveTag, state, owned)
	}
	for _, ov := range plan.PathOverlaps {
		fmt.Fprintf(cli.stdout(), "  ! ПЕРЕСЕЧЕНИЕ owned_paths: %s (%s) <-> %s (%s)\n", ov.ChangeA, ov.PathA, ov.ChangeB, ov.PathB)
	}
	for _, cyc := range plan.Cycles {
		fmt.Fprintf(cli.stdout(), "  ! ЦИКЛ depends_on: %s\n", strings.Join(cyc, " -> "))
	}
	return nil
}

type WaveStatusCmd struct {
	Dir  string `default:"." help:"Каталог репозитория или worktree"`
	JSON bool   `name:"json" help:"Вывести статус волн в формате JSON"`
}

func (c *WaveStatusCmd) Run(cli *CLI) error {
	report, err := ctxclient.BuildWaveStatus(context.Background(), c.Dir)
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	if len(report.Waves) == 0 && len(report.Cycles) == 0 && len(report.PathOverlaps) == 0 {
		fmt.Fprintln(cli.stdout(), "Активных волн и связанных worktree нет.")
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Статус волн (%d, repo=%s):\n", len(report.Waves), report.RepoRoot)
	for _, w := range report.Waves {
		var parts []string
		if w.Wave > 0 {
			parts = append(parts, fmt.Sprintf("wave=%d", w.Wave))
		}
		if w.HasWorktree {
			parts = append(parts, "branch="+w.Branch, "phase="+w.Phase)
			if w.ParseError != "" {
				parts = append(parts, "frontmatter_error="+w.ParseError)
			}
			if w.TotalTasks > 0 {
				parts = append(parts, fmt.Sprintf("tasks=%d/%d", w.DoneTasks, w.TotalTasks))
			}
			if w.DirtyCount > 0 {
				parts = append(parts, fmt.Sprintf("dirty=%d", w.DirtyCount))
			}
			if w.BehindMain > 0 {
				parts = append(parts, fmt.Sprintf("behind_main=%d", w.BehindMain))
			}
			if w.HasReviewSnapshot {
				parts = append(parts, "snapshot="+w.ReviewSnapshotShort)
			}
		} else {
			if w.ParseError != "" {
				parts = append(parts, "frontmatter_error="+w.ParseError, "no-worktree")
			} else if w.Ready {
				parts = append(parts, "ready", "no-worktree")
			} else if len(w.BlockedBy) > 0 {
				parts = append(parts, "blocked_by="+strings.Join(w.BlockedBy, ","))
			} else if len(w.MissingDependencies) > 0 {
				parts = append(parts, "missing_deps="+strings.Join(w.MissingDependencies, ","))
			} else {
				parts = append(parts, "not-ready", "no-worktree")
			}
		}
		if len(w.Conflicts) > 0 {
			var cfList []string
			for _, cf := range w.Conflicts {
				if len(cf.Files) > 0 {
					cfList = append(cfList, cf.TargetBranch+": "+strings.Join(cf.Files, ", "))
				} else {
					cfList = append(cfList, cf.TargetBranch)
				}
			}
			parts = append(parts, "КОНФЛИКТ("+strings.Join(cfList, "; ")+")")
		}
		line := fmt.Sprintf("  - %s [%s]", w.Change, strings.Join(parts, ", "))
		if w.WorktreePath != "" {
			line += " " + w.WorktreePath
		}
		fmt.Fprintln(cli.stdout(), line)
	}
	for _, ov := range report.PathOverlaps {
		fmt.Fprintf(cli.stdout(), "  ! ПЕРЕСЕЧЕНИЕ owned_paths: %s (%s) <-> %s (%s)\n", ov.ChangeA, ov.PathA, ov.ChangeB, ov.PathB)
	}
	for _, cyc := range report.Cycles {
		fmt.Fprintf(cli.stdout(), "  ! ЦИКЛ depends_on: %s\n", strings.Join(cyc, " -> "))
	}
	return nil
}

type WaveUpCmd struct {
	Slugs   []string `arg:"" help:"Список slug волн для параллельного запуска (от 1 до 4)"`
	Repo    string   `default:"." help:"Путь к git-репозиторию"`
	BaseRef string   `name:"base" default:"HEAD" help:"Базовый коммит или ветка"`
	Why     string   `help:"Краткое описание задачи для новых каркасов OpenSpec"`
	Dir     string   `help:"Родительский каталог для связанных worktree"`
	Actor   string   `env:"SDD_ACTOR_ID" default:"dev"`
	Reuse   bool     `help:"Переиспользовать уже существующие worktree вместо ошибки"`
	JSON    bool     `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *WaveUpCmd) Run(cli *CLI) error {
	cfg, _ := cli.resolvedConfig("", c.Dir)
	res, err := ctxclient.StartWaveBatch(context.Background(), cli.clientForDir(c.Repo), ctxclient.WaveUpOptions{
		Repo:          c.Repo,
		Slugs:         c.Slugs,
		BaseRef:       c.BaseRef,
		ParentDir:     cfg.WorktreeParentDir,
		Why:           c.Why,
		Actor:         c.Actor,
		ReuseExisting: c.Reuse,
	})
	if err != nil {
		if c.JSON {
			type partialWaveUpJSON struct {
				*ctxclient.WaveUpResult
				Error string `json:"error"`
			}
			partial := res
			if partial == nil {
				partial = &ctxclient.WaveUpResult{}
			}
			if raw, mErr := json.MarshalIndent(partialWaveUpJSON{
				WaveUpResult: partial,
				Error:        err.Error(),
			}, "", "  "); mErr == nil {
				fmt.Fprintln(cli.stdout(), string(raw))
			}
		} else if res != nil && len(res.Waves) > 0 {
			fmt.Fprintf(cli.stderr(), "До ошибки подготовлено волн: %d:\n", len(res.Waves))
			for _, w := range res.Waves {
				tag := "created"
				if w.Reused {
					tag = "reused"
				}
				fmt.Fprintf(cli.stderr(), "  - %s [%s, %s] %s\n", w.Slug, tag, w.Branch, w.WorktreeDir)
			}
		}
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Запущено волн: %d\n", len(res.Waves))
	for _, w := range res.Waves {
		tag := "created"
		if w.Reused {
			tag = "reused"
		}
		fmt.Fprintf(cli.stdout(), "  - %s [%s, %s] %s\n", w.Slug, tag, w.Branch, w.WorktreeDir)
	}
	return nil
}

type WaveMergeCmd struct {
	Slugs        []string `arg:"" help:"Список slug волн для последовательного слияния в main"`
	Repo         string   `default:"." help:"Путь к git-репозиторию"`
	CommitPrefix string   `name:"commit-prefix" help:"Префикс сообщения коммита при автокоммите проверенных изменений (например feat)"`
	Snapshot     string   `help:"Ожидаемый SHA-256 снимка ревью (только при слиянии одной волны)"`
	Cleanup      bool     `help:"Удалить чистый связанный worktree и ветку после слияния"`
	NoSync       bool     `name:"no-sync" help:"Не запускать синхронизацию control-plane после слияния"`
	JSON         bool     `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *WaveMergeCmd) Run(cli *CLI) error {
	res, err := ctxclient.MergeWaveBatch(context.Background(), cli.clientForDir(c.Repo), ctxclient.WaveMergeOptions{
		Repo:         c.Repo,
		Slugs:        c.Slugs,
		CommitPrefix: c.CommitPrefix,
		SnapshotSHA:  c.Snapshot,
		Cleanup:      c.Cleanup,
		NoSync:       c.NoSync,
	})
	if err != nil {
		if c.JSON {
			type partialWaveMergeJSON struct {
				*ctxclient.WaveMergeResult
				Error string `json:"error"`
			}
			partial := res
			if partial == nil {
				partial = &ctxclient.WaveMergeResult{}
			}
			if raw, mErr := json.MarshalIndent(partialWaveMergeJSON{
				WaveMergeResult: partial,
				Error:           err.Error(),
			}, "", "  "); mErr == nil {
				fmt.Fprintln(cli.stdout(), string(raw))
			}
		} else if res != nil && res.MergedCount > 0 {
			fmt.Fprintf(cli.stderr(), "До ошибки успешно слито волн: %d (остановка на %q).\n", res.MergedCount, res.FailedSlug)
		}
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Последовательно слито волн: %d\n", res.MergedCount)
	for _, w := range res.Waves {
		status := "merged"
		if w.AlreadyMerged {
			status = "already_merged"
		}
		line := fmt.Sprintf("  - %s [%s, branch=%s", w.Slug, status, w.Branch)
		if w.CommitSHA != "" {
			line += ", commit=" + shortHex(w.CommitSHA)
		}
		if w.CleanedUp {
			line += ", cleaned"
		}
		line += "]"
		fmt.Fprintln(cli.stdout(), line)
	}
	return nil
}
