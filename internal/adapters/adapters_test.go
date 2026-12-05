package adapters_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/adapters/agy"
	"github.com/sdd-harness/sdd-harness/internal/adapters/codex"
	"github.com/sdd-harness/sdd-harness/internal/adapters/pigo"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestAdaptersNormalizeEquivalentPreToolPayloads(t *testing.T) {
	pigoIn := []byte(`{"tool":"bash","data":{"command":"git push --force","session_id":"s1","cwd":"/ws"}}`)
	codexIn := []byte(`{"session_id":"s1","hook_event_name":"PreToolUse","cwd":"/ws","tool_name":"Bash","tool_input":{"command":"git push --force"}}`)
	agyIn := []byte(`{"conversationId":"s1","hookEventName":"PreToolUse","cwd":"/ws","toolCall":{"id":"t1","name":"run_command","args":{"CommandLine":"git push --force"}}}`)

	r1, err := pigo.ParseRequest(pigoIn, "before_tool", "")
	if err != nil {
		t.Fatalf("pigo parse: %v", err)
	}
	r2, err := codex.ParseRequest(codexIn, "", "")
	if err != nil {
		t.Fatalf("codex parse: %v", err)
	}
	r3, err := agy.ParseRequest(agyIn, "", "")
	if err != nil {
		t.Fatalf("agy parse: %v", err)
	}

	for _, r := range []hookwire.Request{r1, r2, r3} {
		if r.Event != hookwire.EventPreTool || r.SessionID != "s1" || r.CWD != "/ws" {
			t.Fatalf("unexpected normalized request: %+v", r)
		}
	}

	deny := hookwire.Response{Decision: hookwire.DecisionDeny, Reason: "blocked destructive command"}

	_, stderr1, code1 := pigo.FormatResponse(deny)
	if code1 != 2 || !strings.Contains(stderr1, "blocked") {
		t.Fatalf("pigo deny expected exit 2 + stderr, got code=%d stderr=%q", code1, stderr1)
	}

	_, stderr2, code2 := codex.FormatResponse(hookwire.EventPreTool, deny)
	if code2 != 2 || !strings.Contains(stderr2, "blocked") {
		t.Fatalf("codex deny expected exit 2 + stderr, got code=%d stderr=%q", code2, stderr2)
	}

	stdout3, _, code3 := agy.FormatResponse(hookwire.EventPreTool, deny)
	if code3 != 0 {
		t.Fatalf("agy deny expected exit 0 JSON, got %d", code3)
	}
	var agyOut map[string]any
	if err := json.Unmarshal(stdout3, &agyOut); err != nil {
		t.Fatalf("agy stdout invalid json: %v", err)
	}
	if agyOut["decision"] != "deny" {
		t.Fatalf("agy expected decision=deny, got %+v", agyOut)
	}
}

func TestAgyStopAndBeforeTurnWireFormat(t *testing.T) {
	out, _, code := agy.FormatResponse(hookwire.EventStop, hookwire.Response{
		Decision: hookwire.DecisionContinue,
		Reason:   "tests failed",
	})
	if code != 0 || !strings.Contains(string(out), `"decision":"continue"`) {
		t.Fatalf("unexpected agy stop continue: code=%d out=%s", code, string(out))
	}

	out, _, code = agy.FormatResponse(hookwire.EventBeforeTurn, hookwire.Response{
		Decision: hookwire.DecisionDeny,
		Reason:   "secret found",
	})
	if code != 0 || !strings.Contains(string(out), `"terminationBehavior":"terminate"`) {
		t.Fatalf("unexpected agy preinvocation deny: code=%d out=%s", code, string(out))
	}
}

func TestCodexHookSpecificOutputUsesNativeEventNames(t *testing.T) {
	cases := []struct {
		ev       hookwire.EventKind
		wantName string
	}{
		{hookwire.EventSessionStart, "SessionStart"},
		{hookwire.EventBeforeTurn, "UserPromptSubmit"},
		{hookwire.EventPostTool, "PostToolUse"},
	}
	for _, tc := range cases {
		out, stderr, code := codex.FormatResponse(tc.ev, hookwire.Response{
			Decision:      hookwire.DecisionAllow,
			InjectContext: "SDD context",
		})
		if code != 0 || stderr != "" {
			t.Fatalf("event %s: expected exit 0 without stderr, got code=%d stderr=%q", tc.ev, code, stderr)
		}
		var parsed struct {
			HookSpecificOutput struct {
				HookEventName     string `json:"hookEventName"`
				AdditionalContext string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal(out, &parsed); err != nil {
			t.Fatalf("event %s: invalid JSON %q: %v", tc.ev, string(out), err)
		}
		if parsed.HookSpecificOutput.HookEventName != tc.wantName || parsed.HookSpecificOutput.AdditionalContext != "SDD context" {
			t.Fatalf("event %s: got %+v, want hookEventName=%q", tc.ev, parsed.HookSpecificOutput, tc.wantName)
		}
	}
}
