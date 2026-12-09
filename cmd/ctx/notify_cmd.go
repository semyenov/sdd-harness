package main

import (
	"context"
	"fmt"
	"runtime"

	"github.com/sdd-harness/sdd-harness/internal/harness"
)

var sendTestNotificationFn = harness.SendTestNotification

type NotifyCmd struct {
	Test NotifyTestCmd `cmd:"" help:"Отправить тестовое системное уведомление и показать подсказку по настройкам ОС"`
}

type NotifyTestCmd struct{}

func (c *NotifyTestCmd) Run(cli *CLI) error {
	if !harness.DesktopNotifyEnabledFromEnv() {
		fmt.Fprintln(cli.stdout(), "Предупреждение: системные уведомления в демоне сейчас отключены в окружении (проверьте переменную SDD_DESKTOP_NOTIFY или контейнерную среду /.dockerenv).")
	}
	if err := sendTestNotificationFn(context.Background()); err != nil {
		return fmt.Errorf("не удалось отправить тестовое уведомление: %w", err)
	}
	fmt.Fprintln(cli.stdout(), "Тестовое системное уведомление отправлено.")
	switch runtime.GOOS {
	case "darwin":
		fmt.Fprintln(cli.stdout(), "Если баннер не появился: проверьте Системные настройки -> Уведомления -> Script Editor (Редактор скриптов) и отключите Режим фокусирования (Focus / Do Not Disturb).")
	case "linux":
		fmt.Fprintln(cli.stdout(), "Если баннер не появился: проверьте наличие notify-send (libnotify) и активного notification daemon (dunst/mako/GNOME/KDE).")
	default:
		fmt.Fprintln(cli.stdout(), "Примечание: нативные системные уведомления поддерживаются на macOS (osascript) и Linux (notify-send).")
	}
	return nil
}
