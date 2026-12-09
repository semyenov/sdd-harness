# Design: web-architecture-svg-diagram

## Architecture & C3 Compliance

- `internal/api` не должен импортировать `internal/openspec` (правило C3 в `openspec/architecture.yaml`). Поэтому `internal/api/architecture_svg.go` декодирует `repo.ArchitectureJSON` в локальные структуры (`archManifestDTO`, `archC1DTO`, `archContainerDTO`, `archComponentDTO`).
- Все текстовые значения в SVG проходят строгое XML/HTML-экранирование (`html.EscapeString`) и ограничение длины по рунам, а `contract_slug` в `<a href="/s/...">` экранируется через `url.PathEscape` + `html.EscapeString`.
- Для передачи готового SVG в `html/template` используется `template.HTML` строго из доверенного генератора `renderArchitectureSVG(...)` без пользовательского raw HTML и без inline `style="..."` атрибутов (CSP `style-src 'self'`).

## Diagram Views (`?view=landscape|c2|c3`)

1. **Умный выбор вида по умолчанию:**
   - Если явно задан `?view=landscape|c2|c3` (и для выбранного вида есть данные) — используется он.
   - Иначе: если `len(filteredNodes) == 1` и у репозитория есть `c1`/`containers` в `ArchitectureJSON` -> `c2`; иначе -> `landscape`.
   - При наличии `>1` репозиториев также можно выбрать конкретный репозиторий через `?repo=<repo_id>` для просмотра его `c2` / `c3` диаграммы (по умолчанию первый репозиторий с манифестом).
2. **Вид `landscape` (Межсервисный граф / Multi-repo):**
   - Слоистая раскладка слева направо (топологическая глубина: потребители слева -> поставщики справа; при циклах — детерминированный fallback по `repo_id`).
   - Узлы: скругленные прямоугольники `.tg-svg-node` (с классом `.is-drift` при `driftedCount > 0`), название, `kind · stack`, бейдж статуса.
   - Ребра: кубические кривые Безье `.tg-svg-edge` (и `.is-drift` пунктирная красная линия при `Drifted == true`) с `<marker>`-стрелкой и кликабельной подписью `<a href="/s/{slug}">` в pill-блоке.
3. **Вид `c2` (Система и контейнеры C1/C2):**
   - 3-колоночная C4-композиция:
     - Слева: внешние акторы (`c1.external_actors`, карточки `.tg-svg-actor`).
     - По центру: пунктирный контур системы `.tg-svg-boundary` с заголовком `c1.system` (или `DisplayName`) и карточками контейнеров (`containers`: `id`, `kind · stack`, укороченное описание, кликабельные контракты `exposes` -> `/s/{slug}`).
     - Справа: внешние системы (`c1.external_systems`, карточки `.tg-svg-ext`).
   - Соединительные линии от акторов к контуру/контейнерам и от контура к внешним системам.
4. **Вид `c3` (Компоненты и зависимости):**
   - Топологические слои слева направо (или сверху вниз по глубине `allowed_imports`: глубина 0 — leaf-пакеты слева, максимальная глубина — входные слои справа).
   - Карточки `.tg-svg-comp` с `id`, первым `package` и бейджем `stdlib` при `stdlib_only: true`.
   - Ребра зависимостей `.tg-svg-edge-muted` между компонентами.

## CSS (`internal/api/templates/styles.css`)

- Контейнер `.tg-arch-diagram-card` в едином стиле карточек (`background: var(--card); border: 1px solid var(--border); border-radius: var(--radius-lg); box-shadow: var(--shadow-sm), var(--inset-highlight); padding: 16px 20px;`).
- Горизонтальный скролл `.tg-arch-diagram-scroll { overflow-x: auto; }` с адаптивным SVG (`.tg-arch-svg { display: block; width: 100%; height: auto; min-width: 640px; }`).
- Классы SVG используют только существующие CSS-переменные (`--card`, `--surface`, `--surface-elevated`, `--border`, `--border-strong`, `--text`, `--muted`, `--accent`, `--accent-soft`, `--accent-border`, `--danger`, `--danger-bg`, `--danger-border`, `--ok-dot`), автоматически поддерживая Light и Dark темы.
