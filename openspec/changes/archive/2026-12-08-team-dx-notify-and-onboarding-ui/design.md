# Design: `team-dx-notify-and-onboarding-ui`

## Architecture

1. **`DesktopNotifier` (`internal/harness/notify.go`)**:
   - Структура с мьютексом, `seen map[string]time.Time` (дедупликация по `entityID` в окне 5 минут) и инъектируемой функцией `sendFn` для детерминированных юнит-тестов без вызова реального `osascript`/`notify-send`.
   - `NotifyActionPage(pageID, title, baseURL)` формирует безопасный заголовок/текст (обрезанный до 140 символов, без управляющих символов) и вызывает `osascript -e 'on run argv' -e 'display notification (item 1 of argv) with title (item 2 of argv) subtitle (item 3 of argv)' -e 'end run' -- <body> <title> <subtitle>` — 100% защита от AppleScript/shell-инъекций!
2. **`X-SDD-Version` (`internal/api/router.go`)**:
   - Простой chi middleware в `NewRouter`, если `deps.Version != ""` -> `w.Header().Set("X-SDD-Version", deps.Version)`.
3. **Команда онбординга в `/team` (`internal/api/team_page.go`, `team.html`)**:
   - В `teamRevealView` добавить поле `OnboardingCommand`, формируемое из текущего `scheme://host` запроса и одноразового токена (`curl -fsSL <origin>/install.sh | sh && printf '%s\n' '<token>' | ~/.local/bin/ctx setup --url <origin> --token-stdin`), и отрендерить с кнопкой `data-copy-text` внутри существующего одноразового блока `TokenReveal`.

## Verification Strategy

- `go test -race -count=1 ./internal/harness/...`
- `go test -count=1 -run "TestTeam|TestVersionHeader" ./internal/api/...`
- `go build ./... && go vet ./...`
