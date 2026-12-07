package workspacebridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

type taskArgs struct {
	Kind        contracts.ProposalKind   `json:"kind"`
	ProposalID  string                   `json:"proposal_id"`
	Expected    string                   `json:"expected"`
	Query       string                   `json:"query"`
	MaterialID  string                   `json:"material_id"`
	SHA         string                   `json:"sha256"`
	Status      contracts.ProposalStatus `json:"status"`
	TaskID      string                   `json:"task_id"`
	RepoPath    string                   `json:"repo_path"`
	Title       string                   `json:"title"`
	Ticket      string                   `json:"ticket"`
	Why         string                   `json:"why"`
	Path        string                   `json:"path"`
	OperationID string                   `json:"operation_id"`
	Index       *int                     `json:"index"`
	Text        string                   `json:"text"`
	Checked     bool                     `json:"checked"`
	Agent       string                   `json:"agent"`
	Prompt      string                   `json:"prompt"`
}

type taskDetail struct {
	Summary    string                        `json:"summary,omitempty"`
	Change     *ctxclient.OpenSpecChangeInfo `json:"change,omitempty"`
	Files      []ctxclient.GitFileStatus     `json:"files"`
	Branch     string                        `json:"branch"`
	Head       string                        `json:"head"`
	Stage      ctxclient.TaskStage           `json:"stage"`
	Pinned     string                        `json:"pinned_spec_sha,omitempty"`
	PinnedSlug string                        `json:"pinned_spec_slug,omitempty"`
	Drifted    bool                          `json:"drifted"`
	Steps      []string                      `json:"steps"`
	CheckError string                        `json:"check_error,omitempty"`
	Result     *verification                 `json:"verification,omitempty"`
	Admission  *admissionSummary             `json:"admission,omitempty"`
}

const maxDisplayBytes = 96 << 10

func (c *connection) handle(req request) {
	var args taskArgs
	if len(req.Params) > 0 && json.Unmarshal(req.Params, &args) != nil {
		c.fail(req, "invalid_params", "Некорректные параметры запроса.")
		return
	}
	ctx, cancel := context.WithTimeout(c.ctx, 12*time.Second)
	defer cancel()

	switch req.Method {
	case "task.proposals":
		task, ok := c.tasks[args.TaskID]
		if !ok || task.ChangeDir == "" {
			c.fail(req, "task_missing", "Выберите исходную задачу.")
			return
		}
		id, err := ctxclient.SharedTaskID(task.ChangeDir, false)
		if errors.Is(err, os.ErrNotExist) {
			c.success(req, []any{})
			return
		}
		if err != nil || c.server.client == nil {
			c.fail(req, "offline", "Предложения задачи недоступны.")
			return
		}
		proposals, err := c.server.client.ListProposals(ctx, "")
		if err != nil {
			c.fail(req, "team_request_failed", c.server.clean(err.Error()))
			return
		}
		linked := proposals[:0]
		for _, p := range proposals {
			if p.TaskUUID == id {
				linked = append(linked, p)
			}
		}
		c.success(req, linked)
		return
	case "task.automatic":
		task, ok := c.tasks[args.TaskID]
		if !ok {
			c.fail(req, "task_missing", "Выберите задачу.")
			return
		}
		var index harness.MaterialIndex
		raw, err := readFile(task.WorkDir, ".ctx/materials/index.json", 8<<20)
		if errors.Is(err, os.ErrNotExist) {
			raw, err = readFile(task.WorkDir, ".context/materials/index.json", 8<<20)
		}
		if errors.Is(err, os.ErrNotExist) {
			c.success(req, []any{})
			return
		}
		if err != nil || json.Unmarshal(raw, &index) != nil {
			c.fail(req, "context_unavailable", "Подборка недоступна.")
			return
		}
		if (task.ChangeName != "" && index.SpecSlug == task.ChangeName) || (task.TaskDocPath != "" && index.TaskDocPath == task.TaskDocPath) {
			c.success(req, index.Items)
		} else {
			c.success(req, []any{})
		}
		return
	case "task.pins", "task.pin":
		task, ok := c.tasks[args.TaskID]
		if !ok || task.ChangeDir == "" {
			c.fail(req, "task_missing", "Выберите задачу с активной спецификацией.")
			return
		}
		id, err := ensureSharedTaskID(ctx, c.server.client, task, req.Method == "task.pin")
		if errors.Is(err, os.ErrNotExist) && req.Method == "task.pins" {
			c.success(req, map[string]any{"items": []any{}})
			return
		}
		if err != nil {
			c.fail(req, "task_identity", "Не удалось прочитать идентификатор задачи.")
			return
		}
		if c.server.client == nil {
			if req.Method == "task.pins" {
				if raw, e := readFile(task.WorkDir, pinSnapshot(id), 8<<20); e == nil && json.Valid(raw) {
					c.success(req, map[string]any{"items": json.RawMessage(raw), "offline": true})
					return
				}
			}
			c.fail(req, "offline", "База команды недоступна.")
			return
		}
		path := "/api/v1/tasks/" + id + "/pins"
		if req.Method == "task.pin" {
			if args.MaterialID == "" || strings.ContainsAny(args.MaterialID, "/?.#") {
				c.fail(req, "invalid_material", "Некорректный материал.")
				return
			}
			_, err = c.server.client.DoJSON(ctx, "PUT", path+"/"+url.PathEscape(args.MaterialID), map[string]string{"expected": args.Expected, "next": args.SHA})
			if err == nil {
				_, cacheErr := c.server.refreshPins(ctx, task, id)
				c.success(req, map[string]any{"task_uuid": id, "prepared": cacheErr == nil})
				return
			}
		} else {
			pins, loadErr := c.server.refreshPins(ctx, task, id)
			if loadErr == nil {
				c.success(req, map[string]any{"items": pins})
				return
			}
			err = loadErr
			var apiErr *ctxclient.APIError
			if !errors.As(err, &apiErr) {
				if raw, e := readFile(task.WorkDir, pinSnapshot(id), 8<<20); e == nil && json.Valid(raw) {
					c.success(req, map[string]any{"items": json.RawMessage(raw), "offline": true})
					return
				}
			}
		}
		c.fail(req, "pin_failed", c.server.clean(err.Error()))
		return
	case "team.search", "team.read", "team.proposals", "team.actor", "team.propose", "team.approve", "team.reject":
		client := c.server.client
		if client == nil {
			c.fail(req, "offline", "Для доступа к базе команды настройте подключение к control-plane.")
			return
		}
		var result any
		var err error
		switch req.Method {
		case "team.actor":
			result, err = client.Me(ctx)
		case "team.propose":
			task, ok := c.tasks[args.TaskID]
			if !ok || task.ChangeDir == "" {
				c.fail(req, "task_missing", "Выберите исходную задачу.")
				return
			}
			var origin string
			origin, err = ensureSharedTaskID(ctx, client, task, true)
			if err == nil {
				result, err = client.CreateProposal(ctx, ctxclient.CreateProposalRequest{TaskUUID: origin, Kind: args.Kind, Title: args.Title, Body: args.Text})
			}
		case "team.approve":
			result, err = client.ApproveProposal(ctx, args.ProposalID, args.SHA)
		case "team.reject":
			result, err = client.RejectProposal(ctx, args.ProposalID, args.SHA, args.Text)
		case "team.search":
			result, err = client.Search(ctx, args.Query, "", "", 40)
		case "team.read":
			if strings.ContainsAny(args.MaterialID, "/?.#") || args.MaterialID == "" {
				c.fail(req, "invalid_material", "Некорректный идентификатор материала.")
				return
			}
			var raw []byte
			raw, err = client.DoJSON(ctx, "GET", "/api/v1/materials/"+url.PathEscape(args.MaterialID)+"?sha256="+url.QueryEscape(args.SHA), nil)
			result = json.RawMessage(raw)
		case "team.proposals":
			result, err = client.ListProposals(ctx, args.Status)
		}
		if err != nil {
			c.fail(req, "team_request_failed", c.server.clean(err.Error()))
			return
		}
		c.success(req, result)
		return
	case "task.remember":
		if _, ok := c.tasks[args.TaskID]; !ok {
			c.fail(req, "unknown_task", "Задача недоступна.")
			return
		}
		file := c.selectionFile()
		if file != "" {
			if err := os.MkdirAll(filepath.Dir(file), 0700); err == nil {
				_ = os.WriteFile(file, []byte(args.TaskID), 0600)
			}
		}
		c.success(req, true)
		return
	case "tasks.list":
		repos := c.repos()
		items := ctxclient.DiscoverManagedTasks(ctx, repos, c.server.cfg.SocketPath)
		if ctx.Err() != nil {
			c.fail(req, "timeout", "Истекло время поиска задач. Обновите рабочую область.")
			return
		}
		c.tasks = make(map[string]ctxclient.WorkspaceTaskItem, len(items))
		var preferred string
		matches := 0
		repoPath, _ := filepath.Abs(c.server.cfg.RepoDir)
		if real, err := filepath.EvalSymlinks(repoPath); err == nil {
			repoPath = real
		}
		for i := range items {
			// Поиск задач также находит незакрепленные локальные изменения. Рабочее дерево кода,
			// уже привязанное к другой спецификации, не должно заимствовать их документы и чеклист.
			if binding := items[i].Session; items[i].RepoRole == ctxclient.RepoRoleCode &&
				binding != nil && binding.SpecApproved && binding.SpecSlug != "" && binding.SpecSlug != items[i].ChangeName {
				items[i].ID = items[i].WorkDir + "::" + binding.SpecSlug
				items[i].ChangeName, items[i].ChangeDir = "", ""
				items[i].DoneTasks, items[i].TotalTasks, items[i].SpecIssues = 0, 0, 0
			}
			items[i].Session = nil
			c.tasks[items[i].ID] = items[i]
			if items[i].WorkDir == repoPath && items[i].ChangeName != "" {
				matches++
				preferred = items[i].ID
			}
		}
		if matches != 1 {
			preferred = ""
			if raw, e := os.ReadFile(c.selectionFile()); e == nil {
				if _, ok := c.tasks[string(raw)]; ok {
					preferred = string(raw)
				}
			}
		}
		c.success(req, map[string]any{"tasks": items, "repos": repos, "preferred_task_id": preferred})
		return
	case "operation.cancel":
		c.mu.Lock()
		op, found := c.operations[args.OperationID]
		c.mu.Unlock()
		if found {
			op.cancel()
		}
		c.success(req, map[string]bool{"requested": found})
		return
	case "task.create":
		c.create(req, args)
		return
	case "task.read", "task.document", "git.diff", "task.toggle", "task.advance", "checks.run", "agent.start":
	default:
		c.fail(req, "unknown_method", "Неизвестный метод рабочей области.")
		return
	}

	task, found := c.tasks[args.TaskID]
	if !found {
		c.fail(req, "task_missing", "Задача недоступна. Обновите рабочую область.")
		return
	}

	switch req.Method {
	case "task.read":
		detail, err := c.server.readTask(ctx, task)
		if err != nil {
			c.fail(req, "task_read_failed", c.server.clean(err.Error()))
			return
		}
		c.success(req, detail)
	case "task.document":
		if (args.Path == ".ctx/spec.md" || args.Path == ".context/spec.md") && task.ChangeName == "" {
			binding, err := ctxclient.LoadSessionBinding(task.WorkDir)
			if err != nil || !binding.SpecApproved || binding.SpecSlug == "" {
				c.fail(req, "file_missing", "В этом рабочем дереве нет закреплённой спецификации.")
				return
			}
			raw, err := readFile(task.WorkDir, ".ctx/spec.md", maxDisplayBytes)
			if errors.Is(err, os.ErrNotExist) {
				raw, err = readFile(task.WorkDir, ".context/spec.md", maxDisplayBytes)
			}
			if err != nil {
				c.fail(req, "file_read_failed", "Не удалось прочитать закреплённую спецификацию.")
				return
			}
			c.success(req, map[string]string{"body": c.server.clean(string(raw))})
			return
		}
		change, err := selectedChange(task)
		if err != nil {
			c.fail(req, "task_read_failed", c.server.clean(err.Error()))
			return
		}
		if change == nil || !contains(change.Files, args.Path) {
			c.fail(req, "file_missing", "Документ недоступен. Обновите задачу.")
			return
		}
		raw, err := readFile(change.Dir, args.Path, maxDisplayBytes)
		if err != nil {
			c.fail(req, "file_read_failed", "Не удалось прочитать выбранный документ.")
			return
		}
		c.success(req, map[string]string{"body": c.server.clean(string(raw))})
	case "git.diff":
		diff, err := fileDiff(ctx, task.WorkDir, args.Path)
		if err != nil {
			c.fail(req, "diff_failed", c.server.clean(err.Error()))
			return
		}
		c.success(req, map[string]string{"body": c.server.clean(diff)})
	case "agent.start":
		c.startAgent(req, task, args)
	case "checks.run":
		c.startChecks(req, task, args.Index)
	case "task.advance":
		c.advance(req, task, args.RepoPath)
	case "task.toggle":
		c.toggle(req, task, args)
	}
}

func (c *connection) selectionFile() string {
	cache, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	dir, err := filepath.Abs(c.server.cfg.RepoDir)
	if err != nil {
		return ""
	}
	return filepath.Join(cache, "sdd-harness", "workspace", fmt.Sprintf("%x", sha256.Sum256([]byte(dir))))
}
func (c *connection) repos() []ctxclient.ManagedRepo {
	return ctxclient.ResolveManagedRepos(c.server.cfg.RepoDir, ctxclient.UserConfig{ManagedRepos: c.server.cfg.ManagedRepos})
}

func (s *Server) readTask(ctx context.Context, task ctxclient.WorkspaceTaskItem) (*taskDetail, error) {
	change, err := selectedChange(task)
	if err != nil {
		return nil, err
	}
	detail := &taskDetail{Change: change, Files: []ctxclient.GitFileStatus{}, Steps: []string{}}
	if change != nil {
		if raw, e := readFile(change.Dir, "proposal.md", 8192); e == nil {
			lines := strings.Split(string(raw), "\n")
			for i, line := range lines {
				if strings.EqualFold(strings.TrimSpace(line), "## Why") {
					for _, l := range lines[i+1:] {
						l = strings.TrimSpace(l)
						if strings.HasPrefix(l, "#") {
							break
						}
						if l != "" {
							detail.Summary = s.clean(l)
							break
						}
					}
					break
				}
			}
		}
	}
	head, err := ctxclient.GitHeadSHA(ctx, task.WorkDir)
	if err != nil {
		return nil, err
	}
	detail.Head = head
	detail.Branch, _ = ctxclient.GitCurrentBranch(ctx, task.WorkDir)
	files, err := ctxclient.GitStatus(ctx, task.WorkDir)
	if err != nil {
		return nil, err
	}
	detail.Files = append(detail.Files, files...)
	snap, plan, planError := taskSnapshot(task, head, len(files) == 0)
	detail.Pinned, detail.PinnedSlug, detail.Drifted = snap.SpecSHA, snap.SpecSlug, snap.Drifted
	phase := task.Phase
	if sess, err := ctxclient.LoadSessionBinding(task.WorkDir); err == nil && (task.RepoRole == ctxclient.RepoRoleCode || sess.SpecSlug == task.ChangeName) {
		phase = sess.Phase
	}
	if planError != nil {
		detail.CheckError = planError.Error()
	}
	if plan != nil {
		for _, step := range plan.Steps {
			detail.Steps = append(detail.Steps, step.Name)
		}
	}
	s.mu.Lock()
	result, ran := s.checks[task.ID]
	s.mu.Unlock()
	if ran {
		if planError != nil || !result.Snapshot.matches(snap) {
			result.Status = "stale"
		}
		detail.Result = &result
	}
	complete := detail.Result != nil && detail.Result.Status == "passed" && snap.eligible()
	detail.Stage = ctxclient.ComputeTaskStage(task.RepoRole, phase, change, len(files), complete)
	detail.Admission = s.existingAdmission(task.WorkDir, snap)
	return detail, nil
}

func (c *connection) create(req request, args taskArgs) {
	repo, found := managedRepo(c.repos(), args.RepoPath)
	if !found || strings.TrimSpace(args.Title) == "" {
		c.fail(req, "invalid_task", "Выберите репозиторий и введите название задачи.")
		return
	}
	c.start(req, "", repo.Path, 45*time.Second, func(ctx context.Context, _ func(string, any)) outcome {
		result, err := ctxclient.CreateRepoTask(ctx, c.server.client, ctxclient.CreateRepoTaskOptions{
			Repo: repo, Title: args.Title, TaskKey: args.Ticket, Why: args.Why, ParentDir: c.server.cfg.WorktreeParentDir,
		})
		if err != nil {
			return c.server.failed(err)
		}
		return outcome{Status: "ok", TaskID: result.WorkDir + "::" + result.Slug}
	})
}

func (c *connection) advance(req request, task ctxclient.WorkspaceTaskItem, repoPath string) {
	if task.ChangeName == "" {
		c.fail(req, "spec_required", "Подготовьте и проверьте спецификацию.")
		return
	}
	target := ctxclient.ManagedRepo{}
	if task.RepoRole != ctxclient.RepoRoleCode {
		var found bool
		target, found = managedRepo(c.repos(), repoPath)
		if !found || target.Role != ctxclient.RepoRoleCode {
			c.fail(req, "invalid_target", "Выберите репозиторий кода.")
			return
		}
	}
	c.start(req, task.ID, task.WorkDir, 60*time.Second, func(ctx context.Context, _ func(string, any)) outcome {
		result, err := ctxclient.TransitionTaskToImplement(ctx, c.server.client, ctxclient.TransitionTaskOptions{
			SourceDir: task.WorkDir, ChangeName: task.ChangeName, TargetRepo: target, TargetPhase: contracts.PhaseImplement,
			ValidateFirst: true, ParentDir: c.server.cfg.WorktreeParentDir,
		})
		if err != nil {
			return c.server.failed(err)
		}
		return outcome{Status: "ok", TaskID: result.WorktreeDir + "::" + result.ChangeName}
	})
}

func (c *connection) toggle(req request, task ctxclient.WorkspaceTaskItem, args taskArgs) {
	if task.ChangeName == "" || args.Index == nil || *args.Index < 0 {
		c.fail(req, "checklist_changed", "Перед изменением обновите чеклист.")
		return
	}
	c.start(req, task.ID, task.WorkDir, 10*time.Second, func(_ context.Context, _ func(string, any)) outcome {
		change, err := selectedChange(task)
		if err != nil || change == nil || *args.Index >= len(change.Tasks) {
			return c.server.failed(errors.New("Перед изменением обновите чеклист."))
		}
		item := change.Tasks[*args.Index]
		if item.Text != args.Text || item.Checked != args.Checked {
			return c.server.failed(errors.New("Перед изменением обновите чеклист."))
		}
		path := filepath.Join(change.Dir, "tasks.md")
		if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
			return c.server.failed(errors.New("Не удалось изменить чеклист задачи."))
		}
		if _, err := ctxclient.ToggleTaskFile(path, *args.Index); err != nil {
			return c.server.failed(err)
		}
		return outcome{Status: "ok"}
	})
}

func selectedChange(task ctxclient.WorkspaceTaskItem) (*ctxclient.OpenSpecChangeInfo, error) {
	if task.ChangeName == "" {
		return nil, nil
	}
	changes, err := ctxclient.ListOpenSpecChanges(task.WorkDir)
	if err != nil {
		return nil, err
	}
	for i := range changes {
		if changes[i].Name == task.ChangeName {
			return &changes[i], nil
		}
	}
	return nil, fmt.Errorf("Изменение OpenSpec %q больше не активно. Обновите рабочую область.", task.ChangeName)
}

func managedRepo(repos []ctxclient.ManagedRepo, path string) (ctxclient.ManagedRepo, bool) {
	for _, repo := range repos {
		if repo.Path == path {
			return repo, true
		}
	}
	return ctxclient.ManagedRepo{}, false
}

func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func readFile(dir, path string, limit int64) ([]byte, error) {
	if !filepath.IsLocal(path) {
		return nil, errors.New("некорректный путь к файлу")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("указанный путь не является обычным файлом")
	}
	file, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, limit))
}

func fileDiff(ctx context.Context, dir, path string) (string, error) {
	if !filepath.IsLocal(path) {
		return "", errors.New("Некорректный путь Git.")
	}
	files, err := ctxclient.GitStatus(ctx, dir)
	if err != nil {
		return "", err
	}
	for _, file := range files {
		if file.Path != path {
			continue
		}
		if file.Untracked {
			raw, err := readFile(dir, path, maxDisplayBytes)
			if err != nil {
				return "", errors.New("Для этого неотслеживаемого файла нет текстового предпросмотра.")
			}
			if strings.ContainsRune(string(raw), 0) {
				return "Бинарный файл", nil
			}
			return "+++ " + path + "\n+" + strings.ReplaceAll(string(raw), "\n", "\n+"), nil
		}
		return ctxclient.GitDiff(ctx, dir, path)
	}
	return "", errors.New("Файл больше не содержит изменений. Обновите задачу.")
}

func (s *Server) failed(err error) outcome {
	return outcome{Status: "error", Message: s.clean(err.Error())}
}

func (s *Server) clean(text string) string {
	for _, secret := range []string{s.cfg.Token, os.Getenv("OPENVIKING_API_KEY")} {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "[REDACTED]")
		}
	}
	if len(text) > maxDisplayBytes {
		text = text[:maxDisplayBytes] + "\n[Вывод обрезан]"
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, text)
}

func ensureSharedTaskID(ctx context.Context, client *ctxclient.Client, task ctxclient.WorkspaceTaskItem, create bool) (string, error) {
	id, err := ctxclient.SharedTaskID(task.ChangeDir, false)
	if err == nil && id != "" {
		return id, nil
	}
	if !create {
		return "", err
	}
	if client != nil && strings.TrimSpace(client.BaseURL) != "" {
		slug := strings.TrimSpace(task.ChangeName)
		title := strings.TrimSpace(task.Title)
		if title == "" {
			title = slug
		}
		if title == "" {
			title = "task"
		}
		created, cErr := client.CreateTask(ctx, ctxclient.CreateTaskRequest{
			ChangeSlug: slug,
			Title:      title,
			Status:     contracts.TaskStatusInProgress,
			Phase:      contracts.PhaseSpec,
		})
		if cErr == nil && created != nil && created.ID != "" {
			_ = os.WriteFile(filepath.Join(task.ChangeDir, ".task-id"), []byte(created.ID+"\n"), 0o644)
			return created.ID, nil
		}
	}
	return ctxclient.SharedTaskID(task.ChangeDir, true)
}
