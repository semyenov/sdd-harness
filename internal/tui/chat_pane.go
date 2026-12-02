package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

// ChatEntry represents one rendered turn or tool status line in a task's embedded chat thread.
type ChatEntry struct {
	Role       string // user | assistant | tool | error | system
	Text       string
	ToolName   string
	ToolStatus string
}

// TaskChatState holds per-task embedded agent conversation history and live streaming state.
type TaskChatState struct {
	WorkDir        string
	Agent          string
	ConversationID string
	Entries        []ChatEntry
	Running        bool
	StatusText     string
	Cancel         context.CancelFunc
	Events         <-chan ctxclient.AgentStreamEvent
}

type agentTurnStartedMsg struct {
	workDir string
	agent   string
	stream  *ctxclient.AgentTurnStream
	err     error
}

type agentStreamEventMsg struct {
	workDir string
	event   ctxclient.AgentStreamEvent
}

func (a *App) chatStateFor(workDir string) *TaskChatState {
	key := canonicalizePath(workDir)
	if a.chatThreads == nil {
		a.chatThreads = make(map[string]*TaskChatState)
	}
	st, ok := a.chatThreads[key]
	if !ok {
		st = &TaskChatState{
			WorkDir: key,
			Agent:   a.defaultAgent(),
		}
		if sess, err := ctxclient.LoadSessionBinding(key); err == nil && sess != nil {
			st.ConversationID = strings.TrimSpace(sess.AgentConversationID)
		}
		a.chatThreads[key] = st
	} else if st.ConversationID == "" {
		if sess, err := ctxclient.LoadSessionBinding(key); err == nil && sess != nil {
			st.ConversationID = strings.TrimSpace(sess.AgentConversationID)
		}
	}
	return st
}

func (a *App) activeChatState() *TaskChatState {
	return a.chatStateFor(a.activeWorktree)
}

func (a *App) isTaskRunning(workDir string) bool {
	if a.chatThreads == nil {
		return false
	}
	st, ok := a.chatThreads[canonicalizePath(workDir)]
	return ok && st.Running
}

func (a *App) closeAllAgentTurns() {
	for _, st := range a.chatThreads {
		if st != nil && st.Cancel != nil {
			st.Cancel()
			st.Cancel = nil
			st.Running = false
		}
	}
}

func waitAgentEventCmd(workDir string, ch <-chan ctxclient.AgentStreamEvent) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return agentStreamEventMsg{
				workDir: workDir,
				event: ctxclient.AgentStreamEvent{
					Kind: ctxclient.AgentEventDone,
				},
			}
		}
		return agentStreamEventMsg{
			workDir: workDir,
			event:   ev,
		}
	}
}

func (a *App) submitChatPrompt(rawPrompt string) tea.Cmd {
	prompt := strings.TrimSpace(rawPrompt)
	if prompt == "" {
		return nil
	}
	workDir := canonicalizePath(a.activeWorktree)
	st := a.chatStateFor(workDir)
	if st.Running {
		a.setToast(ToastKindInfo, "Agent turn already running for this task (Esc or Ctrl+X to cancel)")
		return nil
	}
	agent := a.defaultAgent()
	st.Agent = agent
	st.Running = true
	st.StatusText = fmt.Sprintf("Starting %s...", agent)
	st.Entries = append(st.Entries, ChatEntry{
		Role: "user",
		Text: prompt,
	})
	a.chatInput.SetValue("")
	a.syncChatViewport(true)

	startFn := a.cfg.StartAgentTurn
	if startFn == nil {
		startFn = ctxclient.StartAgentTurn
	}
	opts := ctxclient.AgentTurnOptions{
		Agent:           agent,
		AgentBin:        a.cfg.AgentBin,
		WorkDir:         workDir,
		Prompt:          prompt,
		ConversationID:  st.ConversationID,
		SockPath:        a.cfg.SockPath,
		ControlPlaneURL: a.cfg.ControlPlaneURL,
		Token:           a.cfg.Token,
		HarnessDBin:     a.cfg.HarnessDBin,
		HookBin:         a.cfg.HookBin,
		NoAutoStart:     a.cfg.NoAutoDaemon,
	}

	return func() tea.Msg {
		stream, err := startFn(context.Background(), opts)
		return agentTurnStartedMsg{
			workDir: workDir,
			agent:   agent,
			stream:  stream,
			err:     err,
		}
	}
}

func (a *App) cancelActiveChatTurn() bool {
	st := a.activeChatState()
	if st == nil || !st.Running {
		return false
	}
	if st.Cancel != nil {
		st.Cancel()
	}
	st.StatusText = "Cancelling..."
	a.setToast(ToastKindInfo, "Cancelled active agent turn")
	a.syncChatViewport(false)
	return true
}

func (a *App) handleAgentTurnStarted(msg agentTurnStartedMsg) tea.Cmd {
	st := a.chatStateFor(msg.workDir)
	if msg.err != nil {
		st.Running = false
		st.Cancel = nil
		st.Events = nil
		errText := a.redactSecrets(msg.err.Error())
		st.StatusText = "Error"
		st.Entries = append(st.Entries, ChatEntry{
			Role: "error",
			Text: errText,
		})
		a.setToast(ToastKindError, fmt.Sprintf("Agent %s failed: %s", msg.agent, errText))
		if samePath(msg.workDir, a.activeWorktree) {
			a.syncChatViewport(true)
		}
		return nil
	}
	st.Cancel = msg.stream.Cancel
	st.Events = msg.stream.Events
	st.StatusText = fmt.Sprintf("Streaming (%s)...", msg.agent)
	if samePath(msg.workDir, a.activeWorktree) {
		a.syncChatViewport(true)
	}
	return waitAgentEventCmd(msg.workDir, msg.stream.Events)
}

func (a *App) handleAgentStreamEvent(msg agentStreamEventMsg) tea.Cmd {
	st := a.chatStateFor(msg.workDir)
	ev := msg.event

	switch ev.Kind {
	case ctxclient.AgentEventSession:
		if id := strings.TrimSpace(ev.ConversationID); id != "" {
			st.ConversationID = id
			_ = ctxclient.PersistAgentConversationID(msg.workDir, id)
		}

	case ctxclient.AgentEventAssistantDelta:
		chunk := a.redactSecrets(ev.Text)
		if chunk != "" {
			if n := len(st.Entries); n > 0 && st.Entries[n-1].Role == "assistant" {
				st.Entries[n-1].Text += chunk
			} else {
				st.Entries = append(st.Entries, ChatEntry{
					Role: "assistant",
					Text: chunk,
				})
			}
		}
		st.StatusText = fmt.Sprintf("Streaming (%s)...", st.Agent)

	case ctxclient.AgentEventToolStart:
		name := ev.ToolName
		if name == "" {
			name = "tool"
		}
		status := a.redactSecrets(ev.ToolStatus)
		st.StatusText = "Running tool: " + name
		st.Entries = append(st.Entries, ChatEntry{
			Role:       "tool",
			ToolName:   name,
			ToolStatus: status,
			Text:       "running",
		})

	case ctxclient.AgentEventToolEnd:
		name := ev.ToolName
		if name == "" {
			name = "tool"
		}
		status := a.redactSecrets(ev.ToolStatus)
		if status == "" {
			status = "done"
		}
		updated := false
		for i := len(st.Entries) - 1; i >= 0; i-- {
			if st.Entries[i].Role == "tool" && st.Entries[i].ToolName == name && st.Entries[i].Text == "running" {
				st.Entries[i].Text = status
				updated = true
				break
			}
		}
		if !updated {
			st.Entries = append(st.Entries, ChatEntry{
				Role:       "tool",
				ToolName:   name,
				ToolStatus: status,
				Text:       status,
			})
		}
		st.StatusText = fmt.Sprintf("Streaming (%s)...", st.Agent)

	case ctxclient.AgentEventError:
		errText := "agent error"
		if ev.Err != nil {
			errText = a.redactSecrets(ev.Err.Error())
		}
		st.Entries = append(st.Entries, ChatEntry{
			Role: "error",
			Text: errText,
		})

	case ctxclient.AgentEventDone:
		st.Running = false
		st.Cancel = nil
		st.Events = nil
		if id := strings.TrimSpace(ev.ConversationID); id != "" {
			st.ConversationID = id
			_ = ctxclient.PersistAgentConversationID(msg.workDir, id)
		}
		switch {
		case ev.Err == nil:
			st.StatusText = "Ready"
			a.setToast(ToastKindSuccess, fmt.Sprintf("Agent %s turn completed -- refreshed workspace", st.Agent))
		case errors.Is(ev.Err, context.Canceled):
			st.StatusText = "Cancelled"
			st.Entries = append(st.Entries, ChatEntry{
				Role: "system",
				Text: "Turn cancelled.",
			})
		default:
			errText := a.redactSecrets(ev.Err.Error())
			st.StatusText = "Error"
			st.Entries = append(st.Entries, ChatEntry{
				Role: "error",
				Text: errText,
			})
			a.setToast(ToastKindError, fmt.Sprintf("Agent %s exited with error: %s", st.Agent, errText))
		}
		if samePath(msg.workDir, a.activeWorktree) {
			a.syncChatViewport(true)
		}
		return a.cmdRefreshActiveTask()
	}

	if samePath(msg.workDir, a.activeWorktree) {
		a.syncChatViewport(true)
	}
	if st.Running && st.Events != nil {
		return waitAgentEventCmd(msg.workDir, st.Events)
	}
	return nil
}

func (a *App) redactSecrets(text string) string {
	if tok := strings.TrimSpace(a.cfg.Token); tok != "" {
		text = strings.ReplaceAll(text, tok, "[REDACTED]")
	}
	return text
}

func (a *App) syncChatViewport(scrollToBottom bool) {
	a.resizeChatViewport()
	st := a.activeChatState()
	content := a.renderChatTranscript(st, max(24, a.chatVP.Width()-2))
	a.chatVP.SetContent(content)
	if scrollToBottom {
		a.chatVP.GotoBottom()
	}
}

func (a *App) renderChatTranscript(st *TaskChatState, width int) string {
	if st == nil || len(st.Entries) == 0 {
		task := a.activeWorkspaceTask()
		hint := "Type a prompt below and press Enter to chat with " + a.defaultAgent() + " inside this TUI."
		var b strings.Builder
		b.WriteString(a.theme.SectionTitle.Render("Embedded Agent Chat") + "\n\n")
		b.WriteString(a.theme.MutedText.Render(hint) + "\n")
		if task != nil {
			b.WriteString(a.theme.MutedText.Render(fmt.Sprintf("Task: %s  Repo: %s (%s)  Stage: %s", task.Title, task.RepoName, task.RepoRole, task.Stage)) + "\n")
			if task.TaskKey != "" {
				b.WriteString(a.theme.MutedText.Render("Linked Task Key: "+task.TaskKey) + "\n")
			}
		}
		b.WriteString("\n" + a.theme.MutedText.Render("Hooks and MCP servers are wired automatically. Switch to Spec & Tasks or Files & Checks anytime without interrupting a running turn."))
		return b.String()
	}

	var blocks []string
	for _, entry := range st.Entries {
		switch entry.Role {
		case "user":
			header := a.theme.BadgeInfo.Render("You")
			blocks = append(blocks, header+"\n"+wrapParagraph(entry.Text, width))
		case "assistant":
			header := a.theme.SectionTitle.Render("Agent (" + st.Agent + ")")
			body := strings.TrimRight(entry.Text, "\n")
			blocks = append(blocks, header+"\n"+wrapParagraph(body, width))
		case "tool":
			badge := a.theme.BadgeWarn.Render("[tool]")
			if entry.Text != "running" {
				badge = a.theme.BadgeOK.Render("[tool]")
			}
			line := fmt.Sprintf("%s %s", badge, entry.ToolName)
			if entry.ToolStatus != "" && entry.ToolStatus != entry.Text {
				line += " " + a.theme.MutedText.Render(truncateStr(entry.ToolStatus, max(12, width-len(entry.ToolName)-16)))
			}
			if entry.Text != "" {
				line += " -- " + a.theme.MutedText.Render(entry.Text)
			}
			blocks = append(blocks, line)
		case "error":
			blocks = append(blocks, a.theme.BadgeDanger.Render("Error: ")+wrapParagraph(entry.Text, max(16, width-8)))
		default:
			blocks = append(blocks, a.theme.MutedText.Render(entry.Text))
		}
	}
	if st.Running {
		blocks = append(blocks, a.spinner.View()+" "+a.theme.MutedText.Render(st.StatusText))
	}
	return strings.Join(blocks, "\n\n")
}

func wrapParagraph(text string, width int) string {
	if width <= 10 || text == "" {
		return text
	}
	var out []string
	for _, rawLine := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if len([]rune(rawLine)) <= width {
			out = append(out, rawLine)
			continue
		}
		words := strings.Fields(rawLine)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		cur := words[0]
		for _, w := range words[1:] {
			if len([]rune(cur))+1+len([]rune(w)) > width {
				out = append(out, cur)
				cur = w
			} else {
				cur += " " + w
			}
		}
		out = append(out, cur)
	}
	return strings.Join(out, "\n")
}
