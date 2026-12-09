package owa

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type mockRunner struct {
	calls []struct {
		name  string
		args  []string
		stdin string
	}
	responses []string
}

func (m *mockRunner) Run(_ context.Context, name string, args []string, stdin string, _ []string) (string, string, error) {
	m.calls = append(m.calls, struct {
		name  string
		args  []string
		stdin string
	}{name: name, args: append([]string(nil), args...), stdin: stdin})
	if len(m.responses) == 0 {
		return "", "", nil
	}
	resp := m.responses[0]
	m.responses = m.responses[1:]
	return resp, "", nil
}

func TestOWAClientRecentRetry401AndStdinCredsOnly(t *testing.T) {
	cookiesPath := filepath.Join(t.TempDir(), "owa-cookies.txt")
	cookieLine := "owa.example.local\tFALSE\t/\tTRUE\t0\tX-OWA-CANARY\tcanary-token-123\n"
	if err := os.WriteFile(cookiesPath, []byte(cookieLine), 0o600); err != nil {
		t.Fatalf("write cookies: %v", err)
	}

	findItemResp := `{"Body":{"ResponseMessages":{"Items":[{"RootFolder":{"Items":[` +
		`{"ItemId":{"Id":"AAMk1"},"Subject":"BKI Release","DateTimeReceived":"2026-12-09T09:30:00Z","Preview":"Ready","HasAttachments":true,"From":{"Mailbox":{"Name":"Ivan","EmailAddress":"ivan@example.com"}}}` +
		`]}}]}}}` + "\n200"

	runner := &mockRunner{
		responses: []string{
			"Unauthorized\n401",
			findItemResp,
		},
	}

	client := NewClient(Config{
		Host:        "owa.example.local",
		IP:          "10.0.0.5",
		Login:       `moscow\U_TEST`,
		Password:    "super-secret-pass",
		CookiesPath: cookiesPath,
		Runner:      runner,
	})

	msgs, err := client.Recent(context.Background(), "inbox", 20, time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Recent failed: %v", err)
	}
	if len(msgs) != 1 || msgs[0].ID != "AAMk1" || msgs[0].Subject != "BKI Release" || !msgs[0].HasAttachments {
		t.Fatalf("unexpected messages: %+v", msgs)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("expected 2 curl calls (1 retry on 401), got %d", len(runner.calls))
	}
	for i, c := range runner.calls {
		if c.name != "curl" {
			t.Fatalf("call %d expected curl, got %s", i, c.name)
		}
		joinedArgs := strings.Join(c.args, " ")
		if strings.Contains(joinedArgs, "super-secret-pass") || strings.Contains(joinedArgs, "U_TEST") {
			t.Fatalf("call %d leaked credentials into argv: %s", i, joinedArgs)
		}
		if !strings.Contains(c.stdin, `user = "moscow\\U_TEST:super-secret-pass"`) {
			t.Fatalf("call %d expected credentials in stdin, got %q", i, c.stdin)
		}
		if !strings.Contains(joinedArgs, "X-Requested-With: XMLHttpRequest") {
			t.Fatalf("call %d missing X-Requested-With header: %s", i, joinedArgs)
		}
		if !strings.Contains(joinedArgs, `"FieldURI":"Subject"`) || strings.Contains(joinedArgs, `"item:Subject"`) {
			t.Fatalf("call %d invalid FieldURI format in payload: %s", i, joinedArgs)
		}
		if !strings.Contains(joinedArgs, `{"__type":"FindItemJsonRequest:#Exchange","Header":{"__type":"JsonRequestHeaders:#Exchange"`) {
			t.Fatalf("call %d must serialize __type as the first JSON key for WCF: %s", i, joinedArgs)
		}
		if !strings.Contains(joinedArgs, `{"__type":"PropertyUri:#Exchange","FieldURI":"Subject"}`) {
			t.Fatalf("call %d PropertyUri must serialize __type first: %s", i, joinedArgs)
		}
	}
}
