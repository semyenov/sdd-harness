---
wave: 1
depends_on: []
owned_paths:
  - internal/harness/notify.go
  - internal/harness/notify_test.go
  - internal/harness/daemon.go
  - internal/api/team_page.go
  - internal/api/templates/team.html
  - internal/api/router.go
---

# Proposal: Нативные уведомления ОС в `ctx daemon`, заголовок `X-SDD-Version` и кнопка онбординга в `/team` (`team-dx-notify-and-onboarding-ui`)

## Why

1. Разработчику приходится держать вкладку `/inbox` открытой, чтобы вовремя заметить новый L2-чекпоинт или вопрос от ИИ-агента. `ctx daemon` уже подключен к SSE-потоку `ctx-serve` и может мгновенно показывать нативное системное уведомление macOS/Linux без какой-либо внешней инфраструктуры.
2. На странице `/team` после создания участника или ротации токена админу приходится вручную собирать инструкцию для новичка; нужна одноразовая кнопка копирования готовой команды онбординга (с `--token-stdin`).
3. Клиент `ctx` должен пассивно узнавать о новой версии сервера `ctx-serve` через HTTP-заголовок `X-SDD-Version`.

## What Changes

1. **Нативные уведомления ОС в `ctx daemon` (`internal/harness/notify.go`, `internal/harness/daemon.go`):**
   - Добавить `DesktopNotifier` с дедупликацией по `entity_id` и поддержкой `SDD_DESKTOP_NOTIFY` (по умолчанию `true` вне контейнеров, отключается `SDD_DESKTOP_NOTIFY=0`).
   - На macOS запускает `osascript` с безопасным экранированием строк через явные аргументы `os/exec` (без shell-интерполяции); на Linux — `notify-send`.
   - В `Daemon` при получении SSE-события `action_page.created` (и `proposal.created`) отправляет неблокирующее уведомление с заголовком и ссылкой `/p/{id}`.
2. **Заголовок `X-SDD-Version` (`internal/api/router.go`):**
   - Добавить middleware, выставляющий заголовок `X-SDD-Version: <deps.Version>` на всех ответах `ctx-serve`.
3. **Кнопка «Скопировать команду онбординга» на `/team` (`internal/api/team_page.go`, `internal/api/templates/team.html`):**
   - В одноразовом баннере после создания участника или ротации токена показывать готовую однострочную команду установки (`curl -fsSL <origin>/install.sh | sh && printf '%s\n' '<token>' | ~/.local/bin/ctx setup --url <origin> --token-stdin`) с кнопкой копирования (`data-copy-text`).

## Impact

- `internal/harness/notify.go`, `internal/harness/notify_test.go`, `internal/harness/daemon.go`
- `internal/api/router.go`, `internal/api/team_page.go`, `internal/api/templates/team.html`
