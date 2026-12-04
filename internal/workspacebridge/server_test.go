package workspacebridge

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

type testPeer struct {
	t      *testing.T
	conn   net.Conn
	input  *bufio.Scanner
	output *json.Encoder
	id     int
	saved  []json.RawMessage
}

func connectTest(t *testing.T, server *Server, helloVersion int) *testPeer {
	client, backend := net.Pipe()
	t.Cleanup(func() { _ = client.Close() })
	go func() {
		defer backend.Close()
		_ = server.Serve(context.Background(), backend, backend)
	}()
	_ = client.SetDeadline(time.Now().Add(20 * time.Second))
	peer := &testPeer{t: t, conn: client, input: bufio.NewScanner(client), output: json.NewEncoder(client)}
	peer.input.Buffer(make([]byte, 4096), 1024*1024)
	first := peer.call("hello", map[string]any{"version": helloVersion})
	if helloVersion == 1 && first.Error != nil || helloVersion != 1 && (first.Error == nil || first.Error.Code != "protocol_version") {
		t.Fatalf("unexpected hello: %+v", first)
	}
	return peer
}

type wireReply struct {
	ID     int
	Result json.RawMessage
	Error  *rpcError
}

func (p *testPeer) next() json.RawMessage {
	p.t.Helper()
	if !p.input.Scan() {
		p.t.Fatalf("bridge disconnected: %v", p.input.Err())
	}
	return append([]byte(nil), p.input.Bytes()...)
}

func (p *testPeer) call(method string, args map[string]any) wireReply {
	p.t.Helper()
	p.id++
	if err := p.output.Encode(map[string]any{"id": p.id, "method": method, "params": args}); err != nil {
		p.t.Fatal(err)
	}
	for {
		data := p.next()
		var res wireReply
		if err := json.Unmarshal(data, &res); err != nil {
			p.t.Fatal(err)
		}
		if res.ID == p.id {
			return res
		}
		p.saved = append(p.saved, data)
	}
}

func resultAs[T any](t *testing.T, res wireReply) T {
	t.Helper()
	var value T
	if res.Error != nil {
		t.Fatalf("bridge rejected request: %+v", res.Error)
	}
	if err := json.Unmarshal(res.Result, &value); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	return value
}

func (p *testPeer) untilFinished(id string, onEvent func(event)) outcome {
	p.t.Helper()
	last := 0
	for {
		var data json.RawMessage
		if len(p.saved) != 0 {
			data, p.saved = p.saved[0], p.saved[1:]
		} else {
			data = p.next()
		}
		var e event
		if err := json.Unmarshal(data, &e); err != nil {
			p.t.Fatal(err)
		}
		if e.OperationID != id || e.Sequence != last+1 {
			p.t.Fatalf("unexpected operation event: %+v", e)
		}
		last = e.Sequence
		if e.Kind == "finished" {
			raw, _ := json.Marshal(e.Payload)
			var result outcome
			if err := json.Unmarshal(raw, &result); err != nil {
				p.t.Fatal(err)
			}
			return result
		}
		if onEvent != nil {
			onEvent(e)
		}
	}
}

func repository(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-b", "main")
	write(t, dir, "README.md", "# Test repository\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "initial")
	return dir
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}

func write(t *testing.T, dir, path, text string) {
	t.Helper()
	full := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newServer(t *testing.T, cfg Config) *Server {
	t.Helper()
	cfg.Agent = "codex"
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestProtocolVersion(t *testing.T) {
	s := newServer(t, Config{})
	connectTest(t, s, 2)
	connectTest(t, s, 1)
}

func TestTaskCreationDocumentsChecklistAndAgentRouting(t *testing.T) {
	repo := repository(t)
	canonical, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan ctxclient.AgentTurnOptions, 3)
	s := newServer(t, Config{
		RepoDir: canonical, ManagedRepos: []ctxclient.ManagedRepo{{Path: canonical, Role: ctxclient.RepoRoleAnalytics}},
		startAgent: func(ctx context.Context, opts ctxclient.AgentTurnOptions) (*ctxclient.AgentTurnStream, error) {
			started <- opts
			events := make(chan ctxclient.AgentStreamEvent, 3)
			events <- ctxclient.AgentStreamEvent{Kind: ctxclient.AgentEventSession, ConversationID: opts.Agent + "-conversation"}
			events <- ctxclient.AgentStreamEvent{Kind: ctxclient.AgentEventAssistantDelta, Text: "ready"}
			go func() {
				<-ctx.Done()
				events <- ctxclient.AgentStreamEvent{Kind: ctxclient.AgentEventDone, Err: ctx.Err()}
				close(events)
			}()
			return &ctxclient.AgentTurnStream{Events: events}, nil
		},
	})
	peer := connectTest(t, s, 1)
	create := func(title string) string {
		op := resultAs[operation](t, peer.call("task.create", map[string]any{"repo_path": canonical, "title": title}))
		result := peer.untilFinished(op.ID, nil)
		if result.Status != "ok" || result.TaskID == "" {
			t.Fatalf("create task: %+v", result)
		}
		return result.TaskID
	}
	a, b := create("Task Alpha"), create("Task Beta")
	if a == b {
		t.Fatal("two tasks in one directory share an ID")
	}
	resultAs[any](t, peer.call("tasks.list", nil))
	read := func(id string) *taskDetail {
		return resultAs[*taskDetail](t, peer.call("task.read", map[string]any{"task_id": id}))
	}
	detail := read(a)
	item := detail.Change.Tasks[0]
	doc := resultAs[map[string]string](t, peer.call("task.document", map[string]any{"task_id": a, "path": "proposal.md"}))
	if !strings.Contains(doc["body"], "Task Alpha") {
		t.Fatalf("unexpected task document: %v", doc)
	}
	op := resultAs[operation](t, peer.call("task.toggle", map[string]any{"task_id": a, "index": 0, "text": item.Text, "checked": item.Checked}))
	if peer.untilFinished(op.ID, nil).Status != "ok" || read(a).Change.Tasks[0].Checked == read(b).Change.Tasks[0].Checked {
		t.Fatal("toggle did not affect exactly the selected task")
	}

	turn := func(id, agent, expectedResume string) {
		op := resultAs[operation](t, peer.call("agent.start", map[string]any{"task_id": id, "prompt": "Describe this change", "agent": agent}))
		options := <-started
		if options.ConversationID != expectedResume || !options.SkipConversationPersistence {
			t.Fatalf("incorrect conversation binding for %s/%s", id, agent)
		}
		resultAs[any](t, peer.call("operation.cancel", map[string]any{"operation_id": op.ID}))
		out := peer.untilFinished(op.ID, func(e event) {
			if e.TaskID != id {
				t.Fatalf("event for different task: %+v", e)
			}
		})
		if out.Status != "cancelled" {
			t.Fatalf("unexpected cancellation outcome: %+v", out)
		}
	}
	turn(a, "codex", "")
	turn(b, "agy", "")
	turn(a, "codex", "codex-conversation")
}

func TestPartialAndStaleChecksDoNotCompleteTask(t *testing.T) {
	repo := repository(t)
	if _, err := ctxclient.ScaffoldOpenSpecChange(repo, "demo", "demo", "Demo", "Spec"); err != nil {
		t.Fatal(err)
	}
	write(t, repo, "openspec/changes/demo/tasks.md", "# Tasks\n\n- [x] Complete task\n")
	plan := `{"steps":[{"name":"first","command":["true"]},{"name":"second","command":["true"]}]}`
	write(t, repo, ".harness/checks.json", plan)
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-m", "spec and check plan")
	_, err := ctxclient.TransitionTaskToImplement(context.Background(), nil, ctxclient.TransitionTaskOptions{
		SourceDir: repo, ChangeName: "demo", ValidateFirst: true, TargetPhase: contracts.PhaseImplement,
	})
	if err != nil {
		t.Fatal(err)
	}

	s := newServer(t, Config{RepoDir: repo})
	peer := connectTest(t, s, 1)
	listed := resultAs[struct{ Tasks []ctxclient.WorkspaceTaskItem }](t, peer.call("tasks.list", nil))
	id := listed.Tasks[0].ID
	read := func() *taskDetail {
		return resultAs[*taskDetail](t, peer.call("task.read", map[string]any{"task_id": id}))
	}
	check := func(args map[string]any) {
		args["task_id"] = id
		op := resultAs[operation](t, peer.call("checks.run", args))
		if result := peer.untilFinished(op.ID, nil); result.Status != "ok" {
			t.Fatalf("checks failed to run: %+v", result)
		}
	}
	check(map[string]any{"index": 0})
	if d := read(); d.Result == nil || d.Result.Status != "step_passed" || d.Stage == ctxclient.StageDone {
		t.Fatalf("partial run completed task: %+v", d)
	}
	check(map[string]any{})
	if d := read(); d.Result == nil || d.Result.Status != "passed" || d.Stage != ctxclient.StageDone {
		t.Fatalf("full stamped check did not complete task: %+v", d)
	}

	write(t, repo, ".harness/checks.json", plan+"\n")
	reconnected := connectTest(t, s, 1)
	resultAs[any](t, reconnected.call("tasks.list", nil))
	d := resultAs[*taskDetail](t, reconnected.call("task.read", map[string]any{"task_id": id}))
	if d.Result == nil || d.Result.Status != "stale" || d.Stage == ctxclient.StageDone {
		t.Fatalf("stale run completed task after reconnect: %+v", d)
	}
}

func TestConnectionLossCancelsPendingOperation(t *testing.T) {
	s := newServer(t, Config{RepoDir: repository(t)})
	stopped := make(chan error, 1)
	s.cfg.startAgent = func(ctx context.Context, _ ctxclient.AgentTurnOptions) (*ctxclient.AgentTurnStream, error) {
		<-ctx.Done()
		stopped <- ctx.Err()
		return nil, ctx.Err()
	}
	first := connectTest(t, s, 1)
	listed := resultAs[struct{ Tasks []ctxclient.WorkspaceTaskItem }](t, first.call("tasks.list", nil))
	resultAs[operation](t, first.call("agent.start", map[string]any{"task_id": listed.Tasks[0].ID, "prompt": "Summarize workspace"}))
	_ = first.conn.Close()
	select {
	case err := <-stopped:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("agent survived the bridge connection")
	}
}

func TestAdvancePinsSelectedChangeDespiteOtherTargetChanges(t *testing.T) {
	source, target := repository(t), repository(t)
	if _, err := ctxclient.ScaffoldOpenSpecChange(target, "a-other", "a-other", "Other", "Already in repo"); err != nil {
		t.Fatal(err)
	}
	git(t, target, "add", ".")
	git(t, target, "commit", "-m", "other change")
	task, err := ctxclient.CreateRepoTask(context.Background(), nil, ctxclient.CreateRepoTaskOptions{
		Repo: ctxclient.ManagedRepo{Path: source, Role: ctxclient.RepoRoleArchitecture}, Title: "Z Task", TaskURI: "viking://selected",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.CreateRepoTask(context.Background(), nil, ctxclient.CreateRepoTaskOptions{
		Repo: ctxclient.ManagedRepo{Path: source, Role: ctxclient.RepoRoleArchitecture}, Title: "Later Task", TaskURI: "viking://later",
	}); err != nil {
		t.Fatal(err)
	}
	targetPath, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatal(err)
	}
	server := newServer(t, Config{
		RepoDir: source, WorktreeParentDir: t.TempDir(), ManagedRepos: []ctxclient.ManagedRepo{
			{Path: source, Role: ctxclient.RepoRoleArchitecture}, {Path: target, Role: ctxclient.RepoRoleCode},
		},
	})
	peer := connectTest(t, server, 1)
	resultAs[any](t, peer.call("tasks.list", nil))
	op := resultAs[operation](t, peer.call("task.advance", map[string]any{"task_id": task.WorkDir + "::" + task.Slug, "repo_path": targetPath}))
	result := peer.untilFinished(op.ID, nil)
	if result.Status != "ok" {
		t.Fatalf("advance failed: %+v", result)
	}
	dir, slug, _ := strings.Cut(result.TaskID, "::")
	binding, err := ctxclient.LoadSessionBinding(dir)
	if err != nil {
		t.Fatal(err)
	}
	if slug != task.Slug || binding.SpecSlug != task.Slug || binding.TaskURI != "viking://selected" {
		t.Fatalf("wrong task binding: %+v", binding)
	}
}

func TestArchivedPinDoesNotBorrowOtherChange(t *testing.T) {
	repo := repository(t)
	for _, slug := range []string{"pinned", "a-other"} {
		if _, err := ctxclient.ScaffoldOpenSpecChange(repo, slug, slug, slug, "Test change"); err != nil {
			t.Fatal(err)
		}
	}
	_, err := ctxclient.TransitionTaskToImplement(context.Background(), nil, ctxclient.TransitionTaskOptions{
		SourceDir: repo, ChangeName: "pinned", ValidateFirst: true, TargetPhase: contracts.PhaseImplement,
	})
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(repo, "openspec", "changes", "archive")
	if err := os.Mkdir(archive, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(repo, "openspec", "changes", "pinned"), filepath.Join(archive, "pinned")); err != nil {
		t.Fatal(err)
	}

	peer := connectTest(t, newServer(t, Config{RepoDir: repo}), 1)
	listed := resultAs[struct{ Tasks []ctxclient.WorkspaceTaskItem }](t, peer.call("tasks.list", nil))
	task := listed.Tasks[0]
	detail := resultAs[*taskDetail](t, peer.call("task.read", map[string]any{"task_id": task.ID}))
	if task.ChangeName != "" || detail.Change != nil || detail.PinnedSlug != "pinned" {
		t.Fatalf("borrowed another change: %+v", detail)
	}
	doc := resultAs[map[string]string](t, peer.call("task.document", map[string]any{"task_id": task.ID, "path": ".context/spec.md"}))
	if !strings.Contains(doc["body"], "pinned") || strings.Contains(doc["body"], "a-other") {
		t.Fatalf("wrong pinned spec: %v", doc)
	}
}

func TestBridgeLocalizedOperatorErrorsPreserveErrorCodes(t *testing.T) {
	repo := repository(t)
	s := newServer(t, Config{RepoDir: repo})
	peer := connectTest(t, s, 1)
	listed := resultAs[struct{ Tasks []ctxclient.WorkspaceTaskItem }](t, peer.call("tasks.list", nil))
	taskID := listed.Tasks[0].ID

	// Отсутствующий .harness/checks.json возвращает статус error с русскоязычным сообщением.
	op := resultAs[operation](t, peer.call("checks.run", map[string]any{"task_id": taskID}))
	res := peer.untilFinished(op.ID, nil)
	if res.Status != "error" || !strings.Contains(res.Message, ".harness/checks.json") || !strings.Contains(res.Message, "не найден") {
		t.Fatalf("unexpected missing checks.json outcome: %+v", res)
	}

	// Некорректный путь diff сохраняет код ошибки diff_failed и русскоязычное сообщение.
	diffRes := peer.call("git.diff", map[string]any{"task_id": taskID, "path": "../escape"})
	if diffRes.Error == nil || diffRes.Error.Code != "diff_failed" || !strings.Contains(diffRes.Error.Message, "Некорректный путь Git") {
		t.Fatalf("unexpected invalid diff error: %+v", diffRes.Error)
	}
}
