# Design: fix-pre-code-and-architecture-ui

## Root Cause

В `internal/api/templates/styles.css:1174` задано глобальное правило:
```css
.tg-body code, code {
  background: var(--inline-code-bg);
  color: var(--inline-code-text);
  padding: 0.12em 0.36em;
  border-radius: 4px;
  ...
}
```
А сброс на строке 1198 ограничен только `.tg-body pre code`. Поэтому `<pre class="tg-arch-mermaid"><code>{{.Mermaid}}</code></pre>` в `internal/api/templates/architecture.html:77` получает inline-фон и цвет `--inline-code-text` на каждой строке.

## Changes

1. **`internal/api/templates/styles.css`:**
   - Строка 1198: расширить селектор до `pre code, .tg-body pre code` со сбросом `background: transparent; padding: 0; border: 0; border-radius: 0; color: inherit; font-size: inherit; overflow-wrap: normal; display: block;`.
   - Секция `/* Architecture C4 Map (/architecture) */`:
     - `.tg-arch-card`: `box-shadow: var(--shadow-sm), var(--inset-highlight);`.
     - `.tg-arch-card code`: спокойный стиль мета-идентификаторов (`background: var(--surface); color: var(--muted); border: 1px solid var(--border); font-size: 12px; padding: 2px 6px;`).
     - `.tg-arch-mermaid`: `background: var(--code-bg); color: var(--text); font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace; font-size: 12.5px; line-height: 1.58;`.
2. **`internal/api/editorial_ui_test.go`:**
   - Проверить в CSS-контракте наличие глобального сброса `pre code` (с `background: transparent` и `color: inherit`), `.tg-arch-mermaid` с `background: var(--code-bg)` и `.tg-arch-card code` с `color: var(--muted)`.

## Verification

- `go vet ./...`
- `go test -race ./internal/api/...`
- `ctx agent spec validate --change fix-pre-code-and-architecture-ui`
