package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBackupListLocalEmptyDir(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	var out bytes.Buffer
	cli := &CLI{out: &out}
	cmd := &BackupListCmd{Dir: t.TempDir(), JSON: true}
	if err := cmd.Run(cli); err != nil {
		t.Fatalf("BackupListCmd local failed: %v", err)
	}
	if strings.TrimSpace(out.String()) != "[]" {
		t.Fatalf("expected empty json array, got %q", out.String())
	}
}

func TestBackupCreateAndListViaServer(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/backups":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"manifest_path": "/var/lib/sdd/backups/ctx-pg-test.manifest.json",
				"manifest": map[string]any{
					"format_version": 1,
					"backup_id":      "ctx-pg-test",
					"database":       "context_hub",
					"schema_version": 24,
					"dump_file":      "ctx-pg-test.dump",
					"size_bytes":     123,
					"sha256":         strings.Repeat("a", 64),
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/backups":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": map[string]any{
					"backup_enabled": true,
					"backup_status":  "ok",
				},
				"backups": []any{},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var out bytes.Buffer
	cli := &CLI{URL: srv.URL, Token: "admin-tok", out: &out}

	if err := (&BackupCreateCmd{}).Run(cli); err != nil {
		t.Fatalf("BackupCreateCmd via server failed: %v", err)
	}
	if !strings.Contains(out.String(), "ctx-pg-test") {
		t.Fatalf("expected backup id in output, got %q", out.String())
	}

	out.Reset()
	if err := (&BackupListCmd{}).Run(cli); err != nil {
		t.Fatalf("BackupListCmd via server failed: %v", err)
	}
	if !strings.Contains(out.String(), "ok") {
		t.Fatalf("expected status ok in output, got %q", out.String())
	}
}
