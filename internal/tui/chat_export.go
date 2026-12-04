package tui

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type exportedChatEntry struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type exportedChat struct {
	TaskID     string              `json:"task_id"`
	Worktree   string              `json:"worktree"`
	Draft      string              `json:"draft"`
	Transcript []exportedChatEntry `json:"transcript"`
}

func (a *App) exportChatForm(s *taskState) tea.Cmd {
	return a.showForm("Export chat", &form{
		fields:  []field{textField("New private file path", "")},
		confirm: "Export chat",
		preview: func([]string) string {
			return "Warning: draft and transcript may contain secrets. A file inside a Git repository or worktree may be committed or shared, even with private permissions; choose a safe location outside Git. Export creates a new private local file; store and handle it securely. The task's .context/session.json contains sensitive conversation references, not a transcript. History recovery is not guaranteed; already lost in-memory content cannot be recovered."
		},
		submit: func(values []string) tea.Cmd {
			path := strings.TrimSpace(values[0])
			if path == "" {
				a.inform("Enter a new file path.")
				return nil
			}
			if !filepath.IsAbs(path) {
				path = filepath.Join(a.launchDir, path)
			}
			data := exportedChat{TaskID: s.item.ID, Worktree: s.item.WorkDir, Draft: s.chat.composer.Value(), Transcript: make([]exportedChatEntry, 0, len(s.chat.entries))}
			for _, entry := range s.chat.entries {
				data.Transcript = append(data.Transcript, exportedChatEntry{Role: entry.role, Text: entry.text})
			}
			if err := writeChatExport(path, data); err != nil {
				a.inform("Export failed: " + err.Error())
				return nil
			}
			a.back()
			a.inform("Chat exported to private file: " + path)
			return nil
		},
	})
}

func writeChatExport(path string, data exportedChat) error {
	content, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	content = append(content, '\n')
	n, err := file.Write(content)
	if err == nil && n != len(content) {
		err = io.ErrShortWrite
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("%w; an incomplete private file may remain at the selected path; inspect it before removing it", err)
	}
	return nil
}
