# Design: Кнопка копирования ссылки на страницах /p/{id} и /s/{slug}

## Architecture

Изменение полностью локализовано в слое встроенных SSR-шаблонов и клиентского улучшения `internal/api/templates/`:

1. **Единый клиентский обработчик (`ui_enhance.js`)**:
   - Расширяет существующий делегированный `click`-обработчик поддержкой `[data-copy-url]`.
   - Значение `data-copy-url` (например, `/p/<id>` или `/s/<slug>`) преобразуется в абсолютный URL через `new URL(raw, window.location.origin).href` (если атрибут пустой -- используется `window.location.origin + window.location.pathname`).
   - Вспомогательная функция `copyText(text, btn)` определяет целевой узел подписи `const labelEl = btn.querySelector("[data-copy-label]") || btn;`, чтобы сохранять дочерние элементы кнопки (например, индикатор/стрелку справа), при этом сохраняя прежнее поведение для `.tg-copyable` и `.tg-copy-btn` без `[data-copy-label]`.
2. **Шаблоны SSR (`action_page.html`, `spec_detail.html`)**:
   - На `/p/{id}` в `.tg-aside-actions` добавляется кнопка `<button type="button" class="tg-aside-link" data-copy-url="/p/{{.ID}}" title="Скопировать ссылку на страницу"><span data-copy-label>Скопировать ссылку</span><span aria-hidden="true">#</span></button>`.
   - На `/s/{slug}` блок `.tg-aside-actions` выносится из-под `{{if .CanOpenDecision}}`, чтобы кнопка `<button type="button" class="tg-aside-link" data-copy-url="/s/{{.Slug}}" title="Скопировать ссылку на спецификацию"><span data-copy-label>Скопировать ссылку</span><span aria-hidden="true">#</span></button>` была доступна всем авторизованным читателям; форма утверждения остается внутри `{{if .CanOpenDecision}}`.
3. **Стили (`styles.css`)**:
   - Для `button.tg-aside-link` добавляются `width: 100%; border: 0; cursor: pointer; font: inherit; text-align: left;`, чтобы кнопка визуально совпадала с ссылками `.tg-aside-link`.
   - Для `.tg-aside-link.is-copied` задается подсветка успешного копирования (`background: var(--ok-bg); color: var(--ok-text);`), согласованная с `.tg-copyable.is-copied`.

## Code Map

- `internal/api/templates/ui_enhance.js` -- делегированный обработчик `[data-copy-url]` и поддержка `[data-copy-label]` внутри `copyText`.
- `internal/api/templates/action_page.html` -- кнопка «Скопировать ссылку» с `data-copy-url="/p/{{.ID}}"` в `.tg-aside-actions`.
- `internal/api/templates/spec_detail.html` -- постоянный блок `.tg-aside-actions` с кнопкой «Скопировать ссылку» (`data-copy-url="/s/{{.Slug}}"`) и сохранением условной формы утверждения.
- `internal/api/templates/styles.css` -- стили для `button.tg-aside-link` и состояния `.tg-aside-link.is-copied`.
- `internal/api/editorial_ui_test.go` -- автоматизированные тесты SSR-рендера кнопок копирования ссылки на `/p/{id}` и `/s/{slug}`, сохранения `.tg-copyable` SHA-256 и наличия обработчика `data-copy-url` в `ui_enhance.js`.

## Spec Change Log

<!-- Append-only: engineering clarifications recorded during implementation/review -->

## Review Triage Log

- **2026-12-07 (Pass 1, Blind Hunter + Edge Case Hunter):** `intent_gap=0`, `bad_spec=0`, `patch=3` (`medium=1`, `low=2`), `defer=0`, `reject=0`.
  - `addressed_findings`:
    1. `[medium, blind+edge]` `spec_detail.html:52` / `inbox_page.go:1433` / `page_templates.go:608`: добавлено поле `CanonicalPath: "/s/" + url.PathEscape(spec.Slug)` для корректного экранирования спецсимволов/UTF-8 в `data-copy-url`, добавлен тест с `spec#v2?тест` в `editorial_ui_test.go`.
    2. `[low, blind+edge]` `ui_enhance.js:67-88`: добавлена повторная очистка `btn._copyTimer` после `await navigator.clipboard.writeText` перед установкой нового `setTimeout` (защита от утечки таймера при быстром двойном клике).
    3. `[low, blind]` `ui_enhance.js:99-111`: добавлена проверка `parsed.origin === window.location.origin` в обработчике `[data-copy-url]`.

## Verification Strategy

- `go test ./internal/api -run "TestEditorial"` -- проверка SSR-рендера `/p/{id}`, `/s/{slug}`, `data-copy-url`, `.tg-copyable` и встроенного JS `ui_enhance.js` (сценарии из `specs/action-pages/spec.md`).
- `ctx agent check --dir <wt>` -- полный набор проверок репозитория (`.harness/checks.json`).
