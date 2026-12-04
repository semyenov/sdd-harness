package ctxclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

// AgentStreamEventKind классифицирует потоковые события, генерируемые в течение хода встроенного агента.
type AgentStreamEventKind string

const (
	AgentEventSession        AgentStreamEventKind = "session"
	AgentEventAssistantDelta AgentStreamEventKind = "assistant_delta"
	AgentEventToolStart      AgentStreamEventKind = "tool_start"
	AgentEventToolEnd        AgentStreamEventKind = "tool_end"
	AgentEventError          AgentStreamEventKind = "error"
	AgentEventDone           AgentStreamEventKind = "done"
)

// AgentStreamEvent представляет нормализованное потоковое сообщение от встроенного CLI-агента.
type AgentStreamEvent struct {
	Kind           AgentStreamEventKind
	ConversationID string
	Text           string
	ToolID         string
	ToolName       string
	ToolStatus     string
	ToolOutput     string
	ToolFailed     bool
	Err            error
	ExitCode       int
	finalFallback  bool
}

// AgentTurnOptions настраивает один неинтерактивный потоковый ход, выполняемый внутри ctx tui.
type AgentTurnOptions struct {
	Agent             string // agy | codex | pigo
	AgentBin          string // необязательное явное переопределение пути к бинарнику (например, для тестов)
	WorkDir           string
	Prompt            string
	ConversationID    string
	ConversationOwner string // идентификатор задачи TUI и агента, которым принадлежит сохраненный ID
	SockPath          string
	ControlPlaneURL   string
	Token             string
	OpenVikingURL     string
	OpenVikingAPIKey  string
	HarnessDBin       string
	HookBin           string
	NoAutoStart       bool
	ControlPlaneOnly  bool

	// Мост рабочего пространства сохраняет идентификаторы диалогов по задаче и агенту.
	SkipConversationPersistence bool
}

// AgentTurnStream представляет выполняющийся ход встроенного агента с типизированным каналом событий и отменой.
type AgentTurnStream struct {
	Events <-chan AgentStreamEvent
	Cancel context.CancelFunc
}

// BuildAgentTurnArgs возвращает явный срез аргументов для потокового хода агента
// (без использования shell-интерполяции).
func BuildAgentTurnArgs(agent, prompt, conversationID string) ([]string, error) {
	agent = strings.TrimSpace(agent)
	prompt = strings.TrimSpace(prompt)
	convID := strings.TrimSpace(conversationID)
	if prompt == "" {
		return nil, errors.New("prompt is required")
	}
	switch agent {
	case "agy":
		args := []string{"--output-format", "stream-json", "--mode", "accept-edits"}
		if convID != "" {
			args = append(args, "--conversation", convID)
		}
		args = append(args, "--print="+prompt)
		return args, nil

	case "codex":
		if convID != "" {
			return []string{"exec", "resume", "-c", `sandbox_mode="workspace-write"`, "--json", convID, prompt}, nil
		}
		return []string{"exec", "-c", `sandbox_mode="workspace-write"`, "--json", prompt}, nil

	case "pigo":
		args := []string{"--mode", "json", "--json-deltas", "full"}
		if convID != "" {
			args = append(args, "--session", convID)
		}
		args = append(args, prompt)
		return args, nil

	default:
		return nil, fmt.Errorf("unsupported agent %q (expected agy, codex, or pigo)", agent)
	}
}

// BuildAgentTurnCommand подготавливает harnessd, хуки и конфиги MCP для opts.WorkDir и собирает
// неинтерактивный потоковый *exec.Cmd, привязанный к ctx.
func BuildAgentTurnCommand(ctx context.Context, opts AgentTurnOptions) (*exec.Cmd, error) {
	args, err := BuildAgentTurnArgs(opts.Agent, opts.Prompt, opts.ConversationID)
	if err != nil {
		return nil, err
	}
	prep, err := prepareAgentEnvironment(AgentLaunchOptions{
		Agent:            opts.Agent,
		WorkDir:          opts.WorkDir,
		SockPath:         opts.SockPath,
		ControlPlaneURL:  opts.ControlPlaneURL,
		Token:            opts.Token,
		OpenVikingURL:    opts.OpenVikingURL,
		OpenVikingAPIKey: opts.OpenVikingAPIKey,
		HarnessDBin:      opts.HarnessDBin,
		HookBin:          opts.HookBin,
		NoAutoStart:      opts.NoAutoStart,
		ControlPlaneOnly: opts.ControlPlaneOnly,
	}, opts.AgentBin)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, prep.agentBin, args...)
	cmd.Dir = prep.workDir
	cmd.Env = prep.env
	setAgentProcessGroup(cmd)
	cmd.Cancel = func() error {
		killAgentProcessGroup(cmd)
		return nil
	}
	cmd.WaitDelay = 300 * time.Millisecond
	return cmd, nil
}

// StartAgentTurn запускает настроенный потоковый CLI-агент в opts.WorkDir, отправляет нормализованные
// сообщения AgentStreamEvent в возвращаемый канал, сохраняет перехваченный ID диалога
// в <WorkDir>/.context/session.json и завершает дочерний процесс при вызове Cancel().
func StartAgentTurn(ctx context.Context, opts AgentTurnOptions) (*AgentTurnStream, error) {
	turnCtx, cancel := context.WithCancel(ctx)
	cmd, err := BuildAgentTurnCommand(turnCtx, opts)
	if err != nil {
		cancel()
		return nil, err
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("start %s: %w", opts.Agent, err)
	}

	secrets := []string{
		strings.TrimSpace(opts.Token),
		strings.TrimSpace(opts.OpenVikingAPIKey),
		strings.TrimSpace(os.Getenv("CONTROL_PLANE_TOKEN")),
		strings.TrimSpace(os.Getenv("OPENVIKING_API_KEY")),
	}
	redact := func(s string) string {
		for _, sec := range secrets {
			if sec != "" {
				s = strings.ReplaceAll(s, sec, "[REDACTED]")
			}
		}
		return s
	}

	ch := make(chan AgentStreamEvent, 128)
	workDir := cmd.Dir

	var cancelOnce sync.Once
	stopFn := func() {
		cancelOnce.Do(func() {
			killAgentProcessGroup(cmd)
			cancel()
			_ = stdout.Close()
		})
	}

	go func() {
		defer close(ch)
		defer cancel()

		capturedConvID := strings.TrimSpace(opts.ConversationID)
		sawAssistantDelta := false
		emit := func(ev AgentStreamEvent) {
			if ev.Kind == AgentEventAssistantDelta {
				if ev.finalFallback && sawAssistantDelta {
					return
				}
				if ev.Text != "" {
					sawAssistantDelta = true
				}
			}
			if ev.Text != "" {
				ev.Text = redact(ev.Text)
			}
			if ev.ToolStatus != "" {
				ev.ToolStatus = redact(ev.ToolStatus)
			}
			if ev.ToolOutput != "" {
				ev.ToolOutput = redact(ev.ToolOutput)
			}
			if ev.Err != nil {
				if redacted := redact(ev.Err.Error()); redacted != ev.Err.Error() {
					ev.Err = errors.New(redacted)
				}
			}
			select {
			case ch <- ev:
			case <-turnCtx.Done():
				if ev.Kind == AgentEventDone {
					select {
					case ch <- ev:
					default:
					}
				}
			}
		}

		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			events := ParseAgentStreamLine(opts.Agent, line)
			for _, ev := range events {
				if ev.ConversationID != "" && ev.ConversationID != capturedConvID {
					capturedConvID = ev.ConversationID
					if !opts.SkipConversationPersistence {
						_ = persistAgentConversationID(workDir, capturedConvID, opts.ConversationOwner)
					}
				}
				emit(ev)
			}
		}

		scanErr := scanner.Err()
		if scanErr != nil {
			killAgentProcessGroup(cmd)
		}
		waitErr := cmd.Wait()
		exitCode := 0
		if waitErr != nil {
			var exitErr *exec.ExitError
			if errors.As(waitErr, &exitErr) {
				exitCode = exitErr.ExitCode()
			} else {
				exitCode = -1
			}
		}

		if turnCtx.Err() != nil {
			emit(AgentStreamEvent{
				Kind:           AgentEventDone,
				ConversationID: capturedConvID,
				Err:            turnCtx.Err(),
				ExitCode:       -1,
			})
			return
		}

		if scanErr != nil || waitErr != nil {
			if scanErr != nil {
				waitErr = fmt.Errorf("read agent output: %w", scanErr)
			}
			errText := waitErr.Error()
			if se := strings.TrimSpace(stderrBuf.String()); se != "" {
				errText = errText + ": " + se
			}
			emit(AgentStreamEvent{
				Kind:           AgentEventDone,
				ConversationID: capturedConvID,
				Err:            errors.New(errText),
				ExitCode:       exitCode,
			})
			return
		}

		emit(AgentStreamEvent{
			Kind:           AgentEventDone,
			ConversationID: capturedConvID,
			ExitCode:       0,
		})
	}()

	return &AgentTurnStream{
		Events: ch,
		Cancel: stopFn,
	}, nil
}

// PersistAgentConversationID обновляет agent_conversation_id в <workDir>/.context/session.json,
// не перезаписывая остальные поля сессии или привязки задачи.
func PersistAgentConversationID(workDir, conversationID string) error {
	return persistAgentConversationID(workDir, conversationID, "")
}

func persistAgentConversationID(workDir, conversationID, owner string) error {
	convID := strings.TrimSpace(conversationID)
	if strings.TrimSpace(workDir) == "" || convID == "" {
		return nil
	}
	absRoot, err := filepath.Abs(workDir)
	if err != nil {
		return err
	}
	binding, err := LoadSessionBinding(absRoot)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		binding = &harness.SessionBinding{
			SessionID:    uuid.NewString(),
			ActorID:      "dev",
			RepoName:     filepath.Base(absRoot),
			WorktreeRoot: absRoot,
			Phase:        contracts.PhaseSpec,
		}
	}
	if binding.AgentConversationID == convID && binding.AgentConversationOwner == owner {
		return nil
	}
	binding.AgentConversationID = convID
	binding.AgentConversationOwner = owner
	return SaveSessionBinding(absRoot, *binding)
}

// ParseAgentStreamLine разбирает одну строку NDJSON или обычного текста из stdout agy, codex или pigo
// в ноль или более нормализованных значений AgentStreamEvent.
func ParseAgentStreamLine(agent, rawLine string) []AgentStreamEvent {
	trimmed := strings.TrimSpace(rawLine)
	if trimmed == "" {
		return nil
	}
	if !strings.HasPrefix(trimmed, "{") {
		return []AgentStreamEvent{{
			Kind: AgentEventAssistantDelta,
			Text: rawLine + "\n",
		}}
	}

	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return []AgentStreamEvent{{
			Kind: AgentEventAssistantDelta,
			Text: rawLine + "\n",
		}}
	}

	var out []AgentStreamEvent
	if convID := extractConversationID(obj); convID != "" {
		out = append(out, AgentStreamEvent{
			Kind:           AgentEventSession,
			ConversationID: convID,
		})
	}

	evType := strings.ToLower(strings.TrimSpace(firstString(obj, "type", "event", "kind")))
	switch evType {
	case "system", "init", "session", "session.started", "thread.started":
		// Событие сессии уже отправлено выше, если присутствовал идентификатор диалога.
		return out

	case "error", "turn.failed", "failed":
		msg := firstString(obj, "message", "error")
		if msg == "" {
			if errMap, ok := obj["error"].(map[string]any); ok {
				msg = firstString(errMap, "message", "detail", "error")
			}
		}
		if msg == "" {
			msg = trimmed
		}
		out = append(out, AgentStreamEvent{
			Kind: AgentEventError,
			Err:  errors.New(msg),
		})
		return out

	case "tool_use", "tool_start", "tool_call", "tool.start":
		name := firstString(obj, "tool", "tool_name", "name")
		status := firstString(obj, "status", "summary", "command", "input")
		out = append(out, AgentStreamEvent{
			Kind:       AgentEventToolStart,
			ToolID:     firstString(obj, "tool_use_id", "tool_call_id", "id"),
			ToolName:   name,
			ToolStatus: status,
		})
		return out

	case "tool_result", "tool_end", "tool_output", "tool.end":
		name := firstString(obj, "tool", "tool_name", "name")
		status := firstString(obj, "status", "summary", "output")
		if status == "" {
			status = "done"
		}
		out = append(out, AgentStreamEvent{
			Kind:       AgentEventToolEnd,
			ToolID:     firstString(obj, "tool_use_id", "tool_call_id", "id"),
			ToolName:   name,
			ToolStatus: status,
			ToolOutput: firstString(obj, "content", "output"),
		})
		return out

	case "item.started":
		if item, ok := obj["item"].(map[string]any); ok {
			itType := strings.ToLower(firstString(item, "type"))
			switch itType {
			case "command_execution", "mcp_tool_call", "tool_call", "function_call":
				name := firstString(item, "tool", "name", "type")
				status := firstString(item, "command", "status")
				out = append(out, AgentStreamEvent{
					Kind:       AgentEventToolStart,
					ToolID:     firstString(item, "id"),
					ToolName:   name,
					ToolStatus: status,
				})
				return out
			}
		}
		return out

	case "item.completed":
		if item, ok := obj["item"].(map[string]any); ok {
			itType := strings.ToLower(firstString(item, "type"))
			switch itType {
			case "agent_message", "assistant_message", "message", "text":
				if txt := extractTextField(item); txt != "" {
					out = append(out, AgentStreamEvent{
						Kind: AgentEventAssistantDelta,
						Text: ensureTrailingNewline(txt),
					})
				}
				return out
			case "command_execution", "mcp_tool_call", "tool_call", "function_call":
				name := firstString(item, "tool", "name", "type")
				status := firstString(item, "status", "command")
				if status == "" {
					status = "completed"
				}
				exitCode, _ := item["exit_code"].(float64)
				out = append(out, AgentStreamEvent{
					Kind:       AgentEventToolEnd,
					ToolID:     firstString(item, "id"),
					ToolName:   name,
					ToolStatus: status,
					ToolOutput: firstString(item, "aggregated_output"),
					ToolFailed: exitCode != 0 || status == "failed",
				})
				return out
			}
		}
		return out

	case "content_block_delta", "assistant_delta", "text_delta", "response.output_text.delta":
		txt, direct := obj["delta"].(string)
		if !direct {
			txt = extractTextField(obj)
		}
		if txt != "" {
			out = append(out, AgentStreamEvent{
				Kind: AgentEventAssistantDelta,
				Text: txt,
			})
		}
		return out

	case "message_start", "message_end", "thinking_delta":
		return out

	case "assistant", "message", "text":
		// Проверяем вложенные блоки tool_use внутри массива message.content, а также текстовые блоки.
		if msgMap, ok := obj["message"].(map[string]any); ok {
			out = append(out, extractContentBlocks(msgMap["content"])...)
		} else if _, hasContent := obj["content"]; hasContent {
			out = append(out, extractContentBlocks(obj["content"])...)
		} else if txt := extractTextField(obj); txt != "" {
			out = append(out, AgentStreamEvent{
				Kind: AgentEventAssistantDelta,
				Text: ensureTrailingNewline(txt),
			})
		}
		return out

	case "step_update":
		su, ok := obj["step_update"].(map[string]any)
		if !ok {
			return out
		}
		stepType := strings.ToLower(strings.TrimSpace(firstString(su, "step_type", "type")))
		state := strings.ToUpper(strings.TrimSpace(firstString(su, "state", "status")))
		switch stepType {
		case "agent_response", "assistant_response", "assistant":
			if rawDelta, ok := su["text_delta"].(string); ok && rawDelta != "" {
				out = append(out, AgentStreamEvent{
					Kind: AgentEventAssistantDelta,
					Text: rawDelta,
				})
			} else if txt := extractTextField(su); txt != "" {
				out = append(out, AgentStreamEvent{
					Kind: AgentEventAssistantDelta,
					Text: txt,
				})
			}
		case "tool", "tool_call", "tool_use":
			name := firstString(su, "tool_name", "name")
			toolID := firstString(su, "step_id", "id")
			status := ""
			if ti, ok := su["tool_info"].(map[string]any); ok {
				if name == "" {
					name = firstString(ti, "name", "tool")
				}
				if params, ok := ti["parameters"].(map[string]any); ok {
					status = firstString(params, "CommandLine", "command", "Path", "path", "TargetFile", "query", "toolSummary")
				}
			}
			if state == "DONE" || state == "COMPLETED" || state == "FAILED" || state == "ERROR" {
				if status == "" {
					status = strings.ToLower(state)
				}
				out = append(out, AgentStreamEvent{
					Kind:       AgentEventToolEnd,
					ToolID:     toolID,
					ToolName:   name,
					ToolStatus: status,
					ToolFailed: state == "FAILED" || state == "ERROR",
				})
			} else {
				out = append(out, AgentStreamEvent{
					Kind:       AgentEventToolStart,
					ToolID:     toolID,
					ToolName:   name,
					ToolStatus: status,
				})
			}
		case "error":
			if msg := firstString(su, "error", "message", "text"); msg != "" {
				out = append(out, AgentStreamEvent{
					Kind: AgentEventError,
					Err:  errors.New(msg),
				})
			}
		}
		return out

	case "result", "turn.completed", "done":
		if resMap, ok := obj["result"].(map[string]any); ok {
			status := strings.ToUpper(strings.TrimSpace(firstString(resMap, "status")))
			if errMsg := firstString(resMap, "error", "error_message"); errMsg != "" {
				out = append(out, AgentStreamEvent{
					Kind: AgentEventError,
					Err:  errors.New(errMsg),
				})
				return out
			}
			if status != "" && status != "SUCCESS" && status != "OK" && status != "COMPLETED" {
				msg := firstString(resMap, "message", "response")
				if msg == "" {
					msg = "agent finished with status " + status
				}
				out = append(out, AgentStreamEvent{
					Kind: AgentEventError,
					Err:  errors.New(msg),
				})
				return out
			}
			if resp, ok := resMap["response"].(string); ok && strings.TrimSpace(resp) != "" {
				out = append(out, AgentStreamEvent{
					Kind:          AgentEventAssistantDelta,
					Text:          ensureTrailingNewline(resp),
					finalFallback: true,
				})
			}
			return out
		}
		if txt := firstString(obj, "result", "text", "output"); txt != "" {
			out = append(out, AgentStreamEvent{
				Kind:          AgentEventAssistantDelta,
				Text:          ensureTrailingNewline(txt),
				finalFallback: true,
			})
		}
		return out
	}

	// Обобщенный JSON-фоллбэк: если присутствует text/delta/content, передаем как текст ассистента.
	if txt := extractTextField(obj); txt != "" {
		out = append(out, AgentStreamEvent{
			Kind: AgentEventAssistantDelta,
			Text: txt,
		})
	}
	return out
}

func extractConversationID(obj map[string]any) string {
	if id := firstString(obj, "conversation_id", "conversationId", "session_id", "sessionId", "thread_id", "threadId"); id != "" {
		return id
	}
	for _, nestedKey := range []string{"session", "thread", "conversation", "step_update", "result"} {
		if m, ok := obj[nestedKey].(map[string]any); ok {
			if id := firstString(m, "id", "conversation_id", "session_id", "thread_id"); id != "" {
				return id
			}
		}
	}
	return ""
}

func extractTextField(obj map[string]any) string {
	if s := firstString(obj, "text", "delta"); s != "" {
		return s
	}
	if dm, ok := obj["delta"].(map[string]any); ok {
		if s := firstString(dm, "text", "content"); s != "" {
			return s
		}
	}
	if s, ok := obj["content"].(string); ok && s != "" {
		return s
	}
	if arr, ok := obj["content"].([]any); ok {
		var parts []string
		for _, el := range arr {
			if m, ok := el.(map[string]any); ok {
				if t := firstString(m, "text"); t != "" {
					parts = append(parts, t)
				}
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "")
		}
	}
	if msgMap, ok := obj["message"].(map[string]any); ok {
		return extractTextField(msgMap)
	}
	return ""
}

func extractContentBlocks(raw any) []AgentStreamEvent {
	switch v := raw.(type) {
	case string:
		if v == "" {
			return nil
		}
		return []AgentStreamEvent{{
			Kind: AgentEventAssistantDelta,
			Text: ensureTrailingNewline(v),
		}}
	case []any:
		var out []AgentStreamEvent
		for _, el := range v {
			m, ok := el.(map[string]any)
			if !ok {
				continue
			}
			bt := strings.ToLower(firstString(m, "type"))
			switch bt {
			case "tool_use", "tool_call":
				out = append(out, AgentStreamEvent{
					Kind:       AgentEventToolStart,
					ToolName:   firstString(m, "name", "tool"),
					ToolStatus: firstString(m, "status"),
				})
			case "tool_result":
				out = append(out, AgentStreamEvent{
					Kind:       AgentEventToolEnd,
					ToolName:   firstString(m, "name", "tool"),
					ToolStatus: "done",
				})
			default:
				if txt := firstString(m, "text"); txt != "" {
					out = append(out, AgentStreamEvent{
						Kind: AgentEventAssistantDelta,
						Text: ensureTrailingNewline(txt),
					})
				}
			}
		}
		return out
	}
	return nil
}

func firstString(obj map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := obj[k]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
	}
	return ""
}

func ensureTrailingNewline(s string) string {
	if s == "" || strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}
