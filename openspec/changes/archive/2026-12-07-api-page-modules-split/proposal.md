---
wave: 1
owned_paths:
  - internal/api/inbox_page.go
  - internal/api/thread_page.go
  - internal/api/tasks_page.go
  - internal/api/specs_page.go
  - internal/api/inbox_triage_test.go
---
# Proposal: api-page-modules-split

## Why

1. Файл `internal/api/inbox_page.go` разросся до 1692 строк и объединяет обработчики сразу четырех независимых SSR-страниц (`/inbox`, `/t/{task_id}`, `/tasks`, `/specs` и `/s/{slug}`), а также CRUD-формы мейнтейнеров и утилиты рендера Markdown/дерева сообщений. Такая монолитная структура повышает риск merge-конфликтов при параллельной работе и затрудняет сопровождение отдельных экранов.
2. В `internal/api/inbox_triage_test.go` наблюдается предсуществующий сбой теста `TestInboxTriageSpecDetailButtonMobileOrderAndH4Anchors`:
   - после унификации мобильного оглавления (`{{tocMobile .TOC}}` -> `<details class="tg-toc-mobile">`) тест продолжил искать устаревший класс `<details class="tg-spec-mobile-toc">` (и запрещать `<details class="tg-spec-mobile-toc" open>`);
   - после выноса `styles.css` во внешний версионированный ассет `/assets/styles.<hash>.css` (`{{baseCSSLink}}`) тест продолжил искать CSS-селекторы `.tg-spec-head` и `.tg-spec-body-wrap` напрямую в HTML-теле ответа, где теперь присутствуют HTML-классы `class="tg-spec-head"` / `class="tg-spec-body-wrap"` и `<link rel="stylesheet" href="/assets/styles.<hash>.css">`, а сами медиаправила мобильного порядка находятся во внешнем CSS;
   - кроме того, в `openspec/specs/action-pages/spec.md` сохранилось расхождение между более новым требованием с `<details class="tg-toc-mobile">` и более старым сценарием мобильной разметки `/s/{slug}`, ссылающимся на `<details class="tg-spec-mobile-toc">`.

## What Changes

- Разделение монолитного `internal/api/inbox_page.go` (1692 строки, пакет `api`) на четыре модульных файла по страницам без изменения HTTP-маршрутов, шаблонов, ACL, CSRF, SSE и бизнес-логики:
  - `internal/api/inbox_page.go` -- регистрация маршрутов (`registerInboxAndThreadHTMLRoutes`), `audienceLabel`, обработчик `/inbox` и хелперы выборки/URL/пустого состояния;
  - `internal/api/thread_page.go` -- обработчики `/t/{task_id}` и `/t/{task_id}/reply`, `buildTaskThreadView`, форматирование статусов/ролей/имен, дерево сообщений `orderThreadMessagesTree`, `buildQuoteSnippet`, `formatRefVersionLabel`;
  - `internal/api/tasks_page.go` -- обработчик `/tasks` (`handleGetTasksHTML`);
  - `internal/api/specs_page.go` -- обработчики `/specs`, `/specs/maintainers`, `/specs/maintainers/delete`, `/s/{slug}` и вспомогательные функции `stripDuplicateLeadingH1`, `isSetextH1Underline`, `nonEmptyPrefix`.
- Устранение расхождения в спецификации `action-pages` (`MODIFIED Requirements` для мобильного порядка чтения на `/s/{slug}`: унифицированный `<details class="tg-toc-mobile">` и проверка правил мобильного порядка во внешнем версионированном `/assets/styles.<hash>.css`).
- Исправление `TestInboxTriageSpecDetailButtonMobileOrderAndH4Anchors` в `internal/api/inbox_triage_test.go`: проверка унифицированного `<details class="tg-toc-mobile">` (свернутого по умолчанию), HTML-атрибутов `class="tg-spec-head"`, `class="tg-spec-body-wrap"`, `data-spec-layout="true"`, ссылки на внешний стиль `uiAssets.styles.path` и реального содержимого внешнего CSS с правилами мобильного порядка `@media (max-width: 1039px)` (`order: 1..4`) без потери ни одной существующей проверки.

## Boundaries & Constraints

- **Always:**
  - Сохранить 100% обратную совместимость всех маршрутов, статусов HTTP, проверок аутентификации до чтения БД, ACL, CSRF-валидации, HTML-разметки, SSE-событий и имен внутренних функций пакета `api`.
  - В `TestInboxTriageSpecDetailButtonMobileOrderAndH4Anchors` сохранять все проверки: текст кнопки `"Открыть согласование"`, структуру `.tg-split` / `.tg-aside`, свернутый мобильный TOC, экранирование `<script>`, якорь `<h4 id="sec-scenario-token-refresh">`, состав `.tg-toc` (только `h2`/`h3`), а также проверку мобильного порядка через HTML-классы и внешний CSS-ассет.
  - Проводить все изменения строго внутри owned_paths в рамках чистого Go (`go 1.26+`) без внешних рантаймов.
- **Ask First:**
  - Любое изменение публичного HTTP/HTML-контракта, маршрутов, шаблонов `internal/api/templates/*`, CSS-правил или перечня owned_paths требует явного согласования с человеком.
- **Never:**
  - Не изменять `internal/api/page_templates.go`, `internal/api/server.go`, `internal/api/templates/*`, `internal/store/*` (файлы вне области данного изменения и/или принадлежащие параллельному треку `actor-access-lifecycle`).
  - Не ослаблять проверки мобильного порядка, ACL, CSRF или экранирования HTML в тестах.
  - Не обходить гейты фаз SDD и не вносить правки в production-код до утверждения спецификации.

## Non-Goals

- Изменение визуального дизайна, шаблонов HTML, CSS-стилей, JS-скриптов или роутинга.
- Рефакторинг других файлов в `internal/api/` (`page_templates.go`, `action_pages.go`, `server.go`, `events_page.go`, `proposals_page.go`).
- Изменения в `internal/store/`, базе данных, API-контрактах или CLI.
