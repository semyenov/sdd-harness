# Proposal: inline-tui-guided-rollout

## Why

Новым пользователям `ctx` в терминале неочевидна последовательность первичного подключения среды и репозитория (подключение к Hub, инициализация хуков/OpenSpec через `ctx init`, прохождение Brownfield Discovery). Сейчас при запуске `ctx` пользователь сразу видит полный рабочий интерфейс без пошагового ориентира, что замедляет онбординг. При этом для уже настроенных репозиториев дополнительный баннер не должен создавать визуальный шум.

## What Changes

- Добавить в `internal/tui/inlinehelper` последовательный мастер/индикатор внедрения из 4 этапов на базе `brief` и `workDir`:
  1. **Hub подключен** (`brief.ControlPlane.Reachable`) — при недоступности показывать подсказку `ctx setup --url ... --token-stdin` / `ctx doctor`.
  2. **Репозиторий инициализирован** (присутствует `.agents/hooks.json`, `.codex/hooks.json`, `.openspec` или `openspec/`) — если не инициализирован, выводить первым рекомендуемым пунктом меню действие «Инициализировать репозиторий (`ctx init`)», выполняемое прямо из TUI через `ctxclient.InitRepoHooks`.
  3. **Brownfield Discovery пройден** (`discovery_state != needs_discovery` и `!= partial`) — если требуется, выводить первым рекомендуемым пунктом меню «Запустить Brownfield Discovery (`ctx agent discover`)», выполняемое прямо из TUI через `openspec.DiscoverRepository` с выводом компактного отчета.
  4. **Готово к работе** — когда все 3 шага пройдены, индикатор внедрения полностью скрывается (zero noise) и отображается обычный рабочий режим.
- Показывать компактный однострочный прогресс внедрения в шапке (`Внедрение: [✓] Hub · [→] Init · [ ] Discovery`) только пока не пройдены все 3 шага.
- Сохранить поддержку русской раскладки хоткеев и 5-цветную палитру `theme.go`.

## Impact

- `internal/tui/inlinehelper/helper.go`
- `internal/tui/inlinehelper/update.go`
- `internal/tui/inlinehelper/view.go`
- `internal/tui/inlinehelper/commands.go`
- `internal/tui/inlinehelper/helper_test.go`
