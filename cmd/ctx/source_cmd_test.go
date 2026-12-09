package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/sources/localstore"
)

func TestSourceSearchShowAndAttachFailClosed(t *testing.T) {
	stateDir := t.TempDir()
	st, err := localstore.Open(stateDir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	cleanID := localstore.StableID("chat", "Команда RINT", "1", "Саша")
	_, _, err = st.Upsert(localstore.Item{
		ID:         cleanID,
		Source:     localstore.SourceAChat,
		Group:      "Команда RINT",
		Author:     "Саша",
		Title:      "Команда RINT",
		Body:       "Согласовали контракт BKI v2",
		Ref:        "group_chat",
		OccurredAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("Upsert clean: %v", err)
	}

	// 1. ctx source search
	var outBuf bytes.Buffer
	cli := &CLI{out: &outBuf, errOut: &outBuf}
	searchCmd := &SourceSearchCmd{Query: "BKI v2", Source: "achat", Since: "7d", Limit: 10, StateDir: stateDir}
	if err := searchCmd.Run(cli); err != nil {
		t.Fatalf("SourceSearchCmd: %v", err)
	}
	if !strings.Contains(outBuf.String(), cleanID) || !strings.Contains(outBuf.String(), "BKI v2") {
		t.Fatalf("unexpected search output: %s", outBuf.String())
	}

	// 2. ctx source show --json
	outBuf.Reset()
	showCmd := &SourceShowCmd{ID: cleanID, StateDir: stateDir, JSON: true}
	if err := showCmd.Run(cli); err != nil {
		t.Fatalf("SourceShowCmd: %v", err)
	}
	var shown localstore.Item
	if err := json.Unmarshal(outBuf.Bytes(), &shown); err != nil || shown.ID != cleanID {
		t.Fatalf("unexpected show json: %v %s", err, outBuf.String())
	}

	// 3. ctx source attach (clean item -> POST /api/v1/tasks/<id>/messages with audience=restricted)
	var gotPath string
	var gotPayload map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotPayload)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":{"id":"msg-1"}}`))
	}))
	defer ts.Close()

	outBuf.Reset()
	cli.URL = ts.URL
	cli.Token = "test-tok"
	attachCmd := &SourceAttachCmd{ID: cleanID, Task: "task-42", Audience: "restricted", StateDir: stateDir}
	if err := attachCmd.Run(cli); err != nil {
		t.Fatalf("SourceAttachCmd clean: %v", err)
	}
	if gotPath != "/api/v1/tasks/task-42/messages" || gotPayload["audience"] != "restricted" {
		t.Fatalf("unexpected attach request path=%q payload=%+v", gotPath, gotPayload)
	}

	// 4. Fail-closed secret check: write an unredacted secret directly into archive file and verify attach blocks it without HTTP call.
	secretID := "mail:deadbeef00001111"
	secretLine, _ := json.Marshal(localstore.Item{
		ID:         secretID,
		Source:     localstore.SourceOWA,
		Author:     "Dev",
		Title:      "Leaked",
		Body:       "token: ghp_" + "1a2B3c4D5e6F7g8H9i0J1k2L3m4N5o6P7q8R",
		OccurredAt: time.Now().UTC(),
	})
	owaDir := filepath.Join(stateDir, localstore.SourceOWA)
	_ = os.MkdirAll(owaDir, 0o700)
	_ = os.WriteFile(filepath.Join(owaDir, time.Now().UTC().Format("2006-01")+".jsonl"), append(secretLine, '\n'), 0o600)

	gotPath = ""
	attachSecret := &SourceAttachCmd{ID: secretID, Task: "task-42", Audience: "restricted", StateDir: stateDir}
	if err := attachSecret.Run(cli); err == nil || !strings.Contains(err.Error(), "fail-closed") {
		t.Fatalf("expected fail-closed secret error, got %v", err)
	}
	if gotPath != "" {
		t.Fatalf("secret attach must not send HTTP request to control-plane, got path=%q", gotPath)
	}
}
