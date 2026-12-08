package harness

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestDesktopNotifierDedupAndSanitize(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	type call struct {
		title, subtitle, body string
	}
	var calls []call
	n := &DesktopNotifier{
		enabled: true,
		window:  5 * time.Minute,
		nowFn:   func() time.Time { return now },
		sendFn: func(_ context.Context, title, subtitle, body string) error {
			calls = append(calls, call{title, subtitle, body})
			return nil
		},
		seen: make(map[string]time.Time),
	}

	if !n.NotifyActionPage(context.Background(), "page-1", "CHECKPOINT 1\nwith\tcontrol", "http://127.0.0.1:8799") {
		t.Fatalf("expected first notification to send")
	}
	if n.NotifyActionPage(context.Background(), "page-1", "duplicate", "http://127.0.0.1:8799") {
		t.Fatalf("expected duplicate page-1 notification within window to be suppressed")
	}
	if !n.NotifyActionPage(context.Background(), "page-2", "CHECKPOINT 2", "http://127.0.0.1:8799") {
		t.Fatalf("expected second distinct page-2 notification to send")
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 notifications, got %d", len(calls))
	}
	if strings.ContainsAny(calls[0].subtitle, "\n\r\t") {
		t.Fatalf("control chars must be sanitized, got %q", calls[0].subtitle)
	}
	if calls[0].body != "http://127.0.0.1:8799/p/page-1" {
		t.Fatalf("unexpected body %q", calls[0].body)
	}
}
