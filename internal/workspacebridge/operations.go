package workspacebridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type snapshot struct {
	Head, PlanSHA, SpecSHA, SpecID, SpecSlug string
	Clean, Drifted                           bool
}

func (s snapshot) matches(other snapshot) bool { return s == other }
func (s snapshot) eligible() bool {
	return s.Head != "" && s.PlanSHA != "" && s.SpecSHA != "" && s.Clean && !s.Drifted
}

type verification struct {
	Status   string                  `json:"status"`
	Results  []contracts.CheckResult `json:"results"`
	Snapshot snapshot                `json:"-"`
}

type admissionSummary struct {
	Passed  bool      `json:"passed"`
	Created time.Time `json:"created_at"`
}

func taskSnapshot(task ctxclient.WorkspaceTaskItem, head string, clean bool) (snapshot, *contracts.ChecksPlan, error) {
	snap := snapshot{Head: head, Clean: clean}
	if binding, err := ctxclient.LoadSessionBinding(task.WorkDir); err == nil && binding.SpecApproved && binding.SpecSlug != "" &&
		(binding.SpecSlug == task.ChangeName || (task.RepoRole == ctxclient.RepoRoleCode && task.ChangeName == "")) {
		snap.SpecSHA, snap.SpecID, snap.SpecSlug, snap.Drifted = binding.SpecSHA256, binding.SpecID, binding.SpecSlug, binding.SpecDrifted
		if binding.SpecID == "" && task.ChangeName != "" {
			actual, ok := ctxclient.LocalOpenSpecSHA256(task.WorkDir, task.ChangeName)
			snap.Drifted = snap.Drifted || !ok || actual != snap.SpecSHA
		} else {
			body, err := readFile(task.WorkDir, ".ctx/spec.md", 8<<20)
			if errors.Is(err, os.ErrNotExist) {
				body, err = readFile(task.WorkDir, ".context/spec.md", 8<<20)
			}
			snap.Drifted = snap.Drifted || err != nil || store.HashBytes(body) != snap.SpecSHA
		}
	}
	brief, err := readFile(task.WorkDir, ".ctx/brief.md", maxDisplayBytes)
	if errors.Is(err, os.ErrNotExist) {
		brief, _ = readFile(task.WorkDir, ".context/brief.md", maxDisplayBytes)
	}
	snap.Drifted = snap.Drifted || strings.Contains(string(brief), "SPEC DRIFT DETECTED")

	raw, err := readFile(task.WorkDir, ".harness/checks.json", 512<<10)
	if errors.Is(err, os.ErrNotExist) {
		return snap, nil, nil
	}
	if err != nil {
		return snap, nil, errors.New("Не удалось прочитать .harness/checks.json.")
	}
	var plan contracts.ChecksPlan
	if json.Unmarshal(raw, &plan) != nil || len(plan.Steps) == 0 {
		return snap, nil, errors.New("Определите хотя бы один корректный шаг в .harness/checks.json.")
	}
	for i, step := range plan.Steps {
		if strings.TrimSpace(step.Name) == "" || len(step.Command) == 0 || strings.TrimSpace(step.Command[0]) == "" {
			return snap, nil, fmt.Errorf("Для шага проверки %d требуются название и команда.", i+1)
		}
	}
	snap.PlanSHA = store.HashBytes(raw)
	return snap, &plan, nil
}

func currentSnapshot(ctx context.Context, task ctxclient.WorkspaceTaskItem) (snapshot, *contracts.ChecksPlan, error) {
	git, err := harness.InspectGit(ctx, task.WorkDir)
	if err != nil {
		return snapshot{}, nil, err
	}
	return taskSnapshot(task, git.HeadSHA, !git.HasChanges)
}

func (c *connection) startChecks(req request, task ctxclient.WorkspaceTaskItem, idx *int) {
	s := c.server
	c.start(req, task.ID, task.WorkDir, 5*time.Minute, func(ctx context.Context, emit func(string, any)) outcome {
		before, plan, err := currentSnapshot(ctx, task)
		if err != nil {
			return s.failed(err)
		}
		if plan == nil {
			return s.failed(errors.New("В этом рабочем дереве не найден .harness/checks.json."))
		}
		if idx != nil {
			if *idx < 0 || *idx >= len(plan.Steps) {
				return s.failed(errors.New("Выбранная проверка больше недоступна."))
			}
			plan.Steps = []contracts.CheckStep{plan.Steps[*idx]}
		}
		results, passed := harness.RunChecks(ctx, task.WorkDir, plan)
		if ctx.Err() != nil {
			return s.failed(ctx.Err())
		}
		for i := range results {
			results[i].Output = s.clean(results[i].Output)
		}
		after, _, err := currentSnapshot(ctx, task)
		result := verification{Status: "failed", Results: results, Snapshot: before}
		switch {
		case err != nil || !before.matches(after):
			result.Status = "stale"
		case idx != nil:
			if passed {
				result.Status = "step_passed"
			} else {
				result.Status = "step_failed"
			}
		case passed && len(results) == len(plan.Steps) && before.eligible():
			result.Status = "passed"
		case passed:
			result.Status = "worktree_passed"
		}

		s.mu.Lock()
		s.checks[task.ID] = result
		s.mu.Unlock()
		emit("checks", result)
		return outcome{Status: "ok"}
	})
}

func (s *Server) existingAdmission(workDir string, snap snapshot) *admissionSummary {
	if !snap.eligible() {
		return nil
	}
	raw, err := readFile(workDir, ".ctx/admission.json", 512<<10)
	if errors.Is(err, os.ErrNotExist) {
		raw, err = readFile(workDir, ".context/admission.json", 512<<10)
	}
	if err != nil {
		return nil
	}
	var adm contracts.Admission
	if json.Unmarshal(raw, &adm) != nil || adm.CommitSHA != snap.Head || adm.SpecSHA256 != snap.SpecSHA || adm.SpecID != snap.SpecID {
		return nil
	}
	return &admissionSummary{Passed: adm.ChecksPassed, Created: adm.CreatedAt}
}

func (c *connection) startAgent(req request, task ctxclient.WorkspaceTaskItem, args taskArgs) {
	s := c.server
	agent := args.Agent
	if agent == "" {
		agent = s.cfg.Agent
	}
	prompt := strings.TrimSpace(args.Prompt)
	if !ctxclient.IsValidAgent(agent) || prompt == "" {
		c.fail(req, "invalid_prompt", "Выберите агента и введите сообщение.")
		return
	}
	if task.ChangeName != "" {
		prompt = fmt.Sprintf("Активная задача OpenSpec: %s. Используйте openspec/changes/%s/ для этой задачи.\n\n%s", task.ChangeName, task.ChangeName, prompt)
	}
	if len(s.scanner.DetectSecrets(prompt)) != 0 {
		c.fail(req, "secret_detected", "Сообщение заблокировано: удалите секреты перед отправкой.")
		return
	}

	c.start(req, task.ID, task.WorkDir, 40*time.Minute, func(ctx context.Context, emit func(string, any)) outcome {
		if task.ChangeDir != "" {
			if id, e := ctxclient.SharedTaskID(task.ChangeDir, false); e == nil {
				if s.client != nil {
					syncCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
					_, syncErr := s.refreshPins(syncCtx, task, id)
					cancel()
					if syncErr != nil {
						emit("notice", map[string]string{"text": "Обновить закрепления не удалось."})
					} else {
						prompt = "Закрепленные материалы задачи: " + pinSnapshot(id) + "\n" + prompt
					}
				} else if _, e := readFile(task.WorkDir, pinSnapshot(id), 1); e == nil {
					prompt = "Локальная копия материалов задачи: " + pinSnapshot(id) + "\n" + prompt
				}
			}
		}
		conversation := conversationID(task, agent)
		stream, err := s.cfg.startAgent(ctx, ctxclient.AgentTurnOptions{
			WorkDir: task.WorkDir, Agent: agent, Prompt: prompt, ConversationID: conversation,
			SockPath: s.cfg.SocketPath, ControlPlaneURL: s.cfg.ControlPlaneURL, Token: s.cfg.Token,
			HarnessDBin: s.cfg.HarnessDBin, HookBin: s.cfg.HookBin, NoAutoStart: s.cfg.NoAutoDaemon,
			SkipConversationPersistence: true,
			ControlPlaneOnly:            true,
		})
		if err != nil {
			return s.failed(err)
		}
		result := outcome{Status: "unknown", Message: "Поток агента закрылся до передачи результата."}
		for entry := range stream.Events {
			if id := entry.ConversationID; id != "" && id != conversation {
				if err := saveConversationID(task, agent, id); err != nil {
					emit("notice", map[string]string{"text": "Не удалось сохранить идентификатор диалога."})
				}
				conversation = id
			}
			switch entry.Kind {
			case ctxclient.AgentEventAssistantDelta:
				emit("assistant", map[string]string{"text": s.clean(entry.Text)})
			case ctxclient.AgentEventToolStart, ctxclient.AgentEventToolEnd:
				emit("tool", map[string]any{
					"id": s.clean(entry.ToolID), "name": s.clean(entry.ToolName), "status": s.clean(entry.ToolStatus),
					"state": string(entry.Kind), "output": s.clean(entry.ToolOutput), "failed": entry.ToolFailed,
				})
			case ctxclient.AgentEventError:
				if entry.Err != nil {
					emit("notice", map[string]string{"text": s.clean(entry.Err.Error())})
				}
			case ctxclient.AgentEventDone:
				if entry.Err != nil {
					result = s.failed(entry.Err)
				} else {
					result = outcome{Status: "ok"}
				}
			}
		}
		return result
	})
}

const conversationDir = ".ctx/opentui-conversations"

func conversationPath(task ctxclient.WorkspaceTaskItem, agent string) string {
	name := store.HashBytes([]byte(task.ID + "\x00" + agent))
	return filepath.Join(conversationDir, name)
}

func conversationID(task ctxclient.WorkspaceTaskItem, agent string) string {
	raw, err := readFile(task.WorkDir, conversationPath(task, agent), 4096)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func saveConversationID(task ctxclient.WorkspaceTaskItem, agent, id string) error {
	if err := harness.EnsureGitExclude(task.WorkDir, harness.StateDirName+"/"); err != nil {
		return err
	}
	root, err := os.OpenRoot(task.WorkDir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(conversationDir, 0o700); err != nil {
		return err
	}
	path := conversationPath(task, agent)
	tempPath := path + "." + uuid.NewString() + ".tmp"
	file, err := root.OpenFile(tempPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(tempPath)
	_, err = file.WriteString(id + "\n")
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return root.Rename(tempPath, path)
}
