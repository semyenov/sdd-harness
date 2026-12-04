package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

func TestChatExportOptInAndPrivate(t *testing.T) {
	dir := t.TempDir()
	a := NewApp(Config{RepoDir: dir})
	defer a.Close()
	s := &taskState{item: ctxclient.WorkspaceTaskItem{ID: "task", WorkDir: dir}, chat: newChat()}
	a.states["task"] = s
	a.active = "task"
	a.listOnly = false
	s.chat.composer.SetValue("private draft")
	s.chat.append("You", "private prompt")
	s.chat.append("Agent", "response")
	session := filepath.Join(dir, ".context", "session.json")
	if err := os.Mkdir(filepath.Dir(session), 0700); err != nil {
		t.Fatal(err)
	}
	original := []byte(`{"agent_conversation_id":"secret-reference"}`)
	if err := os.WriteFile(session, original, 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "export.json")
	commandNamed(t, a, "Export Chat")
	if !strings.Contains(content(a), "may contain secrets") || !strings.Contains(content(a), "committed or shared") {
		t.Fatal("missing warning")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("export occurred before consent: %v", err)
	}
	a.currentPage().form.fields[0].input.SetValue(path)
	activateControl(t, a, "submit")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("permissions: %v", info.Mode())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got exportedChat
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.TaskID != "task" || got.Worktree != dir || got.Draft != "private draft" || len(got.Transcript) != 2 || got.Transcript[0].Text != "private prompt" {
		t.Fatalf("wrong export: %+v", got)
	}
	if strings.Contains(string(raw), "secret-reference") || strings.Contains(content(a), "private prompt") {
		t.Fatal("unexpected disclosure")
	}
	after, err := os.ReadFile(session)
	if err != nil || string(after) != string(original) {
		t.Fatalf("session changed: %s %v", after, err)
	}
	if s.chat.composer.Value() != "private draft" || len(s.chat.entries) != 2 {
		t.Fatal("chat changed")
	}
}

func TestChatExportRemainsBoundToTaskOnSwitch(t *testing.T) {
	dir := t.TempDir()
	a := NewApp(Config{RepoDir: dir})
	defer a.Close()
	first := &taskState{item: ctxclient.WorkspaceTaskItem{ID: "first", WorkDir: filepath.Join(dir, "first")}, chat: newChat()}
	second := &taskState{item: ctxclient.WorkspaceTaskItem{ID: "second", WorkDir: filepath.Join(dir, "second")}, chat: newChat()}
	first.chat.composer.SetValue("first draft")
	first.chat.append("You", "first transcript")
	second.chat.composer.SetValue("second draft")
	second.chat.append("You", "second transcript")
	a.states["first"], a.states["second"] = first, second
	a.active = "first"
	a.listOnly = false
	commandNamed(t, a, "Export Chat")
	path := filepath.Join(dir, "export.json")
	a.currentPage().form.fields[0].input.SetValue(path)
	a.active = "second"
	activateControl(t, a, "submit")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got exportedChat
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.TaskID != "first" || got.Worktree != first.item.WorkDir || got.Draft != "first draft" || len(got.Transcript) != 1 || got.Transcript[0].Text != "first transcript" {
		t.Fatalf("export mixed tasks: %+v", got)
	}
	if second.chat.composer.Value() != "second draft" || second.chat.entries[0].text != "second transcript" {
		t.Fatal("other task changed")
	}
}

func TestChatExportNoOverwriteOrSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "existing")
	if err := os.WriteFile(target, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{target, link} {
		if err := writeChatExport(path, exportedChat{Draft: "secret"}); err == nil {
			t.Fatalf("overwrote %s", path)
		}
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "original" {
		t.Fatalf("target changed: %q %v", data, err)
	}
}
