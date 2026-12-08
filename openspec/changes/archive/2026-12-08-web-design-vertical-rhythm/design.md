# Design: web-design-vertical-rhythm

## Architecture

Изменение ограничено слоем представления Go SSR (`internal/api/templates/styles.css` и 7 списочных HTML-шаблонов) без модификации бизнес-логики, контрактов API, БД или клиентского JS (`ui_enhance.js`).

### 1. Единая горизонтальная сетка и комфортная ширина чтения

- `.tg-topnav` сохраняет контракт `max-width: 1240px; padding: 10px 20px;` (совместимо с `TestTopNavSingleRowDesktopAndResponsiveLayout`).
- `main.tg-shell` выравнивается по той же оси:
  ```css
  main.tg-shell {
    max-width: 1240px;
    margin: 0 auto;
    padding: var(--space-5) var(--space-5) 80px;
  }
  ```
- На страницах чтения (`/p/{id}`, `/t/{id}`, `/s/{slug}`, `/r/{id}`, `/review/{id}`) 2-колоночный макет `.tg-split` использует:
  ```css
  .tg-split {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(268px, 300px);
    gap: var(--space-8);
    align-items: start;
    justify-content: space-between;
  }
  ```
- Для предотвращения чрезмерно длинных строк текста при ширине контейнера `1240px` проза и подзаголовки ограничиваются комфортной длиной строки `max-width: 72ch` (`.tg-body`, `.tg-subtitle`). При этом блоки кода (`.tg-codeblock`) и таблицы (`.tg-table-wrap`) внутри `.tg-main-col` сохраняют читаемость без обрезания контейнером.

### 2. Шкала вертикального ритма 4px/8px (`:root` токены)

В `:root` добавляются базовые токены интервалов:
```css
--space-1: 4px;
--space-2: 8px;
--space-3: 12px;
--space-4: 16px;
--space-5: 20px;
--space-6: 24px;
--space-8: 32px;
```

Привязка ключевых структурных элементов к токенам:
- `main.tg-shell`: `padding: var(--space-5) var(--space-5) 80px;` (`padding-top: 20px`, `padding-inline: 20px`).
- `.tg-page-head`: `margin-bottom: var(--space-4);` (`16px`).
- `.tg-filters-stack`: `gap: var(--space-2); margin-bottom: var(--space-4);` (`8px` / `16px`).
- `.tg-mail-list` и `.tg-agents-cards`: `gap: var(--space-3);` (`12px`).
- `.tg-inbox-zone + .tg-inbox-zone`: `margin-top: var(--space-6);` (`24px`).
- `.tg-body`: `margin-bottom: var(--space-6);` (`24px`), `.tg-body h2` (`margin: var(--space-8) 0 var(--space-3); padding-bottom: var(--space-2);`), `.tg-body h3` (`margin: var(--space-6) 0 var(--space-2); padding-top: var(--space-4);`), `.tg-body p` (`margin: 0 0 var(--space-4);`), `.tg-codeblock` (`margin: var(--space-4) 0;`).
- `.tg-kv`: `gap: var(--space-2);` (`8px`).

### 3. Компактная шапка списочных страниц и чистота HTML

- Типографика заголовка списочных страниц scoped-правилом `.tg-page-head h1.tg-title`:
  ```css
  .tg-page-head h1.tg-title {
    font-size: clamp(22px, 2.2vw, 26px);
    line-height: 1.25;
    margin-bottom: var(--space-1);
  }
  ```
  На страницах чтения (`action_page.html`, `thread.html`, `spec_detail.html`, `review_page.html`) `h1.tg-title` находится вне `.tg-page-head` и сохраняет редакционный масштаб.
- В `.tg-kicker` всех 7 списочных шаблонов (`inbox.html`, `tasks.html`, `agents.html`, `proposals.html`, `specs.html`, `events.html`, `team.html`) удаляется дублирующая пара `<span class="tg-sep">·</span>` + `<span>{{.ActorName}} (<code>{{.ActorID}}</code>)</span>`.
- В `inbox.html` строго сохраняется `<span id="inbox-selection-kicker" class="tg-status-inline accent">...</span>` внутри `.tg-kicker` и все атрибуты `hx-select-oob`.
- В `events.html` удаляются все inline `style="..."`: кнопка поиска использует `.tg-btn.secondary.tg-btn-search`, отступы пустого состояния используют `.tg-mt-4` и `.tg-mt-10`, а ссылка перехода к целевому объекту события использует отдельный класс `.tg-event-target-link`.

### 4. Единая оптическая высота контролов тулбара (36px / 28px)

- Основные контролы тулбара выравниваются по высоте `36px` и `align-items: center`:
  - `.tg-tabs`: `min-height: 36px; padding: 3px; align-items: center;`
  - `.tg-tab`: `height: 28px; display: inline-flex; align-items: center; padding: 0 var(--space-3);`
  - `.tg-search-bar input.tg-input`: `height: 36px; padding: 0 var(--space-3);`
  - `.tg-btn.tg-btn-search`: `height: 36px; padding: 0 14px; display: inline-flex; align-items: center; justify-content: center;`
- Вторичные фильтры `.tg-chip`:
  - `height: 28px; display: inline-flex; align-items: center; padding: 0 10px;`

### 5. Спокойный editorial hover и чистка CSS

- `.tg-mail-item:hover` заменяет `box-shadow: var(--shadow-md);` на `border-color: var(--border-strong); box-shadow: var(--shadow-sm);`.
- Дублирующееся правило `.tg-agent-actions` (строки 1812-1818 в `styles.css`) удаляется; сохраняется единственное каноническое правило `.tg-agent-actions` с `gap: var(--space-2); padding-top: var(--space-2); border-top: 1px solid var(--border);`.

### 6. Вертикальный баланс страниц чтения

- `html { scroll-padding-top: 72px; }` и `.tg-aside { top: 68px; max-height: calc(100vh - 88px); }` синхронизированы с фактической однострочной высотой `.tg-topbar-wrap` (~52px).
- Для страниц с закрепленной панелью действий `.tg-action-dock` добавляется правило `main.tg-shell:has(.tg-action-dock) { padding-bottom: 96px; }` (и достаточный отступ `.tg-footer` до дока), гарантирующее отсутствие перекрытия `.tg-footer` при прокрутке.

## Code Map

- `internal/api/templates/styles.css` -- токены `--space-1`..`--space-8`, выравнивание `main.tg-shell` (`1240px`), `.tg-split` и `max-width: 72ch`, компактный `.tg-page-head` / `.tg-page-head h1.tg-title`, единая высота контролов `36px`/`28px`, спокойный hover `.tg-mail-item:hover`, удаление дубля `.tg-agent-actions`, класс `.tg-event-target-link`, калибровка `scroll-padding-top: 72px`, `.tg-aside { top: 68px }` и `main.tg-shell:has(.tg-action-dock)`.
- `internal/api/templates/inbox.html` -- удаление дубля `ActorName (ActorID)` из `.tg-kicker` при сохранении `#inbox-selection-kicker` и всех `hx-select-oob`.
- `internal/api/templates/tasks.html` -- удаление дубля `ActorName (ActorID)` из `.tg-kicker`.
- `internal/api/templates/agents.html` -- удаление дубля `ActorName (ActorID)` из `.tg-kicker`.
- `internal/api/templates/proposals.html` -- удаление дубля `ActorName (ActorID)` из `.tg-kicker`.
- `internal/api/templates/specs.html` -- удаление дубля `ActorName (ActorID)` из `.tg-kicker`.
- `internal/api/templates/events.html` -- удаление дубля `ActorName (ActorID)` из `.tg-kicker` и замена inline `style="..."` на CSS-классы (`.tg-btn-search`, `.tg-mt-4`, `.tg-mt-10`, `.tg-event-target-link`).
- `internal/api/templates/team.html` -- удаление дубля `ActorName (ActorID)` из `.tg-kicker`.
- `internal/api/editorial_ui_test.go` -- автоматизированные тесты на все сценарии спецификации (CSS-блоки, токены, единственность `.tg-agent-actions`, отсутствие inline `style="..."`, сохранение `#inbox-selection-kicker`, сохранение контракта `.tg-topnav`).

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->
- Pass 1 (2026-12-08): `intent_gap=0, bad_spec=0, patch=4, defer=0, reject=0`.
  - Перенес `max-width: 72ch` с контейнера `.tg-body` на прозаические потомки (`.tg-body > p/ul/ol/blockquote` и `.tg-body .tg-doc-panel > p/ul/ol/blockquote`), чтобы не сжимать `.tg-doc-tabs`, `.tg-table-wrap` и `.tg-codeblock`.
  - Заменил фиксированный `height: 28px` на `min-height: 28px` с вертикальным `padding: 3px` у `.tg-tab` и `.tg-chip`, удалил лишний `margin-left: 5px` у `.tg-tab-count`, выровнял `main.tg-shell` по горизонтальным полям `.tg-topnav` на брейкпоинтах `960-1160px` (`14px`) и `<= 640px` (`12px`).
  - Обновил `TestWebDesignVerticalRhythmAndGridCalibration` под прозаический `max-width: 72ch`, `min-height: 28px`, отсутствие `margin-left` в `.tg-tab-count` и проверку `.tg-footer` + `.tg-action-dock` на `/r/{id}?snapshot=...` и `/review/{id}?snapshot=...`.

## Verification Strategy

- `go test -race ./internal/api -run "TestWebDesignVerticalRhythm|TestTopNavSingleRowDesktopAndResponsiveLayout|TestEditorial|TestInbox|TestAgents|TestDecisionFlow"` -- проверка всех новых сценариев калибровки дизайн-системы и отсутствия регрессий в существующих UI-тестах.
- `go test -race ./...` -- полный прогон unit- и integration-тестов перед завершением реализации.
- `go vet ./...` -- статическая проверка Go-кода.
