package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alecthomas/kong"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
)

func TestOVCLIAgentReadOnlyAndOperatorReindex(t *testing.T) {
	var gotReindexReq ctxclient.OpenVikingReindexRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/openviking/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"configured":         true,
				"observer_supported": true,
				"healthy":            true,
				"models_ok":          true,
				"vikingdb_ok":        true,
				"queue_pending":      2,
				"queue_errors":       0,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/openviking/consistency":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"uri":         r.URL.Query().Get("uri"),
				"consistent":  true,
				"issue_count": 0,
				"summary":     "ok",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/openviking/reindex":
			_ = json.NewDecoder(r.Body).Decode(&gotReindexReq)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"uri":     gotReindexReq.URI,
				"task_id": "reidx-cli-1",
				"status":  "queued",
				"queued":  true,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	runCLI := func(args ...string) (string, error) {
		var out bytes.Buffer
		var cli CLI
		cli.out = &out
		cli.errOut = &out
		parser, err := kong.New(&cli, kong.Name("ctx"), kong.Writers(&out, &out), kong.Exit(func(int) {}))
		if err != nil {
			t.Fatalf("kong.New: %v", err)
		}
		kctx, err := parser.Parse(args)
		if err != nil {
			return out.String(), err
		}
		err = kctx.Run(&cli)
		return out.String(), err
	}

	// 1. ctx agent ov status --json
	out, err := runCLI("--url", srv.URL, "--token", "tok-1", "agent", "ov", "status", "--json")
	if err != nil {
		t.Fatalf("agent ov status: %v (%s)", err, out)
	}
	var st ctxclient.OpenVikingStatus
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("decode agent ov status: %v", err)
	}
	if !st.Healthy || st.QueuePending != 2 {
		t.Fatalf("unexpected status: %+v", st)
	}

	// 2. ctx agent ov consistency --json
	out, err = runCLI("--url", srv.URL, "--token", "tok-1", "agent", "ov", "consistency", "--uri", "viking://resources/specs", "--json")
	if err != nil {
		t.Fatalf("agent ov consistency: %v (%s)", err, out)
	}
	var rep openviking.ConsistencyReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("decode agent ov consistency: %v", err)
	}
	if !rep.Consistent || rep.URI != "viking://resources/specs" {
		t.Fatalf("unexpected consistency report: %+v", rep)
	}

	// 3. ctx agent ov reindex MUST NOT exist under AgentCmd.
	if _, err := runCLI("--url", srv.URL, "--token", "tok-1", "agent", "ov", "reindex"); err == nil {
		t.Fatal("expected parse error for ctx agent ov reindex")
	}

	// 4. Operator ctx ov reindex works.
	out, err = runCLI("--url", srv.URL, "--token", "tok-admin", "ov", "reindex", "--uri", "viking://resources/specs", "--force", "--mode", "incremental", "--json")
	if err != nil {
		t.Fatalf("ov reindex: %v (%s)", err, out)
	}
	if !strings.Contains(out, "reidx-cli-1") || !gotReindexReq.Force || gotReindexReq.Mode != "incremental" {
		t.Fatalf("unexpected reindex output/req: out=%s req=%+v", out, gotReindexReq)
	}
}
