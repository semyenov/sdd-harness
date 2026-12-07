# Capability Delta: tui-cli

## ADDED Requirements

### Requirement: Актуальные inline-подсказки в `conciseUsage` и `internal/tui/inlinehelper` с read-only действием `doctor`
The non-TTY quick-start usage (`conciseUsage`) in `cmd/ctx` SHALL list the current human and agent commands (`ctx inbox`, `ctx open`, `ctx doctor`, `ctx auth`, `ctx wave`, `ctx apply`, `ctx agent --help`) using `.ctx/` wording and omitting removed commands (`ctx web`, `ctx tui`). The interactive inline terminal helper (`internal/tui/inlinehelper`) SHALL display a compact inline CLI hints line (`ctx open`, `ctx auth whoami`, `ctx wave status`, `ctx doctor`), surface active wave count/overlap warnings in the header when present, and provide a read-only `"Диагностика среды"` (`doctor`) menu action backed by `ctxclient.RunDoctor` that emits a token-free summary to scrollback without quitting or re-introducing a legacy `web` menu item.

#### Scenario: Краткая справка и inline-помощник отражают новые команды `ctx` и запускают read-only `doctor`
- **GIVEN** неинтерактивный запуск `ctx` без аргументов и модель `inlinehelper.New` с доступным тестовым `control-plane`
- **WHEN** проверяется вывод `ctx` без TTY и выполняется действие меню `doctor` в `inlinehelper`
- **THEN** `conciseUsage` содержит `ctx open`, `ctx doctor`, `ctx auth`, `ctx wave`, `ctx inbox` и `ctx apply` без `ctx web`/`ctx tui`, а `inlinehelper` отображает строку inline-подсказок, выполняет read-only `RunDoctor` без раскрытия токенов, остается в `modeMenu` и не содержит пункта `ID == "web"`.
