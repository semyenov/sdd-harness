---
wave: 2
depends_on:
  - adopt-oapi-codegen-hubclient
owned_paths:
  - go.mod
  - go.sum
  - openspec/architecture.yaml
  - internal/api/views/
  - internal/api/page_templates.go
  - internal/api/ui_assets.go
  - internal/api/action_pages.go
  - internal/api/agents_page.go
  - internal/api/architecture_page.go
  - internal/api/decision_actions.go
  - internal/api/events_page.go
  - internal/api/inbox_page.go
  - internal/api/review_page.go
  - internal/api/specs_page.go
  - internal/api/tasks_page.go
  - internal/api/team_page.go
  - internal/api/thread_page.go
  - internal/api/templates/login.html
  - internal/api/templates/agents.html
  - internal/api/templ_ssr_test.go
---
# Proposal: Внедрение templ для SSR-каркаса и типобезопасных компонентов (adopt-templ-ssr-layout)

## Why

В `internal/api/page_templates.go` (882 строки) общие фрагменты HTML-интерфейса (`hubTopNavHTML`, `hubUIFooterHTML`, `renderTOCMobileHTML`, `renderTOCDesktopHTML`) собираются вручную через `strings.Builder` и конкатенацию строк с ручными вызовами `stdhtml.EscapeString`. Одновременно все 13 шаблонов в `internal/api/templates/*.html` дублируют один и тот же каркас `<!doctype html>`, `<html lang="ru">`, `<head>`, `{{themeBootScript}}`, `{{baseCSSLink}}`, `{{topNavShell ...}}`, `<main class="tg-shell" data-stream-epoch=... data-stream-cursor=...>`, `{{uiFooter}}`. Кроме того, в `internal/api/page_templates.go` остались неиспользуемые `htmxJS` и `baseCSS` в `baseTemplateFuncs`.

Внедрение `github.com/a-h/templ` решает эти проблемы в полном соответствии с инвариантами проекта:
- шаблоны `.templ` компилируются в чистый Go (`*_templ.go`), без Node.js, Bun, TypeScript или Python;
- параметры компонентов строго типизированы на этапе компиляции Go, а контекстное HTML/URL-экранирование выполняется автоматически;
- единый каркас `BaseLayout` и переиспользуемые компоненты (`TopNav`, `UIFooter`, `TOCMobile`, `TOCDesktop`) устраняют дублирование и ручную склейку HTML.

Зависимость `depends_on: [adopt-oapi-codegen-hubclient]` (волна 2) задана для исключения конфликтов слияния в `go.mod`, `go.sum` и `openspec/architecture.yaml`.

## What Changes

1. **Пакет типобезопасных SSR-компонентов `internal/api/views/`**:
   - Зарегистрировать `internal/api/views` в `openspec/architecture.yaml` внутри компонента `api` (`packages`).
   - Добавить зависимость `github.com/a-h/templ` в `go.mod` / `go.sum` и директиву `//go:generate` для воспроизводимой генерации `*_templ.go` через `go run github.com/a-h/templ/cmd/templ@latest generate`.
   - Вынести общий shell-каркас в `internal/api/views/layout.templ` (`layout_templ.go`):
     - `BaseLayout` -- общий HTML5-каркас (`<head>`, `themeBootScript`, версионированный `<link rel="stylesheet">`, а для авторизованных страниц -- `@TopNav`, `<main class="tg-shell" data-stream-epoch=... data-stream-cursor=...>`, `@UIFooter`);
     - `TopNav` -- верхняя навигационная панель (`CTX`, основные разделы, `#tg-more-popover`, кнопка `Ctrl+K`, `#tg-prefs-popover`, `#tg-htmx-bar`);
     - `UIFooter` -- диалог `#tg-cmdk`, уведомление `#tg-sse-toast`, подключение `htmx` + конфигурация `htmx.config` (`allowEval=false`, `selfRequestsOnly=true`, `includeIndicatorStyles=false`) и `ui_enhance.js`;
     - `TOCMobile` и `TOCDesktop` -- мобильное (`<details class="tg-toc-mobile">`) и десктопное (`<nav class="tg-aside-card tg-toc-desktop">`) оглавление.
2. **Замена ручной склейки HTML в `internal/api/page_templates.go`**:
   - Перевести `hubTopNavHTML`, `hubUIFooterHTML`, `renderTOCMobileHTML` и `renderTOCDesktopHTML` на рендер соответствующих `templ.Component` из `internal/api/views`, сохранив 100% идентичность DOM-структуры, CSS-классов, `id`, `aria-*`, `hx-boost`, `popovertarget`, `data-count`, `data-agents-state`, `data-stream-epoch`, `data-stream-cursor` и строгого CSP без inline `style=`.
   - Сохранить обратную совместимость `baseTemplateFuncs` для остальных 11 страниц на `html/template`, чтобы миграция была инкрементальной.
   - Удалить мертвые `htmxJS` и `"baseCSS"` в `internal/api/page_templates.go` (сохранив `telegraphBaseCSS` и `uiEnhanceJS`, используемые существующими тестами).
3. **Эталонный пилот двух страниц на `@BaseLayout(...)`**:
   - Перевести `internal/api/templates/login.html` -> `internal/api/views/login.templ` (`LoginPage`, неавторизованный режим `BaseLayout` без `TopNav`, `UIFooter`, `data-stream-epoch`, `data-logout`), заменить все вызовы `loginPageTmpl.Execute` на единый хелпер `renderLoginPage(w)`, удалить `loginPageTmpl` и `templates/login.html`.
   - Перевести `internal/api/templates/agents.html` -> `internal/api/views/agents.templ` (`AgentsPage`, авторизованный режим `BaseLayout` с `TopNav`, HTMX-вкладками фильтров, карточками активных агентов, `<progress>`, CSRF-формой освобождения lease), удалить `agentsPageTmpl` и `templates/agents.html`.

## Boundaries & Constraints

- **Always:**
  - Чистый Go (`go 1.26+`), нулевые JS/Node.js-инструменты сборки; сгенерированные `*_templ.go` коммитятся в репозиторий, чтобы `go build` и `go test` работали без запуска кодогенератора.
  - 100% сохранение существующих HTTP-заголовков безопасности (`Content-Security-Policy: actionPageCSP`, `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`) и нулевое количество inline-атрибутов `style="..."`.
  - Сохранение всех существующих тестов (`editorial_ui_test.go`, `simplify_web_ui_test.go`, `rebrand_ctx_test.go`, `agents_page_test.go`, `ui_search_test.go`, `unified_hub_test.go`) без ослабления проверок.
- **Ask First:**
  - Изменение визуального дизайна, CSS-токенов, маршрутов URL, HTMX-атрибутов или контракта `actionPageCSP`.
  - Массовый перевод оставшихся 11 шаблонов (`inbox.html`, `tasks.html`, `specs.html`, `spec_detail.html`, `proposals.html`, `events.html`, `team.html`, `thread.html`, `action_page.html`, `review_page.html`, `architecture.html`) в рамках этого же изменения.
- **Never:**
  - Не добавлять внешние CDN, inline `style="..."` или `templ.Raw` для пользовательских/недоверенных данных (предотвращение XSS).
  - Не нарушать границы C3-архитектуры (`internal/api/views` не импортирует `internal/api`, чтобы исключить циклические зависимости).
  - Не пропускать `ctx agent arch check` и `go test -race ./...`.

## Non-Goals

- Перевод оставшихся 11 страниц `internal/api/templates/*.html` на `templ` (выполняется последующими инкрементальными изменениями по созданному эталону).
- Изменение `styles.css`, `ui_enhance.js`, `htmx.min.js` или механизма версионирования статики `internal/web.AssetRegistry`.
- Изменение HTTP REST API (Huma v2), SSE-протокола или схемы БД PostgreSQL.
