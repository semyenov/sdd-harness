# Delta Specification: action-pages (web-architecture-svg-diagram)

## ADDED Requirements

### Requirement: Серверная визуальная SVG-диаграмма архитектуры на `/architecture`
`/architecture` SHALL render a pure-Go server-side inline `<svg>` architecture diagram above the repository list (without external JS/CDN dependencies or inline `style="..."` attributes), supporting three views via `?view=landscape|c2|c3`:
- `landscape`: multi-repo service and contract dependency graph with clickable `/s/{contract_slug}` edge labels and visual drift highlighting (`is-drift`);
- `c2`: C1/C2 system context and container diagram parsed from `RepositoryRecord.ArchitectureJSON` (`external_actors`, system boundary with `containers` and exposed `/s/{slug}` contracts, `external_systems`);
- `c3`: C3 layered component dependency DAG computed from `components[].allowed_imports` with `stdlib` indicators.
When `?view` is omitted and a single repository with C1/C2 manifest data is shown, `/architecture` SHALL default to `c2` so the user immediately sees a rich visual diagram; otherwise it SHALL default to `landscape`. All diagram labels and URIs MUST be XML/URL-escaped to prevent XSS, and all SVG styling MUST use CSS classes with theme tokens in `styles.css`.

#### Scenario: Один репозиторий с `ArchitectureJSON` по умолчанию отображает C1/C2 SVG-диаграмму и позволяет переключиться на C3 и Multi-repo
- **GIVEN** в `control-plane` зарегистрирован репозиторий `semyenov/sdd-harness` с `ArchitectureJSON`, содержащим `c1`, `containers` и `components`
- **WHEN** авторизованный пользователь открывает `GET /architecture`, `GET /architecture?view=c3` и `GET /architecture?view=landscape`
- **THEN** `GET /architecture` возвращает `200 OK` со строгим CSP, содержит inline `<svg class="tg-arch-svg"` с узлами `c1.external_actors`, `containers` и `c1.external_systems` без inline `style="..."`, `GET /architecture?view=c3` рендерит слоистый SVG-граф компонентов, `GET /architecture?view=landscape` рендерит межсервисный граф, а `<details class="tg-ann-box tg-mt-24">` с «Экспорт диаграммы (Mermaid)» остается доступным.

#### Scenario: Межсервисный граф подсвечивает устаревший контракт и экранирует пользовательские строки
- **GIVEN** в `control-plane` зарегистрированы два репозитория с зависимым контрактом `payments-api` (`drifted=true`) и именем/описанием, содержащим `<script>alert(1)</script>`
- **WHEN** авторизованный пользователь открывает `GET /architecture?view=landscape`
- **THEN** SVG содержит ребро с классом `is-drift`, кликабельную ссылку `/s/payments-api`, и не содержит неэкранированного `<script>` в HTML/SVG ответе.
