package ctxclient

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteWorktreeHooksAgySchema(t *testing.T) {
	repo := initOneCmdTestRepo(t, "main", true)
	if err := WriteWorktreeHooks(repo, "agy", "/usr/local/bin/ctx", "/tmp/daemon.sock"); err != nil {
		t.Fatalf("WriteWorktreeHooks(agy): %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(repo, ".agents", "hooks.json"))
	if err != nil {
		t.Fatalf("read .agents/hooks.json: %v", err)
	}
	if err := validateAgyHooksSchema(raw); err != nil {
		t.Fatalf("WriteWorktreeHooks(agy) .agents/hooks.json failed Antigravity CLI schema check: %v\n%s", err, string(raw))
	}
}
