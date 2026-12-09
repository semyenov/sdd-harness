---
wave: 1
depends_on: []
owned_paths:
  - internal/api/templates/styles.css
  - internal/api/editorial_ui_test.go
---
# Proposal: Сброс inline-стилей для `pre code` и визуальная полировка `/architecture` (fix-pre-code-and-architecture-ui)

## Why

На странице `/architecture` (и в любых `<pre><code>` блоках вне `.tg-body`) глобальное правило `.tg-body code, code` (`styles.css:1174`) применяет inline-подсветку (`--inline-code-bg`, `--inline-code-text`, `padding: 0.12em 0.36em`) к `<code>` внутри `<pre class="tg-arch-mermaid">`, тогда как сброс `.tg-body pre code` (`styles.css:1198`) ограничен только контейнером `.tg-body`. В результате блок «Экспорт диаграммы (Mermaid)» рендерится с обрывчатыми кораллово-красными inline-пилюлями на каждой строке вместо чистого кодового блока.

Кроме того, карточки `.tg-arch-card` и мета-идентификаторы репозиториев `.tg-arch-title-row code` / `.tg-arch-dep code` выбиваются из спокойной editorial-палитры: используют яркий `--inline-code-text` вместо приглушенных мета-пилюль и не имеют `--inset-highlight`.

## What Changes

1. Расширить сброс `pre code` в `internal/api/templates/styles.css` с `.tg-body pre code` до `pre code, .tg-body pre code` (`background: transparent; padding: 0; border: 0; border-radius: 0; color: inherit; font-size: inherit; overflow-wrap: normal; display: block;`).
2. Доработать стили `.tg-arch-mermaid`, `.tg-arch-card` и `.tg-arch-title-row code` / `.tg-arch-dep code` / `.tg-arch-card .tg-muted-meta code` в `internal/api/templates/styles.css`:
   - `.tg-arch-mermaid`: `background: var(--code-bg); color: var(--text); font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace; line-height: 1.58;`.
   - `.tg-arch-card`: `box-shadow: var(--shadow-sm), var(--inset-highlight);`.
   - `.tg-arch-card code`: спокойный мета-стиль (`background: var(--surface); color: var(--muted); border: 1px solid var(--border); font-size: 12px;`).
3. Добавить CSS-контрактные проверки в `internal/api/editorial_ui_test.go`.

## Impact

- Блок Mermaid на `/architecture` и все `<pre><code>` вне `.tg-body` рендерятся как аккуратные моноширинные блоки без inline-пилюль.
- Карточки `/architecture` визуально согласованы с остальным editorial-дизайном (light + dark).
