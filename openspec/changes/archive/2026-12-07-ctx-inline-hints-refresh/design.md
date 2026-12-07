# Design: Обновление inline-подсказок CLI, inline-помощника и `harnessd`

## Architecture & Decisions

### 1. Обновление `conciseUsage` в `cmd/ctx/main.go`

Обновить константу `conciseUsage`, сохранив компактный объем и все текущие строки, проверяемые тестами:
- Добавить `ctx inbox`, `ctx open [inbox|proposals]`, `ctx doctor`, `ctx auth login|whoami`, `ctx wave plan|status`, `ctx apply`.
- Заменить устаревшее `.context/` на `.ctx/`.
- Сохранить секцию `Для ИИ-агентов:` с `ctx agent --help` и краткой подсказкой по `ctx agent log`, `ctx agent propose`, `ctx agent checkpoint create`.
- Гарантировать отсутствие `ctx web` и `ctx tui`.

### 2. Обновление `internal/tui/inlinehelper/{helper.go,view.go}`

- Передать `SockPath` и `StateDir` (опциональные поля в `Config`, с безопасными значениями по умолчанию `/tmp/sdd-harnessd.sock` и `/tmp`) из `HelperCmd.Run` (`cmd/ctx/main.go`).
- В `menuActions()` (`internal/tui/inlinehelper/helper.go`):
  - Обновить `Hint` существующих пунктов под актуальные CLI-команды (`ctx start`, `ctx approve`, `ctx done`, `ctx search`, `ctx sync`, `ctx wave status`).
  - Добавить пункт `menuAction{ID: "doctor", Label: "Диагностика среды", Hint: "ctx doctor"}` (без `ID == "web"`!).
- В `executeMenuAction("doctor")`:
  - Запускать `m.doctorCmd()` через `startBusy("Диагностика среды...", m.doctorCmd())`, который вызывает `ctxclient.RunDoctor(ctx, ctxclient.DoctorOptions{...})` строго read-only (с таймаутом `5s`), формирует компактные строки `[OK]/[WARN]/[FAIL] <name>: <summary>` (без токенов!) и выводит их в scrollback через `tea.Println`, оставляя помощник открытым в `modeMenu`.
- В `renderMenu` (`internal/tui/inlinehelper/view.go`):
  - Под списком пунктов меню вывести 1 компактную приглушенную строку inline-подсказок:
    `Команды: ctx open [inbox|proposals] | ctx auth whoami | ctx wave status | ctx doctor`
  - В `renderHeader`: если в `m.brief.WavePlan` есть активные волны (или конфликты `PathOverlaps`), показать краткий бейдж (`волн: N`, при пересечениях -- предупреждение).

### 3. Обновление inline-контракта `harnessd` (`internal/harness/engine.go`)

- В `buildGuidanceBlock`:
  - Обновить строку `CLI (ctx agent):` до полного актуального списка:
    `CLI (ctx agent): brief | start | phase | task (checklist) | team-task | log (note) | propose | checkpoint | page | mail | spec | pack | search | proposal | check | diff | wave | finish | sync | lease | handoff | maintainers | audit.`
  - Обновить строку `MANDATORY:` так, чтобы она лаконично напоминала агенту: фиксировать прогресс через `ctx agent log`, находки/решения -- через `ctx agent propose`, публиковать полные чекпоинты через `ctx agent checkpoint create` и не обходить SDD-шлюзы (с жестким сохранением лимита `<= 1800` байт).
- В `deriveNextStepHint`:
  - Для `PhaseSpec` (1 активное изменение): `ctx agent spec validate --dir . --change <slug> -> ctx agent checkpoint create --stage plan -> ctx agent phase implement --dir . --spec <slug>`.
  - Для `PhaseImplement` (0 открытых задач): `ctx agent check --dir . -> ctx agent checkpoint create --stage review -> ctx agent finish <slug> --dir .`.

## Code Map

- `cmd/ctx/main.go` -- обновленная константа `conciseUsage`, передача `SockPath`/`StateDir` в `inlinehelper.Config`.
- `cmd/ctx/main_test.go` -- проверка новых команд в `TestCLINoArgsNonTTYPrintsConciseUsageAndUnifiedDefaultPort`.
- `internal/tui/inlinehelper/helper.go` -- пункт `doctor`, `doctorCmd()` поверх read-only `ctxclient.RunDoctor`, обновленные `Hint` пунктов меню.
- `internal/tui/inlinehelper/view.go` -- компактная строка inline CLI-подсказок в `modeMenu`, индикатор волн в `renderHeader`.
- `internal/tui/inlinehelper/helper_test.go` -- тесты действия `doctor` (без утечки токенов), inline-подсказок и отсутствия `ID == "web"`.
- `internal/harness/engine.go` -- обновленные `CLI (ctx agent)`, `MANDATORY` и `deriveNextStepHint`.
- `internal/harness/harness_test.go` -- проверка новых команд в `buildGuidanceBlock`, лимита `<= 1800` байт и компактного якоря без дублирования.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

- **[P1] `buildGuidanceBlock` tail truncation (`internal/harness/engine.go`):** зарезервирован бюджет для обязательного футера (`CLI (ctx agent): ...` + `MANDATORY: ...`) внутри лимита `1800` байт до усечения переменного префикса; добавлен регрессионный тест `TestGuidanceBlockPreservesCLIFooterUnderHeavyPrefix` с 16 capabilities и 6 длинными кириллическими задачами.
- **[P1] Неверное описание `ctx apply` в `conciseUsage` (`cmd/ctx/main.go`):** заменено на точный синтаксис `ctx apply [--dry-run]  Пересобрать локальные бинарники (ctx/harnessd) и/или control-plane`, добавлен `logout` в `ctx auth login|whoami|switch|logout` и выровнены столбцы.
- **[P1] Read-only нарушение в `inlinehelper.loadSnapshotCmd` (`internal/tui/inlinehelper/helper.go`):** вызов мутирующего `harness.OpenAuditSpool` заменен на строго read-only `inspectAuditSpoolReadOnly(stateDir)`; добавлена проверка `os.IsNotExist` на `audit_spool/` в тесте.
- **[P1/P2] Проброс `--state-dir` и `--token` (`ExplicitToken`) в `HelperCmd` -> `inlinehelper.Config` -> `doctorCmd` (`cmd/ctx/main.go`, `internal/tui/inlinehelper/helper.go`):** добавлен `--state-dir` в `HelperCmd` и `ExplicitToken` в `Config` (без вывода токена), покрыто тестом `source=flag`.
- **[P2] 10-й пункт меню, циклы `WavePlan` и перенос строки `Команды:` (`internal/tui/inlinehelper/view.go`):** убран недостижимый префикс `10.` для `i >= 9`, добавлено отображение `WavePlan.Cycles` в шапке и перенос `Команды: ...` по ширине `m.width` через `lipgloss`.
