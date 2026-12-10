---
title: Чистый Go templ SSR, удаление legacy html/template и синхронизированный переключатель документов
status: accepted
scope: service
affects_c4:
  - ctx-serve
  - internal/api
  - internal/api/views
---
# ADR-0002: Чистый Go templ SSR, удаление legacy html/template и синхронизированный переключатель документов

## Контекст и постановка задачи

Веб-интерфейс `cmd/ctx-serve` исторически строился поверх строковых шаблонов `html/template`. Это приводило к отсутствию проверки типов на этапе компиляции, дублированию разметки и неудобству навигации по длинным многодокументным чекпоинтам OpenSpec на `/pages/{id}`.

## Принятое решение

1. **Типобезопасный SSR на чистом Go и `templ`:** весь серверный рендеринг переведен в `internal/api/views/*.templ` (`InboxPage`, `InboxPreview`, `ActionPage`, `ReviewPage` и др.) с переиспользуемыми компонентами в `internal/api/views/ui/` и клиентской интерактивностью на `htmx`, `idiomorph`, `alpine.csp` и модульном vanilla JS (`internal/api/templates/ui/00_core.js` .. `99_boot.js`).
2. **Полное удаление исполнения legacy `html/template`:** все `.html`-шаблоны и `template.New`/`template.Must` удалены из `internal/api/`. Тип `template.HTML` сохранен только как маркер предварительно санитизированного Markdown/SVG для `@templ.Raw(...)`.
3. **Синхронизированный переключатель документов на `/pages/{id}`:** в `internal/api/views/action_page.templ` добавлена верхняя горизонтальная панель `[data-doc-tabs]` над `.ctx-body` (`proposal.md`, `design.md`, `tasks.md`, `spec.md`, `Все`), синхронизированная с правой навигацией через `applyDocTab` в `internal/api/templates/ui/60_doc_ui.js`.

## Последствия

- Ошибки контрактов между хендлерами и шаблонами выявляются компилятором Go.
- Единый бинарник `cmd/ctx-serve` без Node.js/Bun/TypeScript runtime.
- Изменения `.templ` требуют перегенерации `*_templ.go` (`templ generate`).
