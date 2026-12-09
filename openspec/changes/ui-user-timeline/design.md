# Design: ui-user-timeline

## Architecture

Страница `GET /timeline` реализуется как серверный SSR-раздел CTX Web UI поверх существующего журнала событий `deps.Repo.ListEventsBefore` с обязательной проверкой аутентификации (`authenticateHTTPRequest`) до чтения из БД и ACL-фильтрацией каждого события через `canActorSeeEvent`.

Ключевые компоненты:
- **Классификация и важность (`internal/api/timeline_page.go`):** каждое событие сопоставляется с:
  - семантическим тоном из 5-цветной матрицы: `ok` (утверждено/смержено/ответ по запросу/формальное решение/обновлена спецификация), `warn` (чекпоинт/ожидание/новое предложение/запрос действия), `accent` (вопрос/сообщение в треде/создана или обновлена задача/активность агента), `danger` (конфликт/отклонено), `neutral` (инфо/системные события);
  - признаком важности (`IsImportant`): в режиме `important` (по умолчанию) скрывается технический шум (`git.doc_updated`, `source.synced`, `context.updated`, `admission.recorded`, `task.pins_updated`, рутинные L0-переходы и heartbeat-события), оставляя решения, чекпоинты, предложения, вопросы и вехи задач;
  - каноническим URL в 1 клик (`/tasks/{id}`, `/pages/{id}`, `/proposals/{id}` или `/proposals`, `/specs/{slug}`, `/reviews/{id}`).
- **Схлопывание подряд идущих системных событий:** в режиме `all` подряд идущие однотипные системные события внутри одной временной группы схлопываются в один узел с бейджем количества (`xN`).
- **Группировка по времени:** события раскладываются по 5 группам относительно текущего времени `now`:
  - `Сейчас` (`< 10 мин`)
  - `Последний час` (`10 мин .. < 60 мин`)
  - `Сегодня` (та же календарная дата UTC, `>= 60 мин`)
  - `Вчера` (предыдущая календарная дата UTC)
  - `Ранее` (старше вчерашнего дня)
- **Представление (`internal/api/views/timeline.templ`):** рендерится через `BaseLayout` с `ActiveNav: "timeline"`, вертикальной линией-нитью слева, цветными узлами 5-цветной матрицы, переключателем `Важное | Всё` (`?mode=important` / `?mode=all`) с HTMX-обновлением `#timeline-list-wrap`, без inline `style=""` и `http://`.
- **Навигация:** пункт «Таймлайн» добавляется в секцию «Работа» левого меню (`internal/api/views/nav.templ`), иконка `icon.Activity` в `internal/api/views/icons.templ`, хоткей `g l` и пункт палитры `Ctrl+K` в `internal/api/templates/ui_enhance.js`.

## Code Map

- `internal/api/timeline_page.go` -- обработчик `GET /timeline`, классификация, 5-цветная матрица, фильтр `important|all`, схлопывание системных событий и группировка по времени.
- `internal/api/views/timeline.templ` -- Templ-шаблон страницы таймлайна с вертикальной нитью и цветными узлами.
- `internal/api/views/nav.templ` -- пункт «Таймлайн» в левом меню, заголовок и хоткей `g l`.
- `internal/api/views/icons.templ` -- иконка `icon.Activity` для ключа `"timeline"`.
- `internal/api/inbox_page.go` -- регистрация маршрута `GET /timeline`.
- `internal/api/templates/ui_enhance.js` -- хоткей `g l`, пункт палитры `Ctrl+K` и SSE-цель для `/timeline`.
- `internal/api/timeline_page_test.go` -- автоматизированные тесты для всех сценариев OpenSpec.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- `go vet ./...`
- `go test -race ./internal/api/...`
- `ctx agent spec validate --dir .worktrees/feat-ui-user-timeline --change ui-user-timeline`
- `ctx agent arch check --dir .worktrees/feat-ui-user-timeline`
