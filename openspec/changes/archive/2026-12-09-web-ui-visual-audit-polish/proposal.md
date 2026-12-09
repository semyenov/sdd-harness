# Proposal: web-ui-visual-audit-polish

## Why

Визуальный аудит 7 страниц живого Web UI (`1440x900@2x`) выявил набор несогласованностей в верстке и подаче информации:
1. На `/specs` в сниппетах карточек видны сырые обратные кавычки Markdown (`` `internal/openviking` ``).
2. На `/inbox`, `/tasks`, `/agents`, `/team` над H1 есть синяя eyebrow-строка, а на `/specs`, `/proposals`, `/architecture` ее нет -- из-за этого заголовок H1 прыгает по вертикали при переключении вкладок.
3. Пустой экран `/inbox` («Для меня») не показывает живую сводку о предложениях на согласовании и активных агентах, хотя в шапке горят их счетчики.
4. Карточки на `/agents` занимают 6 вертикальных строк (на экране 1440x900 помещается 2.5 агента) и дублируют имя ветки рядом с `worktree_key`.
5. На `/tasks`, `/specs`, `/proposals` даты показаны сырым UTC (`2026-12-09 11:38 UTC`) без локального/относительного форматирования в браузере, а на `/tasks` две похожие ссылки (`Вся лента` и `Тред задачи ->`) спорят за внимание.
6. На `/architecture` описания контейнеров в SVG C1/C2 обрезаются троеточием раньше времени (`truncateSVGText`), а на табах стека (`go`) нет счетчика; на `/team` узкий `.tg-subtitle` переносит одинокое слово `Hub.` на вторую строку.

## What Changes

- **`/specs` (`internal/api/specs_page.go`):** очищать inline-Markdown (обратные кавычки `` ` ``, жирный `**`) в сниппете карточки спецификации.
- **Единый `.tg-page-head` (`templates/{inbox,tasks,agents,team}.html`):** убрать дублирующую верхнюю eyebrow-строку на этих страницах, чтобы H1 находился на одинаковой высоте на всех 7 вкладках.
- **Empty-state сводка `/inbox` (`internal/api/inbox_page.go`, `templates/inbox.html`):** при пустом «Для меня» показывать компактные ссылки на ожидающие предложения (`/proposals`) и активных агентов (`/agents`), если их > 0.
- **Компактные карточки `/agents` (`templates/agents.html`, `templates/styles.css`):** сжать верстку до 2-3 компактных строк, убрать дублирование имени ветки и добавить понятный tooltip на кнопку копирования `worktree_key`.
- **Локальное/относительное время и футер `/tasks` (`templates/ui_enhance.js`, `templates/tasks.html`):** автоматически форматировать `<time data-relative-time datetime="...">` в браузере (относительное/локальное время с UTC в `title`), а ссылку `Вся лента` на `/tasks` сделать спокойным вторичным линком.
- **`/architecture` и `/team` (`internal/api/architecture_svg.go`, `internal/api/architecture_page.go`, `templates/architecture.html`, `templates/styles.css`):** увеличить лимит символов описаний контейнеров в C2 SVG, добавить счетчики на табы стека (`go 1`), расширить `max-width` у `.tg-subtitle`.
- Добавить автотесты в `internal/api/simplify_web_ui_test.go`.

## Boundaries & Constraints

- **Always:**
  - Чистый Go + встроенные HTML/CSS/JS шаблоны без внешних сборок и фреймворков.
  - Сохранить все существующие тесты `editorial_ui_test.go` и `simplify_web_ui_test.go` зелеными.
- **Ask First:**
  - Если потребуется менять маршруты или JSON-схему Huma v2 API.
- **Never:**
  - Не трогать `internal/store/`, `internal/api/tasks_page.go`, `internal/api/decision_actions.go` и `templates/proposals.html` (заняты параллельной волной `fix-done-task-lease-cleanup-and-proposals`).

## Non-Goals

- Изменение логики `agent_leases` или статусов предложений (выполняется в `fix-done-task-lease-cleanup-and-proposals`).
