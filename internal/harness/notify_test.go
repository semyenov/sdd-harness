package harness

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/tmaxmax/go-sse"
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

func TestProcessSSEStreamFrameRecipientFilter(t *testing.T) {
	ch := make(chan string, 10)
	d, err := NewDaemon(DaemonConfig{
		ControlPlaneURL: "http://127.0.0.1:8799",
		StateDir:        t.TempDir(),
		ActorID:         "dev-1",
	}, nil)
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	d.notifier = &DesktopNotifier{
		enabled: true,
		window:  5 * time.Minute,
		nowFn:   time.Now,
		sendFn: func(_ context.Context, _title, _subtitle, body string) error {
			ch <- body
			return nil
		},
		seen: make(map[string]time.Time),
	}

	sendFrame := func(seq string, kind contracts.EventKind, entityID, summary string, payload map[string]any) {
		t.Helper()
		raw, err := json.Marshal(map[string]any{
			"version":   RecoveryV1Version,
			"epoch":     "ep-1",
			"cursor":    seq,
			"kind":      kind,
			"entity_id": entityID,
			"summary":   summary,
			"payload":   payload,
		})
		if err != nil {
			t.Fatalf("marshal frame: %v", err)
		}
		if err := d.ProcessSSEStreamFrame(context.Background(), "ep-1", sse.Event{
			LastEventID: seq,
			Data:        string(raw),
		}); err != nil {
			t.Fatalf("ProcessSSEStreamFrame seq=%s: %v", seq, err)
		}
	}

	// 1. Чужой recipient_actor_id -> уведомление пропускается.
	sendFrame("1", contracts.EventActionPageCreated, "page-other", "Other actor page", map[string]any{
		"recipient_actor_id": "dev-2",
	})
	// 2. Совпадающий recipient_actor_id -> уведомление отправляется.
	sendFrame("2", contracts.EventActionPageCreated, "page-mine", "My page", map[string]any{
		"recipient_actor_id": "dev-1",
	})
	// 3. Пустой recipient_actor_id -> уведомление отправляется.
	sendFrame("3", contracts.EventActionPageCreated, "page-team", "Team page", map[string]any{})
	// 4. Чужой recipient_actor_id на task_message.posted с action_page_id -> уведомление пропускается.
	sendFrame("4", contracts.EventTaskMessagePosted, "msg-1", "Other actor msg", map[string]any{
		"action_page_id":     "page-msg-other",
		"recipient_actor_id": "dev-2",
	})

	got := make(map[string]bool)
	deadline := time.After(2 * time.Second)
	for len(got) < 2 {
		select {
		case body := <-ch:
			got[body] = true
		case <-deadline:
			t.Fatalf("timed out waiting for 2 notifications, got %v", got)
		}
	}

	// Убедимся, что лишних уведомлений для чужих адресатов не пришло.
	select {
	case extra := <-ch:
		t.Fatalf("unexpected extra notification: %q", extra)
	case <-time.After(100 * time.Millisecond):
	}

	if !got["http://127.0.0.1:8799/p/page-mine"] {
		t.Fatalf("expected notification for page-mine, got %v", got)
	}
	if !got["http://127.0.0.1:8799/p/page-team"] {
		t.Fatalf("expected notification for page-team, got %v", got)
	}

	// 5. Дефолтный placeholder ActorID="agent-host" до ответа /api/v1/me не должен подавлять адресные уведомления.
	dPlaceholder, err := NewDaemon(DaemonConfig{
		ControlPlaneURL: "http://127.0.0.1:8799",
		StateDir:        t.TempDir(),
		ActorID:         "agent-host",
	}, nil)
	if err != nil {
		t.Fatalf("NewDaemon placeholder: %v", err)
	}
	chPlaceholder := make(chan string, 2)
	dPlaceholder.notifier = &DesktopNotifier{
		enabled: true,
		window:  5 * time.Minute,
		nowFn:   time.Now,
		sendFn: func(_ context.Context, _title, _subtitle, body string) error {
			chPlaceholder <- body
			return nil
		},
		seen: make(map[string]time.Time),
	}
	rawPh, _ := json.Marshal(map[string]any{
		"version":   RecoveryV1Version,
		"epoch":     "ep-1",
		"cursor":    "1",
		"kind":      contracts.EventActionPageCreated,
		"entity_id": "page-placeholder",
		"summary":   "Placeholder actor test",
		"payload":   map[string]any{"recipient_actor_id": "dev-2"},
	})
	if err := dPlaceholder.ProcessSSEStreamFrame(context.Background(), "ep-1", sse.Event{
		LastEventID: "1",
		Data:        string(rawPh),
	}); err != nil {
		t.Fatalf("ProcessSSEStreamFrame placeholder: %v", err)
	}
	select {
	case body := <-chPlaceholder:
		if body != "http://127.0.0.1:8799/p/page-placeholder" {
			t.Fatalf("unexpected placeholder notification body: %q", body)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("expected notification when daemon ActorID is placeholder agent-host")
	}
}

func TestSanitizeNotifyTextUTF8(t *testing.T) {
	longCyrillic := strings.Repeat("ПроверкаКириллицыИУведомлений", 6) // > 100 рун, многобайтовый UTF-8
	got := sanitizeNotifyText(longCyrillic, 100)
	if !utf8.ValidString(got) {
		t.Fatalf("expected valid UTF-8 after truncation, got invalid string: %q", got)
	}
	if runeLen := len([]rune(got)); runeLen != 100 {
		t.Fatalf("expected exactly 100 runes, got %d", runeLen)
	}
}

func TestSendTestNotification(t *testing.T) {
	origSender := nativeNotifySender
	origLookPath := notifyLookPath
	origGOOS := notifyGOOS
	t.Cleanup(func() {
		nativeNotifySender = origSender
		notifyLookPath = origLookPath
		notifyGOOS = origGOOS
	})

	var gotTitle, gotSubtitle, gotBody string
	nativeNotifySender = func(_ context.Context, title, subtitle, body string) error {
		gotTitle, gotSubtitle, gotBody = title, subtitle, body
		return nil
	}

	if err := SendTestNotification(context.Background()); err != nil {
		t.Fatalf("SendTestNotification: %v", err)
	}
	if gotTitle == "" || gotSubtitle == "" || gotBody == "" {
		t.Fatalf("expected non-empty notification fields, got title=%q subtitle=%q body=%q", gotTitle, gotSubtitle, gotBody)
	}

	// Без подмененного sender проверяем явные ошибки при отсутствии утилиты или неподдерживаемой ОС.
	nativeNotifySender = nil
	notifyLookPath = func(file string) (string, error) {
		return "", errors.New("not found: " + file)
	}
	notifyGOOS = func() string { return "darwin" }
	if err := SendTestNotification(context.Background()); err == nil || !strings.Contains(err.Error(), "osascript") {
		t.Fatalf("expected osascript missing error on darwin, got %v", err)
	}

	notifyGOOS = func() string { return "linux" }
	if err := SendTestNotification(context.Background()); err == nil || !strings.Contains(err.Error(), "notify-send") {
		t.Fatalf("expected notify-send missing error on linux, got %v", err)
	}

	notifyGOOS = func() string { return "windows" }
	if err := SendTestNotification(context.Background()); err == nil || !strings.Contains(err.Error(), "windows") {
		t.Fatalf("expected unsupported OS error on windows, got %v", err)
	}
}
