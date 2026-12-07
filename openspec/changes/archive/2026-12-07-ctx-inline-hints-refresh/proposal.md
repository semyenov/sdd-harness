---
wave: 1
depends_on: []
owned_paths:
  - cmd/ctx/main.go
  - cmd/ctx/main_test.go
  - internal/tui/inlinehelper/helper.go
  - internal/tui/inlinehelper/view.go
  - internal/tui/inlinehelper/helper_test.go
  - internal/harness/engine.go
  - internal/harness/harness_test.go
---

# Proposal: Обновление inline-подсказок CLI, inline-помощника и `harnessd`

## Problem & Motivation

После слияния трех волн переосмысления `ctx` (`ctx-auth-doctor-and-web-first`, `ctx-live-journal-and-proposals`, `ctx-agent-ergonomics-and-waves`) все три места, где человек и ИИ-агенты видят встроенные (inline) подсказки, остались на старом списке команд:

1. **Краткая справка `conciseUsage` в `cmd/ctx/main.go`:** при запуске `ctx` без аргументов вне TTY не упоминаются новые команды `ctx inbox`, `ctx open`, `ctx doctor`, `ctx auth`, `ctx wave`, `ctx apply`, а в описании `ctx sync` все еще указан устаревший путь `.context/` вместо `.ctx/`.
2. **Интерактивный inline-помощник `internal/tui/inlinehelper`:** в меню нет быстрого действия диагностики среды (`ctx doctor`) и нет актуальных подсказок про `ctx open`, `ctx auth whoami`, `ctx wave status`, а в заголовке не отражается наличие конфликтов/волн из `brief.WavePlan`.
3. **Inline-контракт `harnessd` (`internal/harness/engine.go`):** блок `buildGuidanceBlock`, инжектируемый агентам на `SessionStart`/`BeforeTurn`, все еще перечисляет старый список `CLI (ctx agent)` без `log (note)`, `propose`, `checkpoint`, `checklist`, `wave`, `lease`, `handoff`, `maintainers`, `audit` и не напоминает агентам использовать `ctx agent log`, `ctx agent propose` и `ctx agent checkpoint create`.

## Goals

1. Обновить `conciseUsage` в `cmd/ctx/main.go`, добавив актуальные команды (`ctx inbox`, `ctx open`, `ctx doctor`, `ctx auth`, `ctx wave`, `ctx apply`), заменив `.context/` на `.ctx/` и сохранив отсутствие удаленных `ctx web`/`ctx tui`.
2. Обновить `internal/tui/inlinehelper`:
   - добавить пункт меню `"Диагностика среды"` (`ID: "doctor"`, `Hint: "ctx doctor"`), запускающий read-only `ctxclient.RunDoctor` и выводящий компактную сводку в scrollback без закрытия помощника;
   - обновить подписи-подсказки (`Hint`) пунктов меню под реальные CLI-глаголы и добавить в `modeMenu` компактную 1-строчную полосу inline-подсказок (`ctx open`, `ctx auth whoami`, `ctx wave status`, `ctx doctor`), не возвращая удаленный legacy-пункт `ID: "web"`.
3. Обновить inline-блок ведения агента в `internal/harness/engine.go` (`buildGuidanceBlock` и `deriveNextStepHint`):
   - актуализировать строку `CLI (ctx agent): ...` всеми текущими подкомандами (`log`, `propose`, `checkpoint`, `checklist`, `wave`, `lease`, `handoff`, `maintainers`, `audit`);
   - добавить в `MANDATORY` короткое напоминание про `ctx agent log`, `ctx agent propose` и `ctx agent checkpoint create`, строго соблюдая лимит `<= 1800` байт.

## Non-Goals

- Удаление `internal/tui/inlinehelper` или добавление legacy-пункта `ID: "web"`.
- Изменение API `control-plane`, схемы PostgreSQL или прав `PreToolUse`.

## Boundaries & Constraints

- **Always:**
  - Размер `buildGuidanceBlock` MUST оставаться `<= 1800` байт.
  - Диагностика `doctor` в `inlinehelper` MUST оставаться строго read-only и никогда не выводить сырые токены.
  - В `inlinehelper` не должно быть пункта меню с `ID == "web"`, а в `conciseUsage` -- упоминаний `ctx web` и `ctx tui`.
- **Ask First:**
  - Удаление или переработка клавиш навигации `inlinehelper` (`Tab`, `r`, `?`, `q`, `1-9`).
- **Never:**
  - Никогда не выводить секреты/токены в inline-подсказках или `doctor` scrollback.
  - Никогда не добавлять внешние зависимости в `cmd/harness-hook`.
