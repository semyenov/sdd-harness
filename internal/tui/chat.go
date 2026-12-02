package tui

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

type chatState struct {
	composer      textarea.Model
	entries       []chatEntry
	turn          *agentTurn
	status        string
	conversations map[string]string
	follow        bool
}

type chatEntry struct {
	role string
	text string
}

type agentTurn struct {
	agent    string
	prompt   string
	cancel   context.CancelFunc
	stopping bool
	stream   *ctxclient.AgentTurnStream
}

type startedTurn struct {
	task   *taskState
	turn   *agentTurn
	stream *ctxclient.AgentTurnStream
	err    error
}

type nextTurnEvent struct {
	task  *taskState
	turn  *agentTurn
	event ctxclient.AgentStreamEvent
	open  bool
}

func newChat() chatState {
	composer := textarea.New()
	composer.Prompt = ""
	composer.ShowLineNumbers = false
	composer.Placeholder = "Message the agent"
	composer.CharLimit = 20000
	composer.SetHeight(3)
	return chatState{composer: composer, conversations: make(map[string]string), follow: true}
}

func (a *App) resizeComposer() {
	if task := a.activeTask(); task != nil {
		task.chat.composer.SetWidth(max(8, a.detailWidth()-2))
		if a.height < 18 {
			task.chat.composer.SetHeight(1)
		} else {
			task.chat.composer.SetHeight(3)
		}
	}
}

func (a *App) runningAgent(dir string) bool {
	for _, task := range a.states {
		if task.item.WorkDir == dir && task.chat.turn != nil {
			return true
		}
	}
	return false
}

func (a *App) selectAgent() tea.Cmd {
	return a.showForm("Default agent", &form{
		fields:  []field{selectField("Agent", choices("agy", "codex", "pigo"), a.cfg.DefaultAgent)},
		confirm: "Save default agent",
		submit: func(v []string) tea.Cmd {
			agent := v[0]
			return a.operate("preferences", "Save default agent", 10*time.Second, func(context.Context) (func(*App) tea.Cmd, error) {
				prefs, err := ctxclient.LoadUserConfig()
				if err != nil {
					return nil, err
				}
				prefs.DefaultAgent = agent
				if err := ctxclient.SaveUserConfig(prefs); err != nil {
					return nil, err
				}
				return func(a *App) tea.Cmd {
					a.cfg.DefaultAgent = agent
					return nil
				}, nil
			})
		},
	})
}

func (a *App) sendPrompt(s *taskState) tea.Cmd {
	prompt := strings.TrimSpace(s.chat.composer.Value())
	if prompt == "" {
		a.inform("Enter a message.")
		return a.focus("composer")
	}
	if a.pending[s.item.WorkDir] {
		a.inform("Wait for the current worktree operation to finish.")
		return nil
	}
	if a.runningAgent(s.item.WorkDir) {
		a.inform("An agent is already working in this directory.")
		return nil
	}
	agent := a.cfg.DefaultAgent
	ctx, cancel := context.WithCancel(a.ctx)
	turn := &agentTurn{agent: agent, prompt: prompt, cancel: cancel}
	s.chat.composer.Blur()
	s.chat.turn, s.chat.status, s.chat.follow = turn, "Starting "+agent+"...", true
	a.focus("stop-turn")
	options := ctxclient.AgentTurnOptions{
		Agent: agent, AgentBin: a.cfg.AgentBin, WorkDir: s.item.WorkDir,
		Prompt: prompt, ConversationOwner: s.item.ID + "::" + agent,
		ConversationID: s.chat.conversations[agent], SockPath: a.cfg.SockPath,
		ControlPlaneURL: a.cfg.ControlPlaneURL, Token: a.cfg.Token, HarnessDBin: a.cfg.HarnessDBin,
		HookBin: a.cfg.HookBin, NoAutoStart: a.cfg.NoAutoDaemon,
	}
	start := a.cfg.StartAgentTurn
	if start == nil {
		start = ctxclient.StartAgentTurn
	}
	return func() tea.Msg {
		if options.ConversationID == "" {
			if session, err := ctxclient.LoadSessionBinding(options.WorkDir); err == nil && session.AgentConversationOwner == options.ConversationOwner {
				options.ConversationID = session.AgentConversationID
			}
		}
		stream, err := start(ctx, options)
		if ctx.Err() != nil && stream != nil && stream.Cancel != nil {
			stream.Cancel()
		}
		return startedTurn{s, turn, stream, err}
	}
}

func (a *App) stopTurn(s *taskState) tea.Cmd {
	turn := s.chat.turn
	if turn == nil || turn.stopping {
		return nil
	}
	turn.stopping = true
	s.chat.status = "Stopping " + turn.agent + "..."
	turn.cancel()
	if turn.stream != nil && turn.stream.Cancel != nil {
		turn.stream.Cancel()
	}
	return nil
}

func (a *App) receiveStartedTurn(m startedTurn) tea.Cmd {
	s, turn := m.task, m.turn
	if s.chat.turn != turn {
		if m.stream != nil && m.stream.Cancel != nil {
			m.stream.Cancel()
		}
		return nil
	}
	if m.err != nil || m.stream == nil || m.stream.Events == nil {
		message := "Agent stream unavailable"
		if m.err != nil {
			message = "Unable to start agent: " + a.safe(m.err.Error())
		}
		return a.finishTurn(s, turn, message)
	}
	turn.stream = m.stream
	if turn.stopping {
		if m.stream.Cancel != nil {
			m.stream.Cancel()
		}
	} else {
		s.chat.status = turn.agent + " is responding"
	}
	s.chat.composer.Reset()
	s.chat.append("You", a.safe(turn.prompt))
	return a.waitTurn(s, turn)
}

func (a *App) waitTurn(s *taskState, turn *agentTurn) tea.Cmd {
	events := turn.stream.Events
	return func() tea.Msg {
		select {
		case event, open := <-events:
			return nextTurnEvent{s, turn, event, open}
		case <-a.ctx.Done():
			return nil
		}
	}
}

func (a *App) receiveTurnEvent(m nextTurnEvent) tea.Cmd {
	s, turn := m.task, m.turn
	if s.chat.turn != turn {
		return nil
	}
	if !m.open {
		return a.finishTurn(s, turn, "Agent stream ended")
	}
	event := m.event
	if event.ConversationID != "" {
		s.chat.conversations[turn.agent] = event.ConversationID
	}
	switch event.Kind {
	case ctxclient.AgentEventAssistantDelta:
		if event.Text != "" {
			if n := len(s.chat.entries); n > 0 && s.chat.entries[n-1].role == turn.agent {
				entry := &s.chat.entries[n-1]
				entry.text += a.safe(event.Text)
				if len(entry.text) > 160*1024 {
					entry.text = "[Earlier output omitted]\n" + entry.text[len(entry.text)-128*1024:]
				}
			} else {
				s.chat.append(turn.agent, a.safe(event.Text))
			}
		}
	case ctxclient.AgentEventToolStart, ctxclient.AgentEventToolEnd:
		if !turn.stopping && event.ToolName != "" {
			s.chat.status = strings.TrimSpace("Tool: " + a.safe(event.ToolName) + " " + a.safe(event.ToolStatus))
		}
	case ctxclient.AgentEventError:
		if event.Err != nil {
			s.chat.append("Agent error", a.safe(event.Err.Error()))
		}
	case ctxclient.AgentEventDone:
		message := "Response complete"
		if event.Err != nil {
			message = "Agent stopped: " + a.safe(event.Err.Error())
		} else if event.ExitCode != 0 {
			message = fmt.Sprintf("Agent exited with code %d", event.ExitCode)
		}
		return a.finishTurn(s, turn, message)
	}
	return a.waitTurn(s, turn)
}

func (c *chatState) append(role, text string) {
	c.entries = append(c.entries, chatEntry{role, text})
	if len(c.entries) > 200 {
		c.entries = append([]chatEntry(nil), c.entries[len(c.entries)-180:]...)
	}
}

func (a *App) finishTurn(s *taskState, turn *agentTurn, message string) tea.Cmd {
	turn.cancel()
	s.chat.turn, s.chat.status = nil, message
	if turn.stopping {
		s.chat.status = "Turn stopped"
	}
	if a.active == s.item.ID && a.currentPage() == nil && a.rootFocus == "stop-turn" {
		return tea.Batch(a.focus("composer"), a.reload(s))
	}
	return a.reload(s)
}

type externalAgentReady struct {
	task *taskState
	path string
	cmd  *exec.Cmd
	err  error
}

func (a *App) openExternal(s *taskState) tea.Cmd {
	dir := s.item.WorkDir
	if a.runningAgent(dir) {
		a.inform("Stop the agent turn before opening an external terminal for this worktree.")
		return nil
	}
	if a.pending[dir] {
		a.inform("An operation is already running for this worktree.")
		return nil
	}
	a.pending[dir] = true
	a.inform("Preparing the agent terminal...")
	cfg := a.cfg
	return func() tea.Msg {
		cmd, err := ctxclient.BuildAgentCommand(ctxclient.AgentLaunchOptions{
			Agent: cfg.DefaultAgent, WorkDir: dir, SockPath: cfg.SockPath, ControlPlaneURL: cfg.ControlPlaneURL,
			Token: cfg.Token, HarnessDBin: cfg.HarnessDBin, HookBin: cfg.HookBin, NoAutoStart: cfg.NoAutoDaemon,
		})
		return externalAgentReady{s, dir, cmd, err}
	}
}

func (a *App) receiveExternalAgent(m externalAgentReady) tea.Cmd {
	if m.err != nil || a.active != m.task.item.ID || a.currentPage() != nil {
		delete(a.pending, m.path)
		if m.err != nil {
			m.task.message = a.safe(m.err.Error())
		}
		return nil
	}
	execFn := a.cfg.ExecProcess
	if execFn == nil {
		execFn = tea.ExecProcess
	}
	return execFn(m.cmd, func(err error) tea.Msg {
		return operationResult{key: m.path, title: "Agent terminal", err: err, apply: func(a *App) tea.Cmd {
			return a.reload(m.task)
		}}
	})
}
