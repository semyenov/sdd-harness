# Delta Specification: action-pages (fix-pre-code-and-architecture-ui)

## ADDED Requirements

### Requirement: Глобальный сброс inline-стилей для `pre code` и спокойная стилизация `/architecture`
`styles.css` SHALL reset inline `code` pill styling (`background: transparent`, `padding: 0`, `border: 0`, `color: inherit`, `font-size: inherit`) for all `pre code` elements globally (not only inside `.tg-body`), SHALL style `.tg-arch-mermaid` as a clean monospaced code block on `var(--code-bg)` with `var(--text)` foreground, and SHALL style repository identifier `code` badges inside `.tg-arch-card` with muted surface tokens (`var(--surface)`, `var(--muted)`, `var(--border)`) and unified card depth (`var(--shadow-sm), var(--inset-highlight)`).

#### Scenario: Блок Mermaid и карточки на `/architecture` рендерятся без inline-code артефактов
- **GIVEN** страница `/architecture` содержит карточки `.tg-arch-card` и блок `<pre class="tg-arch-mermaid"><code>...</code></pre>` вне `.tg-body`
- **WHEN** браузер применяет `styles.css`
- **THEN** `pre code` сбрасывает `--inline-code-bg` и `--inline-code-text` в `background: transparent` и `color: inherit`, `.tg-arch-mermaid` использует `var(--code-bg)` и моноширинный шрифт с `line-height: 1.58`, а `.tg-arch-card code` использует спокойные мета-токены `var(--surface)` / `var(--muted)`.
