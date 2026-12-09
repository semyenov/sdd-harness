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

	"github.com/google/uuid"
)

func TestTieredGatesAndAnnotationsCLI(t *testing.T) {
	taskID := uuid.NewString()
	pageID := uuid.NewString()
	var lastPageCreate map[string]any
	var lastPageListQuery string
	var lastMailPost map[string]any
	var lastInboxQuery string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/pages":
			_ = json.NewDecoder(r.Body).Decode(&lastPageCreate)
			g, _ := lastPageCreate["gate_level"].(string)
			if g == "" {
				g = "L2"
			}
			_, _ = w.Write([]byte(`{"page":{"id":"` + pageID + `","gate_level":"` + g + `","content_sha256":"abc","status":"open"},"page_path":"/pages/` + pageID + `"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/pages":
			lastPageListQuery = r.URL.RawQuery
			_, _ = w.Write([]byte(`{"pages":[{"id":"` + pageID + `","gate_level":"L3","status":"open"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/pages/"+pageID:
			_, _ = w.Write([]byte(`{"page":{"id":"` + pageID + `","gate_level":"L3","status":"answered","response":{"actor_id":"admin-1","selected_ids":["A"],"annotations":[{"file_path":"internal/api/server.go","line_range":"10-15","requirement_ref":"R3","comment":"Поправить тест"}]}},"page_path":"/pages/` + pageID + `"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tasks/"+taskID+"/messages":
			_ = json.NewDecoder(r.Body).Decode(&lastMailPost)
			_, _ = w.Write([]byte(`{"message":{"id":"m1","kind":"status_note"},"thread_path":"/tasks/` + taskID + `","message_path":"/tasks/` + taskID + `#msg-m1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/inbox":
			lastInboxQuery = r.URL.RawQuery
			_, _ = w.Write([]byte(`{"actor_id":"dev-1","scope":"mine","items":[{"item_type":"action_page","id":"` + pageID + `","title":"L3 Escalation","url_path":"/pages/` + pageID + `","audience":"team","gate_level":"L3","status":"open"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 1. ctx agent page create --gate L1
	var out, errOut bytes.Buffer
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "tok",
		"agent", "page", "create",
		"--gate", "L1",
		"--title", "Уточнение",
		"--body", "Выбрать формат?",
		"--mode", "single",
		"--option", "A:Да",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("page create --gate L1: %v (stderr=%s)", err, errOut.String())
	}
	if lastPageCreate["gate_level"] != "L1" || !strings.Contains(out.String(), `"gate_level":"L1"`) {
		t.Fatalf("expected gate_level=L1 in request and output, req=%+v out=%s", lastPageCreate, out.String())
	}

	// 1b. --input-file с нижним регистром "gate_level": "l3" нормализуется в "L3" и не затирается!
	inFile := filepath.Join(t.TempDir(), "page.json")
	_ = os.WriteFile(inFile, []byte(`{"title":"From file","body_markdown":"Body","mode":"single","gate_level":"l3","options":[{"id":"A","label":"OK"}]}`), 0o600)
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "page", "create", "--input-file", inFile}, nil, &out, &errOut); err != nil {
		t.Fatalf("page create --input-file l3: %v (stderr=%s)", err, errOut.String())
	}
	if lastPageCreate["gate_level"] != "L3" {
		t.Fatalf("expected normalized gate_level=L3 from input-file, got %+v", lastPageCreate)
	}

	// 1c. Некорректный --gate возвращает ошибку.
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "page", "create", "--gate", "L9", "--title", "X", "--body", "B", "--option", "A:OK"}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected error on invalid --gate L9")
	}

	// 1d. ctx agent page list --gate L3
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "tok", "agent", "page", "list", "--gate", "L3"}, nil, &out, &errOut); err != nil {
		t.Fatalf("page list --gate L3: %v", err)
	}
	if !strings.Contains(lastPageListQuery, "gate_level=L3") {
		t.Fatalf("expected gate_level=L3 query, got %q", lastPageListQuery)
	}

	// 2. ctx agent mail post --kind status_note и ctx agent mail send --kind status_note
	for _, verb := range []string{"post", "send"} {
		out.Reset()
		errOut.Reset()
		lastMailPost = nil
		if err := runCLI([]string{
			"--url", srv.URL, "--token", "tok",
			"agent", "mail", verb,
			"--task-id", taskID,
			"--kind", "status_note",
			"--body", "L0 FYI status",
		}, nil, &out, &errOut); err != nil {
			t.Fatalf("mail %s --kind status_note: %v (stderr=%s)", verb, err, errOut.String())
		}
		if lastMailPost["kind"] != "status_note" {
			t.Fatalf("expected kind=status_note for %s, got %+v", verb, lastMailPost)
		}
	}

	// 3. ctx agent mail inbox --gate L3
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "tok",
		"agent", "mail", "inbox", "--gate", "L3",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("mail inbox --gate L3: %v (stderr=%s)", err, errOut.String())
	}
	if !strings.Contains(lastInboxQuery, "gate=L3") || !strings.Contains(out.String(), `"gate_level":"L3"`) {
		t.Fatalf("expected gate=L3 query and gate_level output, q=%q out=%s", lastInboxQuery, out.String())
	}

	// 4. ctx agent page get возвращает annotations[] и gate_level.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "tok",
		"agent", "page", "get", "--id", pageID,
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("page get: %v (stderr=%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "Поправить тест") || !strings.Contains(out.String(), `"gate_level":"L3"`) {
		t.Fatalf("expected annotations and gate_level in page get output, got: %s", out.String())
	}
}
