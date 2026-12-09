# Design: inline-tui-polish

## Architecture

Изменения локализованы в пакете `internal/tui/inlinehelper` (чистый Go, Bubble Tea v2 + Lip Gloss v2, `AltScreen=false`):
- `theme.go`: 5-цветная семантическая палитра CTX (Warm Stone нейтрали, Terracotta акцент/курсор/спиннер, Emerald OK, Amber Warn, Crimson Err) через `lipgloss.LightDark(hasDark)`; обновление `keyMapForMode` для `modeApproveList` (`a`, `r`).
- `helper.go`: `normalizeNavKey(string) string` для маппинга русской раскладки (`й->q`, `о->j`, `л->k`, `к->r`, `а->f`, `ф->a`, `н->y`, `ч->x`, `г->u`, `щ->o`, `,->?`) и `canonicalURL(base, path string) string` для построения канонических URL (`/proposals/{id}`, `/specs/{slug}`, `/tasks/{id}`, `/pages/{id}`, `/timeline`).
- `update.go`: применение `normalizeNavKey` ко всем навигационным режимам (исключая `modeStart` и `modeSearch`), обработка `handledReviewID` в `actionDoneMsg` для сохранения фокуса в `modeApproveList` при наличии оставшихся элементов, ограничение `menuActions()` до 9 пунктов.
- `modes.go`: быстрый триаж `a`/`y` и `r`/`x` прямо в `updateApproveList`.
- `commands.go`: возврат `handledReviewID` и канонического URL в `approveItemCmd` и `rejectProposalCmd`.
- `view.go`: индикация `discovery_state` (`needs_discovery`/`partial`), активных агентов (`ActiveLeases`) и ожидающих чекпоинтов (`WaitingPageID` / `OpenInboxCount`) в `renderHeader`; канонические ссылки в `renderApproveDetail` и `renderStartDone`; удаление статической строки `Команды: ...` из `renderMenu`.

## Code Map

- `internal/tui/inlinehelper/theme.go` -- 5-цветная палитра CTX и подсказки клавиш для `modeApproveList`.
- `internal/tui/inlinehelper/helper.go` -- нормализация русской раскладки и построение канонических URL.
- `internal/tui/inlinehelper/update.go` -- маршрутизация нормализованных клавиш, возврат фокуса в `modeApproveList`, ограничение меню до 9 пунктов.
- `internal/tui/inlinehelper/modes.go` -- быстрый триаж `a`/`r` из `updateApproveList`.
- `internal/tui/inlinehelper/commands.go` -- `handledReviewID` и канонические ссылки в результатах утверждения/отклонения.
- `internal/tui/inlinehelper/view.go` -- обновленная шапка-снапшот, канонические URL, очистка `renderMenu`.
- `internal/tui/inlinehelper/helper_test.go` -- автоматизированные тесты для всех 5 пунктов.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- `go vet ./...`
- `go test -race ./internal/tui/...`
- `ctx agent arch check --dir .`
