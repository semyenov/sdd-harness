# Proposal: ui-components-wave2

## Why

Внедрить вторую волну унифицированных UI-компонентов CTX Hub на чистом Go SSR + Tailwind v4 со строгим CSP: единый компонент `Avatar` (варианты `human`, `agent`, `system`), доступные тумблеры `Switch` для переключения Push-уведомлений и флага «Уведомить» в форме ответа, а также быстрые команды в группе «Действия» палитры `Cmd+K`.

## What Changes

- Расширить спецификацию `web-ui-and-design-system` требованиями к унифицированному компоненту `Avatar` (`human`, `agent`, `system`), доступным тумблерам `Switch` (`role="switch"`) и группе «Действия» в палитре `Cmd+K`.
- Добавить компонент `Avatar` в `internal/api/views/components.templ` и привести к единому виду аватары в `nav.templ`, `team.html`, `thread.html` и `action_page.html`.
- Заменить текстовую кнопку Push в центре уведомлений (`nav.templ` + `ui_enhance.js`) и нативный чекбокс «Уведомить» в `thread.html` на доступные Tailwind-тумблеры без inline `style=""`.
- Добавить в палитру `Cmd+K` (`ui_enhance.js`) группу «Действия» с быстрыми командами (смена темы, переход в Таймлайн, Входящие и Предложения) с фильтрацией по русским и английским ключевым словам.

## Boundaries & Constraints

- **Always:** Preserve pure Go SSR, strict CSP (no inline `style=""`, no `http://` in HTML), and deterministic verification checks.
- **Ask First:** Any public API contract change, scope expansion, or breaking migration requires explicit human confirmation.
- **Never:** Bypass SDD phase gates, leak secrets, or silently alter approved requirements.

## Non-Goals

- Changes outside `web-ui-and-design-system` UI components and `Cmd+K` quick actions.
