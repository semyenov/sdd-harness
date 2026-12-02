package tui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func (a *App) confirm(title, target, verb string, submit func() tea.Cmd) tea.Cmd {
	return a.showForm(title, &form{
		confirm: verb, preview: func([]string) string { return target },
		submit: func([]string) tea.Cmd { return submit() },
	})
}

func (a *App) repoChoices(role string) ([]option, map[string]ctxclient.ManagedRepo) {
	var options []option
	repos := make(map[string]ctxclient.ManagedRepo)
	for _, repo := range a.repos {
		if role == "" || repo.Role == role {
			options = append(options, option{label: repo.Name + " - " + repo.Role, value: repo.Path})
			repos[repo.Path] = repo
		}
	}
	return options, repos
}

func (a *App) preferredRepo() string {
	if s := a.activeTask(); s != nil {
		return s.item.RepoPath
	}
	return a.repoDir
}

func (a *App) newTaskForm() tea.Cmd {
	options, repos := a.repoChoices("")
	if len(options) == 0 {
		a.inform("No managed repository found.")
		return nil
	}
	return a.showForm("New task", &form{
		fields: []field{
			textField("Title", ""), selectField("Repository", options, a.preferredRepo()),
			textField("Ticket key (optional)", ""), multilineField("Summary (optional)"),
		},
		confirm: "Create task",
		preview: func(v []string) string {
			slug := ctxclient.NormalizeSlug(v[0])
			if slug == "" {
				return ""
			}
			repo := repos[v[1]]
			if repo.Role == ctxclient.RepoRoleCode {
				parent := a.cfg.WorktreeParentDir
				if parent == "" {
					parent = filepath.Join(repo.Path, ".worktrees")
				} else if !filepath.IsAbs(parent) {
					parent = filepath.Join(repo.Path, parent)
				}
				return "Branch: feat/" + slug + "\nWorktree: " + filepath.Join(parent, "feat-"+slug)
			}
			return "Change: " + filepath.Join(repo.Path, "openspec", "changes", slug)
		},
		submit: func(v []string) tea.Cmd {
			if strings.TrimSpace(v[0]) == "" {
				a.inform("Enter a task title.")
				return nil
			}
			repo := repos[v[1]]
			opts := ctxclient.CreateRepoTaskOptions{
				Repo: repo, Title: v[0], TaskKey: v[2], Why: v[3],
				ParentDir: a.cfg.WorktreeParentDir, Actor: a.actorID(),
			}
			cl := a.client
			return a.operate(repo.Path, "Create task", 30*time.Second, func(ctx context.Context) (func(*App) tea.Cmd, error) {
				result, err := ctxclient.CreateRepoTask(ctx, cl, opts)
				if err != nil {
					return func(a *App) tea.Cmd { return a.discover(nil) }, err
				}
				target := taskTarget{canonicalPath(result.WorkDir), result.Slug, specView}
				return func(a *App) tea.Cmd { return a.discover(&target) }, nil
			})
		},
	})
}

func (a *App) implementation(s *taskState) tea.Cmd {
	change := s.snapshot.change
	if change == nil {
		a.inform("Create and validate an OpenSpec change first.")
		return nil
	}
	opts := ctxclient.TransitionTaskOptions{
		SourceDir: s.item.WorkDir, ChangeName: change.Name, TargetPhase: contracts.PhaseImplement,
		ParentDir: a.cfg.WorktreeParentDir, Actor: a.actorID(), ValidateFirst: true,
	}
	if s.item.RepoRole == ctxclient.RepoRoleCode {
		return a.transition(s, opts)
	}
	options, repos := a.repoChoices(ctxclient.RepoRoleCode)
	if len(options) == 0 {
		a.inform("Add a managed code repository before transitioning this task.")
		return nil
	}
	return a.showForm("Start implementation", &form{
		fields:  []field{selectField("Code repository", options, s.item.TargetRepoPath)},
		confirm: "Start implementation",
		preview: func(v []string) string {
			return "Source: " + taskHeading(s.item) + "\nDestination: " + repos[v[0]].Path + "\nBranch: feat/" + opts.ChangeName
		},
		submit: func(v []string) tea.Cmd {
			selected := opts
			selected.TargetRepo = repos[v[0]]
			return a.transition(s, selected)
		},
	})
}

func (a *App) transition(s *taskState, opts ctxclient.TransitionTaskOptions) tea.Cmd {
	cl, sourceID := a.client, s.item.ID
	page := a.currentPage()
	return a.operate(opts.SourceDir, "Start implementation", 30*time.Second, func(ctx context.Context) (func(*App) tea.Cmd, error) {
		issues := openspec.ValidateChange(opts.SourceDir, opts.ChangeName)
		if len(issues) > 0 {
			return func(a *App) tea.Cmd {
				if a.currentPage() == page && page != nil {
					a.back()
				}
				a.showIssues(s, issues)
				return a.reload(s)
			}, nil
		}
		result, err := ctxclient.TransitionTaskToImplement(ctx, cl, opts)
		if err != nil {
			return func(a *App) tea.Cmd { return a.reload(s) }, err
		}
		return func(a *App) tea.Cmd {
			if result != nil && len(result.ValidationIssues) > 0 {
				a.showIssues(s, result.ValidationIssues)
				return a.reload(s)
			}
			if a.active == sourceID && a.currentPage() == nil && result != nil {
				target := taskTarget{canonicalPath(result.WorktreeDir), result.ChangeName, chatView}
				return a.discover(&target)
			}
			return tea.Batch(a.discover(nil), a.reload(s))
		}, nil
	})
}

func (a *App) scaffoldForm(s *taskState) tea.Cmd {
	dir := s.item.WorkDir
	return a.showForm("Scaffold OpenSpec change", &form{
		fields:  []field{textField("Slug", ""), textField("Capability", ""), textField("Title", ""), multilineField("Summary")},
		confirm: "Scaffold change",
		submit: func(v []string) tea.Cmd {
			return a.operate(dir, "Scaffold OpenSpec change", 10*time.Second, func(context.Context) (func(*App) tea.Cmd, error) {
				_, err := ctxclient.ScaffoldOpenSpecChange(dir, v[0], v[1], v[2], v[3])
				if err != nil {
					return func(a *App) tea.Cmd { return a.reload(s) }, err
				}
				target := taskTarget{dir, ctxclient.NormalizeSlug(v[0]), specView}
				return func(a *App) tea.Cmd { return a.discover(&target) }, nil
			})
		},
	})
}

func (a *App) phaseForm(s *taskState) tea.Cmd {
	dir, phase := s.item.WorkDir, s.item.Phase
	if s.snapshot.session != nil {
		phase = s.snapshot.session.Phase
	}
	return a.showForm("Switch phase", &form{
		fields:  []field{selectField("Phase", choices("spec", "implement", "review"), string(phase))},
		preview: func([]string) string { return "Worktree: " + dir },
		confirm: "Switch phase",
		submit: func(v []string) tea.Cmd {
			if v[0] == "implement" {
				a.back()
				return a.implementation(s)
			}
			return a.operate(dir, "Switch phase", 20*time.Second, func(context.Context) (func(*App) tea.Cmd, error) {
				_, err := ctxclient.UpdateWorktreePhase(dir, contracts.SDDPhase(v[0]))
				return func(a *App) tea.Cmd { return a.reload(s) }, err
			})
		},
	})
}

func (a *App) prepareForm() tea.Cmd {
	options, _ := a.repoChoices(ctxclient.RepoRoleCode)
	if len(options) == 0 {
		a.inform("Add a managed code repository first.")
		return nil
	}
	return a.showForm("Prepare worktree", &form{
		fields: []field{
			selectField("Repository", options, a.preferredRepo()), textField("Branch", ""), textField("Base", "HEAD"),
			selectField("Phase", choices("spec", "implement", "review"), "spec"),
			textField("Pinned spec slug (optional)", ""), textField("Worktree parent (optional)", a.cfg.WorktreeParentDir),
		},
		confirm: "Prepare worktree",
		submit: func(v []string) tea.Cmd {
			opts := ctxclient.PrepareWorktreeOptions{
				Repo: v[0], Branch: v[1], BaseRef: v[2], Phase: contracts.SDDPhase(v[3]),
				SpecSlug: v[4], Dir: v[5], Actor: a.actorID(),
			}
			cl := a.client
			return a.operate(opts.Repo, "Prepare worktree", 35*time.Second, func(ctx context.Context) (func(*App) tea.Cmd, error) {
				result, err := ctxclient.PrepareWorktree(ctx, cl, opts)
				if err != nil {
					return func(a *App) tea.Cmd { return a.discover(nil) }, err
				}
				return func(a *App) tea.Cmd {
					a.pages = nil
					return a.discover(&taskTarget{path: canonicalPath(result.TargetDir), view: specView})
				}, nil
			})
		},
	})
}

func (a *App) removeForm(item ctxclient.WorkspaceTaskItem) tea.Cmd {
	if item.IsMain {
		a.inform("Select a linked worktree. The main worktree is protected.")
		return nil
	}
	if a.runningAgent(item.WorkDir) {
		a.inform("Stop the agent turn before removing this worktree.")
		return nil
	}
	origin := a.currentPage()
	return a.operate("inspect:"+item.WorkDir, "Inspect worktree", 8*time.Second, func(ctx context.Context) (func(*App) tea.Cmd, error) {
		files, err := ctxclient.GitStatus(ctx, item.WorkDir)
		if err != nil {
			return nil, err
		}
		return func(a *App) tea.Cmd {
			if a.currentPage() == origin {
				return a.confirmRemoval(item, files)
			}
			return nil
		}, nil
	})
}

func (a *App) confirmRemoval(item ctxclient.WorkspaceTaskItem, files []ctxclient.GitFileStatus) tea.Cmd {
	lines := []string{"Worktree: " + item.WorkDir}
	if len(files) > 0 {
		lines = append(lines, fmt.Sprintf("%d uncommitted file(s) will be removed.", len(files)))
		for _, file := range files {
			lines = append(lines, file.Code+" "+file.Path)
		}
	}
	preview := strings.Join(lines, "\n")
	return a.confirm("Remove worktree", preview, "Remove worktree", func() tea.Cmd {
		return a.operate(item.WorkDir, "Remove worktree", 20*time.Second, func(ctx context.Context) (func(*App) tea.Cmd, error) {
			current, err := ctxclient.GitStatus(ctx, item.WorkDir)
			if err == nil && !slices.Equal(files, current) {
				err = errors.New("worktree changed; reopen the form to review current files")
			}
			if err == nil {
				err = ctxclient.RemoveWorktree(ctx, item.RepoPath, item.WorkDir, len(files) > 0)
			}
			return func(a *App) tea.Cmd {
				if err == nil && a.currentPage() != nil && a.currentPage().doc != nil {
					a.back()
				}
				return a.discover(nil)
			}, err
		})
	})
}

func (a *App) repositoryForm() tea.Cmd {
	return a.showForm("Add managed repository", &form{
		fields: []field{
			textField("Local repository path", ""), textField("Display name (optional)", ""),
			selectField("Role", choices(ctxclient.RepoRoleCode, ctxclient.RepoRoleAnalytics, ctxclient.RepoRoleArchitecture), ""),
		},
		confirm: "Add repository",
		submit: func(v []string) tea.Cmd {
			entry := ctxclient.ManagedRepo{Path: v[0], Name: v[1], Role: v[2]}
			return a.operate("preferences", "Add managed repository", 10*time.Second, func(context.Context) (func(*App) tea.Cmd, error) {
				prefs, err := ctxclient.LoadUserConfig()
				if err != nil {
					return nil, err
				}
				prefs.ManagedRepos, err = ctxclient.UpsertManagedRepo(prefs.ManagedRepos, entry)
				if err == nil {
					err = ctxclient.SaveUserConfig(prefs)
				}
				return func(a *App) tea.Cmd { return a.discover(nil) }, err
			})
		},
	})
}

type checkRun struct {
	results     []contracts.CheckResult
	fingerprint string
	head        string
	branch      string
	passed      bool
	full        bool
}

func (a *App) runChecks(s *taskState, step int) tea.Cmd {
	if s.snapshot.plan == nil || len(s.snapshot.plan.Steps) == 0 {
		a.inform("No checks configured in .harness/checks.json.")
		return nil
	}
	if a.active == s.item.ID {
		a.viewTask(filesView, "view:files")
	}
	item, generation := s.item, s.load
	return a.operate(item.WorkDir, "Run checks", 5*time.Minute, func(ctx context.Context) (func(*App) tea.Cmd, error) {
		initial := readSnapshot(ctx, item)
		if initial.plan == nil || len(initial.plan.Steps) == 0 {
			return func(a *App) tea.Cmd { return a.reload(s) }, errors.New("check plan is unavailable")
		}
		plan := *initial.plan
		if step >= 0 {
			if step >= len(plan.Steps) {
				return func(a *App) tea.Cmd { return a.reload(s) }, errors.New("check plan changed; select a current step")
			}
			plan.Steps = plan.Steps[step : step+1]
		}
		results, passed := harness.RunChecks(ctx, item.WorkDir, &plan)
		final := readSnapshot(ctx, item)
		run := &checkRun{results: results, head: initial.head, branch: initial.branch, passed: passed, full: step < 0}
		if initial.fingerprint == final.fingerprint {
			run.fingerprint = initial.fingerprint
		}
		return func(a *App) tea.Cmd {
			s.checks = run
			var refresh tea.Cmd
			if s.load == generation {
				s.snapshot = final
			} else {
				refresh = a.reload(s)
			}
			s.message = ""
			if run.fingerprint == "" {
				s.message = "Inputs changed during verification. Run checks again."
			}
			if a.active == item.ID && a.currentPage() == nil && s.view == filesView && !a.listOnly {
				for i, result := range results {
					if !result.Passed {
						return tea.Batch(a.focus(fmt.Sprintf("result:%d", i)), refresh)
					}
				}
			}
			return refresh
		}, ctx.Err()
	})
}

func checkLabel(result contracts.CheckResult) string {
	status := "PASS"
	if !result.Passed {
		status = "FAIL"
	}
	return fmt.Sprintf("%s  %s  - exit %d - %dms", status, result.Name, result.ExitCode, result.DurationMS)
}

func (a *App) recordAdmission(s *taskState) tea.Cmd {
	if !a.requireRole(false) {
		return nil
	}
	if !s.validChecks() || !s.checks.full {
		a.inform("Run all checks on the current worktree before recording an admission.")
		return nil
	}
	run, item, cl := *s.checks, s.item, a.client
	admission := contracts.Admission{
		SessionID: "tui", ActorID: a.actorID(), RepoName: item.RepoName, BranchName: run.branch,
		CommitSHA: run.head, ChecksPassed: run.passed, Checks: run.results,
	}
	if sess := s.snapshot.session; sess != nil {
		admission.SessionID, admission.SpecID, admission.SpecSHA256 = sess.SessionID, sess.SpecID, sess.SpecSHA256
	}
	return a.operate(item.WorkDir, "Record admission", 20*time.Second, func(ctx context.Context) (func(*App) tea.Cmd, error) {
		if readSnapshot(ctx, item).fingerprint != run.fingerprint {
			return func(a *App) tea.Cmd { return a.reload(s) }, errors.New("worktree changed; rerun checks")
		}
		_, err := cl.RecordAdmission(ctx, admission)
		return func(a *App) tea.Cmd { return a.refreshSection(admissionsSection) }, err
	})
}
