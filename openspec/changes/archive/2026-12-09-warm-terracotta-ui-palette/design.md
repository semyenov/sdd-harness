# Design: Теплая терракотовая палитра, типографика и отступы (`warm-terracotta-ui-palette`)

## Architecture

Все изменения локализованы в `internal/api/templates/styles.css` (единый источник CSS-токенов, типографики и вертикального ритма) и проверяются unit-тестом в `internal/api/warm_palette_typography_test.go`.

### Цветовые токены
- **Light (`:root`):**
  - `--accent: #b5522d`, `--accent-hover: #9a4221`, `--accent-soft: #f7e6de`, `--accent-border: #dfa58c`, `--link: #a64926`
  - `--ok-bg: #f1f5ef`, `--ok-border: #c5d6bf`, `--ok-text: #3d6342`, `--ok-dot: #517d56`
  - `--hl-str: #3d6342`, `--hl-fn: #9a4221`, `--hl-add-bg: rgba(81, 125, 86, 0.12)`
- **Dark (`@media (prefers-color-scheme: dark)` и `:root[data-theme="dark"]`):**
  - `--accent: #e08a64`, `--accent-hover: #eba382`, `--accent-soft: #2e1d16`, `--accent-border: #8c4a2f`, `--accent-text: #1c120e`, `--link: #e08a64`
  - `--ok-bg: rgba(107, 152, 113, 0.14)`, `--ok-border: rgba(143, 184, 148, 0.28)`, `--ok-text: #9ec4a3`, `--ok-dot: #74a67b`
  - `--hl-str: #9ec4a3`, `--hl-add-bg: rgba(116, 166, 123, 0.16)`

### Типографика и отступы
- `.tg-page-head`: `margin-bottom: var(--space-5);`
- `.tg-page-head .tg-subtitle`: `margin-bottom: 0; max-width: 68ch;` (устранение двойного нижнего отступа).
- `.tg-page-head h1.tg-title`: `letter-spacing: -0.025em; line-height: 1.2; font-weight: 700; margin-bottom: var(--space-2);`
- `.tg-mail-item`: `border: 1px solid var(--border); gap: var(--space-2);`
- `.tg-section`: `padding-top: var(--space-6); margin-top: 28px;`

## Code Map

- `internal/api/templates/styles.css` -- обновление цветовых токенов (`:root`, dark media, `[data-theme="dark"]`), типографики и отступов.
- `internal/api/warm_palette_typography_test.go` -- тест на отсутствие старых бирюзово-зеленых токенов, наличие новой терракотовой/оливковой палитры в обеих темах и правил типографики/отступов.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

- 2026-12-09 (pass 1, self-review): `intent_gap=0`, `bad_spec=0`, `patch=0`, `defer=0`, `reject=0`. Все 3 блока тем (`:root`, dark media, `[data-theme="dark"]`) синхронизированы, старые бирюзовые/изумрудные токены удалены, `TestWebDesignVerticalRhythmAndGridCalibration` и `TestWarmTerracottaPaletteAndTypography` пройдены.

## Verification Strategy

- Автоматический тест `TestWarmTerracottaPaletteAndTypography` в `internal/api/warm_palette_typography_test.go`.
- Полный прогон `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.
