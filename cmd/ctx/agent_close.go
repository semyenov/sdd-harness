package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

// AgentCloseCmd closes a CTX Hub task with a mechanical execution report derived from git.
type AgentCloseCmd struct {
	Task    string `name:"task" aliases:"task-id" required:"" help:"Идентификатор задачи (UUID, ключ тикета SDD-XX или change_slug)"`
	Commit  string `default:"HEAD" help:"Git-коммит или ref для извлечения списка измененных файлов (по умолчанию HEAD)"`
	Summary string `required:"" help:"Краткое описание выполненной работы"`
	Checks  string `help:"Список пройденных проверок через запятую (например, 'go test -race,arch check')"`
	Repo    string `name:"repo" aliases:"dir" default:"." help:"Путь к git-репозиторию"`
	Change  string `help:"Slug OpenSpec-изменения для автоматического promote в openspec/specs/ и архивации"`
	Force   bool   `help:"Принудительно перевести задачу в done без утверждённого CHECKPOINT 2 (только для admin)"`
	JSON    bool   `help:"Вывести ответ задачи в формате JSON"`
}

func (c *AgentCloseCmd) Run(cli *CLI) error {
	ctx := context.Background()
	repoRoot, err := resolveGitRepoRoot(ctx, c.Repo)
	if err != nil {
		return err
	}
	client := cli.clientForDir(repoRoot)

	commitSHA, filesChanged, err := collectGitCommitReport(ctx, repoRoot, c.Commit)
	if err != nil {
		return err
	}

	if changeSlug := strings.TrimSpace(c.Change); changeSlug != "" {
		changeDir := filepath.Join(repoRoot, "openspec", "changes", changeSlug)
		if info, err := os.Stat(changeDir); err != nil || !info.IsDir() {
			return fmt.Errorf("openspec change %q not found at %s", changeSlug, changeDir)
		}
		if _, err := openspec.ArchiveChange(repoRoot, changeSlug); err != nil {
			return fmt.Errorf("archive openspec change %q: %w", changeSlug, err)
		}
		if issues := openspec.ValidateAllActive(repoRoot); len(issues) > 0 {
			msgs := make([]string, 0, len(issues))
			for _, is := range issues {
				msgs = append(msgs, is.String())
			}
			return fmt.Errorf("openspec validation failed after archive:\n%s", strings.Join(msgs, "\n"))
		}
	}

	task, err := resolveTaskForClose(ctx, client, c.Task)
	if err != nil {
		return err
	}

	checks := splitCommaList(c.Checks)
	payload := map[string]any{
		"expected_revision": task.Revision,
		"status":            contracts.TaskStatusDone,
		"execution_report": contracts.ExecutionReport{
			CommitSHA:    commitSHA,
			Summary:      strings.TrimSpace(c.Summary),
			FilesChanged: filesChanged,
			ChecksPassed: checks,
		},
	}
	if c.Force {
		payload["force"] = true
	}

	raw, err := client.DoJSON(ctx, http.MethodPatch, "/api/v1/tasks/"+url.PathEscape(task.ID), payload)
	if err != nil {
		return fmt.Errorf("close task %s: %w", task.ID, err)
	}

	continuity, _ := client.GetTaskContinuity(ctx, task.ID)

	if c.JSON {
		if continuity != nil {
			var obj map[string]any
			if err := json.Unmarshal(raw, &obj); err == nil && obj != nil {
				obj["continuity"] = continuity
				if enriched, mErr := json.Marshal(obj); mErr == nil {
					fmt.Fprintln(cli.stdout(), string(enriched))
					return nil
				}
			}
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}

	var updated contracts.Task
	if err := json.Unmarshal(raw, &updated); err != nil {
		return fmt.Errorf("decode updated task: %w", err)
	}
	fmt.Fprintf(cli.stdout(), "Task closed: %s (%s) status=%s rev=%d commit=%s files=%d checks=%d\n",
		updated.ID, updated.TicketKey, updated.Status, updated.Revision, commitSHA, len(filesChanged), len(checks))
	for _, line := range ctxclient.FormatTaskContinuityLines(continuity) {
		fmt.Fprintln(cli.stdout(), line)
	}
	return nil
}

func resolveGitRepoRoot(ctx context.Context, repoDir string) (string, error) {
	dir := strings.TrimSpace(repoDir)
	if dir == "" {
		dir = "."
	}
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--show-toplevel")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git rev-parse --show-toplevel (%s): %w", dir, err)
	}
	root := strings.TrimSpace(string(out))
	if root == "" {
		return "", fmt.Errorf("git rev-parse --show-toplevel returned empty path for %s", dir)
	}
	return root, nil
}

func collectGitCommitReport(ctx context.Context, repoDir, commitRef string) (string, []string, error) {
	ref := strings.TrimSpace(commitRef)
	if ref == "" {
		ref = "HEAD"
	}
	revCmd := exec.CommandContext(ctx, "git", "-C", repoDir, "rev-parse", ref)
	revOut, err := revCmd.Output()
	if err != nil {
		return "", nil, fmt.Errorf("git rev-parse %s: %w", ref, err)
	}
	sha := strings.TrimSpace(string(revOut))

	diffCmd := exec.CommandContext(ctx, "git", "-C", repoDir, "diff-tree", "--no-commit-id", "--name-only", "-r", "-m", "--first-parent", "--root", sha)
	diffOut, err := diffCmd.Output()
	if err != nil {
		return "", nil, fmt.Errorf("git diff-tree %s: %w", sha, err)
	}
	var files []string
	for line := range strings.SplitSeq(string(diffOut), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			files = append(files, trimmed)
		}
	}
	return sha, files, nil
}

func resolveTaskForClose(ctx context.Context, client *ctxclient.Client, query string) (*contracts.Task, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, errors.New("task identifier is required")
	}
	if _, err := uuid.Parse(q); err == nil {
		raw, err := client.DoJSON(ctx, http.MethodGet, "/api/v1/tasks/"+url.PathEscape(q), nil)
		if err != nil {
			return nil, fmt.Errorf("get task %s: %w", q, err)
		}
		var detail struct {
			Task contracts.Task `json:"task"`
		}
		if err := json.Unmarshal(raw, &detail); err != nil {
			return nil, fmt.Errorf("decode task detail: %w", err)
		}
		if detail.Task.ID == "" {
			return nil, fmt.Errorf("task %s not found", q)
		}
		return &detail.Task, nil
	}

	raw, err := client.DoJSON(ctx, http.MethodGet, "/api/v1/tasks?q="+url.QueryEscape(q)+"&limit=50", nil)
	if err != nil {
		return nil, fmt.Errorf("search task %q: %w", q, err)
	}
	var list struct {
		Tasks []contracts.Task `json:"tasks"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("decode task list: %w", err)
	}
	for i := range list.Tasks {
		t := &list.Tasks[i]
		if strings.EqualFold(strings.TrimSpace(t.TicketKey), q) || strings.EqualFold(strings.TrimSpace(t.ChangeSlug), q) {
			return t, nil
		}
	}
	if len(list.Tasks) == 1 {
		return &list.Tasks[0], nil
	}
	return nil, fmt.Errorf("task %q not found", q)
}

func splitCommaList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}
