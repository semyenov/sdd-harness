// Пакет workspacebridge предоставляет локальные операции в контексте задачи для клиента OpenTUI.
package workspacebridge

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

const version = 1

type Config struct {
	RepoDir, SocketPath, ControlPlaneURL, Token, Agent, WorktreeParentDir string
	HarnessDBin, HookBin                                                  string
	NoAutoDaemon                                                          bool
	ManagedRepos                                                          []ctxclient.ManagedRepo

	startAgent func(context.Context, ctxclient.AgentTurnOptions) (*ctxclient.AgentTurnStream, error)
}

type Server struct {
	cfg     Config
	client  *ctxclient.Client
	scanner *harness.Scanner

	mu     sync.Mutex
	busy   map[string]string
	checks map[string]verification
}

func New(cfg Config) (*Server, error) {
	scanner, err := harness.NewScanner()
	if err != nil {
		return nil, err
	}
	if cfg.startAgent == nil {
		cfg.startAgent = ctxclient.StartAgentTurn
	}
	s := &Server{cfg: cfg, scanner: scanner, busy: make(map[string]string), checks: make(map[string]verification)}
	if cfg.ControlPlaneURL != "" && cfg.Token != "" {
		s.client = ctxclient.New(cfg.ControlPlaneURL, cfg.Token)
	}
	return s, nil
}

type request struct {
	ID     int64           `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type reply struct {
	ID     int64     `json:"id"`
	Result any       `json:"result,omitempty"`
	Error  *rpcError `json:"error,omitempty"`
}

type event struct {
	OperationID string `json:"operation_id"`
	TaskID      string `json:"task_id"`
	Sequence    int    `json:"seq"`
	Kind        string `json:"kind"`
	Payload     any    `json:"payload"`
}

type rpcError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type operation struct {
	ID     string `json:"operation_id"`
	cancel context.CancelFunc
}

type outcome struct {
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
	TaskID  string `json:"select_task_id,omitempty"`
}

type connection struct {
	server  *Server
	ctx     context.Context
	cancel  context.CancelFunc
	encoder *json.Encoder
	output  sync.Mutex
	wg      sync.WaitGroup

	mu         sync.Mutex
	operations map[string]operation
	tasks      map[string]ctxclient.WorkspaceTaskItem
}

func (s *Server) Serve(parent context.Context, input io.Reader, output io.Writer) error {
	ctx, cancel := context.WithCancel(parent)
	c := &connection{
		server: s, ctx: ctx, cancel: cancel, encoder: json.NewEncoder(output),
		operations: make(map[string]operation), tasks: make(map[string]ctxclient.WorkspaceTaskItem),
	}
	defer func() {
		cancel()
		c.wg.Wait()
	}()

	reader := bufio.NewScanner(input)
	reader.Buffer(make([]byte, 4096), 512*1024)
	authorized := false
	for reader.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var req request
		if err := json.Unmarshal(reader.Bytes(), &req); err != nil || req.ID <= 0 {
			return errors.New("некорректный запрос рабочей области")
		}
		if !authorized {
			var args struct{ Version int }
			if req.Method != "hello" || json.Unmarshal(req.Params, &args) != nil || args.Version != version {
				c.fail(req, "protocol_version", "Требуется протокол версии 1.")
				return nil
			}
			authorized = true
			c.success(req, map[string]any{"version": version, "default_agent": s.cfg.Agent})
			continue
		}
		c.handle(req)
	}
	return reader.Err()
}

func (c *connection) send(message any) {
	c.output.Lock()
	defer c.output.Unlock()
	if c.ctx.Err() == nil && c.encoder.Encode(message) != nil {
		c.cancel()
	}
}

func (c *connection) success(req request, result any) {
	c.send(reply{ID: req.ID, Result: result})
}

func (c *connection) fail(req request, code, message string) {
	c.send(reply{ID: req.ID, Error: &rpcError{Code: code, Message: message}})
}

func (c *connection) start(req request, taskID, workDir string, duration time.Duration, run func(context.Context, func(string, any)) outcome) {
	s := c.server
	lockKey, err := filepath.Abs(workDir)
	if err != nil {
		c.fail(req, "invalid_path", "Рабочее дерево недоступно.")
		return
	}
	if resolved, err := filepath.EvalSymlinks(lockKey); err == nil {
		lockKey = resolved
	}

	ctx, cancel := context.WithTimeout(c.ctx, duration)
	op := operation{ID: uuid.NewString(), cancel: cancel}
	s.mu.Lock()
	if s.busy[lockKey] != "" {
		s.mu.Unlock()
		cancel()
		c.fail(req, "worktree_busy", "В этом рабочем дереве выполняется операция.")
		return
	}
	s.busy[lockKey] = op.ID
	s.mu.Unlock()
	c.mu.Lock()
	c.operations[op.ID] = op
	c.mu.Unlock()

	c.success(req, op)
	c.wg.Go(func() {
		defer cancel()
		seq := 0
		emit := func(kind string, payload any) {
			seq++
			c.send(event{OperationID: op.ID, TaskID: taskID, Sequence: seq, Kind: kind, Payload: payload})
		}
		result := run(ctx, emit)
		switch ctx.Err() {
		case context.Canceled:
			if result.Status != "ok" {
				result = outcome{Status: "cancelled"}
			}
		case context.DeadlineExceeded:
			if result.Status != "ok" {
				result = outcome{Status: "unknown", Message: "Время выполнения операции истекло. Обновите задачу перед повтором."}
			}
		}

		s.mu.Lock()
		delete(s.busy, lockKey)
		s.mu.Unlock()
		c.mu.Lock()
		delete(c.operations, op.ID)
		c.mu.Unlock()
		emit("finished", result)
	})
}
