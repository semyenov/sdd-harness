package harness

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/golang-lru/v2/expirable"
)

const (
	desktopNotifyCacheSize = 1024
	desktopNotifyWindow    = 5 * time.Minute
)

// DesktopNotifier отправляет нативные системные уведомления ОС (macOS osascript / Linux notify-send)
// с дедупликацией по entityID и без shell-интерполяции.
type DesktopNotifier struct {
	mu      sync.Mutex
	enabled bool
	window  time.Duration
	sendFn  func(ctx context.Context, title, subtitle, body string) error
	seen    *expirable.LRU[string, struct{}]
}

// NewDesktopNotifier создает DesktopNotifier, учитывая SDD_DESKTOP_NOTIFY (по умолчанию включен,
// если переменная не равна "0"/"false"/"off" и нет признака headless-контейнера /.dockerenv).
func NewDesktopNotifier() *DesktopNotifier {
	enabled := desktopNotifyEnabledFromEnv()
	return &DesktopNotifier{
		enabled: enabled,
		window:  desktopNotifyWindow,
		sendFn:  sendNativeOSNotification,
		seen:    expirable.NewLRU[string, struct{}](desktopNotifyCacheSize, nil, desktopNotifyWindow),
	}
}

// DesktopNotifyEnabledFromEnv возвращает true, если системные уведомления включены в текущем окружении.
func DesktopNotifyEnabledFromEnv() bool {
	return desktopNotifyEnabledFromEnv()
}

func desktopNotifyEnabledFromEnv() bool {
	if raw := strings.TrimSpace(strings.ToLower(os.Getenv("SDD_DESKTOP_NOTIFY"))); raw != "" {
		switch raw {
		case "0", "false", "no", "off":
			return false
		case "1", "true", "yes", "on":
			return true
		}
	}
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return false
	}
	return runtime.GOOS == "darwin" || runtime.GOOS == "linux"
}

// NotifyActionPage отправляет уведомление о новом чекпоинте или вопросе с дедупликацией по pageID.
func (n *DesktopNotifier) NotifyActionPage(ctx context.Context, pageID, summary, baseURL string) bool {
	if n == nil || !n.enabled {
		return false
	}
	pageID = strings.TrimSpace(pageID)
	if pageID == "" {
		return false
	}
	n.mu.Lock()
	if n.seen == nil {
		ttl := n.window
		if ttl <= 0 {
			ttl = desktopNotifyWindow
		}
		n.seen = expirable.NewLRU[string, struct{}](desktopNotifyCacheSize, nil, ttl)
	}
	if _, ok := n.seen.Get(pageID); ok {
		n.mu.Unlock()
		return false
	}
	n.seen.Add(pageID, struct{}{})
	send := n.sendFn
	n.mu.Unlock()

	if send == nil {
		return false
	}
	title := "CTX — требуется ответ"
	subtitle := sanitizeNotifyText(summary, 100)
	if subtitle == "" {
		subtitle = "Новый чекпоинт / вопрос агента"
	}
	body := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/pages/" + pageID
	if strings.TrimSpace(baseURL) == "" {
		body = "/pages/" + pageID
	}
	body = sanitizeNotifyText(body, 140)
	_ = send(ctx, title, subtitle, body)
	return true
}

func sanitizeNotifyText(s string, maxLen int) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if r < 32 || r == 127 {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(r)
	}
	clean := strings.Join(strings.Fields(b.String()), " ")
	if maxLen > 0 {
		runes := []rune(clean)
		if len(runes) > maxLen {
			clean = string(runes[:maxLen])
		}
	}
	return clean
}

var (
	nativeNotifySender func(ctx context.Context, title, subtitle, body string) error
	notifyLookPath     = exec.LookPath
	notifyGOOS         = func() string { return runtime.GOOS }
)

// SendTestNotification отправляет тестовое системное уведомление через нативный механизм ОС
// без shell-интерполяции. Возвращает ошибку, если ОС не поддерживается или утилита не найдена.
func SendTestNotification(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	title := "CTX -- тестовое уведомление"
	subtitle := "Системные уведомления работают"
	body := "Проверка доставки уведомлений ctx notify test"
	if nativeNotifySender != nil {
		return nativeNotifySender(ctx, title, subtitle, body)
	}
	switch goos := notifyGOOS(); goos {
	case "darwin":
		if _, err := notifyLookPath("osascript"); err != nil {
			return fmt.Errorf("утилита osascript не найдена в PATH: %w", err)
		}
	case "linux":
		if _, err := notifyLookPath("notify-send"); err != nil {
			return fmt.Errorf("утилита notify-send не найдена в PATH: %w", err)
		}
	default:
		return fmt.Errorf("системные уведомления не поддерживаются на ОС %q (поддерживаются darwin и linux)", goos)
	}
	return sendNativeOSNotification(ctx, title, subtitle, body)
}

func sendNativeOSNotification(ctx context.Context, title, subtitle, body string) error {
	notifyCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "darwin":
		if _, err := exec.LookPath("osascript"); err != nil {
			return nil
		}
		// Передаем пользовательские строки строго как argv, без интерполяции в текст AppleScript.
		cmd := exec.CommandContext(notifyCtx, "osascript",
			"-e", "on run argv",
			"-e", "display notification (item 1 of argv) with title (item 2 of argv) subtitle (item 3 of argv)",
			"-e", "end run",
			"--", body, title, subtitle,
		)
		return cmd.Run()
	case "linux":
		if _, err := exec.LookPath("notify-send"); err != nil {
			return nil
		}
		cmd := exec.CommandContext(notifyCtx, "notify-send", title, subtitle+"\n"+body)
		return cmd.Run()
	default:
		return nil
	}
}
