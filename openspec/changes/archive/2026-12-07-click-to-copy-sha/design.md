# Design: click-to-copy-sha

## Architecture

Точечное обновление SSR-шаблонов, CSS и `ui_enhance.js`:

1. **CSS (`.tg-copyable` в `internal/api/templates/styles.css`):**
   - Inline monospace-кнопка (`appearance: none`, `border: 1px dashed var(--border-strong)`, `background: var(--surface)`, `border-radius: 5px`, `padding: 1px 6px`, `cursor: pointer`, `font-family: ui-monospace, ...`).
   - `:hover` подсвечивает пунктир акцентным цветом (`border-color: var(--accent)`, `background: var(--accent-soft)`, `color: var(--link)`).
   - `.is-copied` кратковременно (1.4с) включает зеленую пунктирную обводку (`border-color: var(--ok-border)`, `background: var(--ok-bg)`, `color: var(--ok-text)`).
2. **Шаблоны (`spec_detail.html`, `action_page.html`, `review_page.html`, `specs.html`, `proposals.html`):**
   - Везде вместо пары `<code>...</code><button>Копировать</button>` рендерится один кликабельный токен `<button type="button" class="tg-copyable" data-copy-text="{{полный_SHA}}" title="Нажмите, чтобы скопировать">{{отображаемый_SHA}}</button>`.
   - На `/specs` и `/proposals` в `specOverviewItemView` / `proposalOverviewItemView` пробрасывается полный `FullSHA` (`CurrentSHA256` / `BlobSHA256`), чтобы клик по короткому SHA на карточке копировал полный 64-символьный SHA-256.
   - В `spec_detail.html` токен `Slug` в паспорте также оформлен как `.tg-copyable` (`data-copy-text="{{.Slug}}"`).
3. **JS (`internal/api/templates/ui_enhance.js`):**
   - `copyText` сохраняет `origLabel`, на 1.4с показывает `"Скопировано"` и добавляет/снимает класс `.is-copied` на кнопке (с защитой от двойного клика и plain-HTTP fallback).
4. **Информативность карточек `/specs` на PostgreSQL (`internal/api/inbox_page.go`):**
   - `PGStore.ListSpecs` не заполняет `SpecRecord.BodyText` (текст лежит в `materials` по `SourceMaterialID`). В `handleGetSpecsHTML` при пустом `s.BodyText` и непустом `s.SourceMaterialID` загружается материал через `deps.Repo.GetMaterial(ctx, s.SourceMaterialID)` с проверкой `ExposureActive` и зоны `confirmed`/`team`, после чего `extractSpecSummary` вычисляет реальный 2-строчный отрывок, `RequirementCount` и `ScenarioCount`.

## Code Map

- `internal/api/templates/styles.css` -- стили `.tg-copyable` (пунктирная обводка, hover, `.is-copied`).
- `internal/api/templates/ui_enhance.js` -- переключение класса `.is-copied` в `copyText`.
- `internal/api/page_templates.go`, `internal/api/inbox_page.go`, `internal/api/decision_actions.go` -- проброс полного `FullSHA` в карточки `/specs` и `/proposals`.
- `internal/api/templates/spec_detail.html`, `action_page.html`, `review_page.html`, `specs.html`, `proposals.html` -- замена отдельных кнопок копирования SHA на `.tg-copyable`.
- `internal/api/editorial_ui_test.go` -- тесты отсутствия кнопок «Копировать SHA»/«Копировать» рядом с SHA и наличия `.tg-copyable` + `data-copy-text` с полным SHA.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

- **2026-12-07 (Pass 1 -- Blind + Edge Case review):** `intent_gap=0`, `bad_spec=0`, `patch=0`, `defer=0`, `reject=0`. `addressed_findings`: none. Verified `.tg-copyable` dashed CSS, `is-copied` timer cleanup, full 64-char SHA copy on short tokens, `ExposureActive` + `confirmed`/`team` gate on `GetMaterial` in `handleGetSpecsHTML`, preserved `data-copy-code` and zero `<form>` on answered `/p/{id}`.

## Verification Strategy

- Автотесты в `internal/api/editorial_ui_test.go` на рендер `.tg-copyable`, отсутствие отдельных кнопок копирования SHA и сохранение `data-copy-code` на блоках кода.
- Полная проверка: `ctx agent check --dir <wt>`, `go test -race ./...`, `ctx agent spec validate --dir <wt> --change click-to-copy-sha`.
