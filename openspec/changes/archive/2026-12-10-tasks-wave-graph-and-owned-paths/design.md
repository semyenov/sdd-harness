# Design: Граф волн, зависимостей и пересечений owned_paths в /tasks

## Архитектурный контекст

- Стек: чистый Go (`go 1.26+`), `templ` (`internal/api/views/tasks.templ`), HTMX, чистый SSR SVG на сервере (аналогично `internal/api/architecture_svg.go`). Никакого Node.js, TypeScript, SPA или клиентских библиотек визуализации.
- Доменная модель анализа волн уже реализована в `internal/openspec/wave_dag.go`:
  - `WavePlanReport`: `Waves []WaveNodeReport`, `Cycles [][]string`, `PathOverlaps []WavePathOverlap`.
  - `WaveNodeReport`: `Change`, `Wave`, `OwnedPaths`, `DependsOn`, `BlockedBy`, `MissingDependencies`, `ParseError`, `Ready`.
  - `WavePathOverlap`: `ChangeA`, `ChangeB`, `PathA`, `PathB`.
  - `AnalyzeActiveWaves(repoRoot)` и `AnalyzeActiveWavesAcrossRoots(roots)`.

## Источник данных и внедрение зависимостей

1. В `internal/api/server.go` (`Dependencies`) добавляется опциональная функция:
   ```go
   WavePlanProvider func(ctx context.Context) (openspec.WavePlanReport, error)
   ```
2. В `cmd/ctx-serve/` при сборке `Dependencies` подключается провайдер, который собирает корни репозитория/worktree (например, настроенный каталог репозитория и активные worktree через нативный `git worktree list --porcelain` или локальный корень) и вызывает `openspec.AnalyzeActiveWavesAcrossRoots(roots)`.
3. Если `WavePlanProvider == nil`, обработчик `/tasks` в режиме `view=waves` не падает с ошибкой, а возвращает пустой `openspec.WavePlanReport{}` и отображает понятное пустое состояние ("Активных волн OpenSpec не найдено").
4. Абсолютные пути файловой системы хоста никогда не попадают в HTML/SVG -- используются только slug изменений и относительные `owned_paths`.

## Маршрутизация и UI-режимы в `/tasks`

1. Query-параметр `view`:
   - `view=list` (или пустое/неизвестное значение) -- текущий список задач.
   - `view=waves` -- режим "Граф волн".
2. В `internal/api/views/tasks.templ` в верхней панели `#tasks-region` добавляется переключатель режимов:
   - "Список" (`/tasks` с сохранением `status` и `q`)
   - "Граф волн" (`/tasks?view=waves` с бейджем количества активных волн и индикатором конфликтов, если `len(PathOverlaps) > 0 || len(Cycles) > 0`).
3. Переключение работает через обычные ссылки `<a href="...">` с `hx-boost="true" hx-target="#tasks-region" hx-select="#tasks-region" hx-swap="outerHTML"`, поэтому работает и с HTMX, и при прямом открытии `/tasks?view=waves`.
4. Существующие фильтры `status` и поиск `q` продолжают работать в режиме `list` без изменений. В режиме `waves` поиск `q` (если задан) может опционально подсвечивать или фильтровать узлы по slug/owned_paths, либо сохраняться в URL при возврате в `list`.

## Алгоритм раскладки и рендеринга SSR SVG (`internal/api/wave_graph_svg.go`)

По аналогии с `renderC3SVG` и `renderLandscapeSVG` в `internal/api/architecture_svg.go`:

1. **Группировка по колонкам (волнам)**:
   - Если у узла задано `Wave > 0`, используется его номер волны.
   - Если `Wave == 0`, номер колонки вычисляется топологически по глубине `BlockedBy` (с защитой от циклов через `visiting` map, как в `renderC3SVG`), начиная с 1.
   - Колонки упорядочены слева направо по возрастанию номера волны (Волна 1, Волна 2, ...). Внутри колонки узлы сортируются лексикографически по `Change` для детерминированного вывода.
2. **Отрисовка ребер зависимостей (`BlockedBy`)**:
   - Для каждой зависимости `node.Change -> dep` (где `dep` присутствует среди активных узлов) рисуется кривая Безье `<path>` со стрелкой `marker-end="url(#tg-arrow)"` от узла-зависимости к зависимому узлу (поток слева направо: "разблокирует").
   - Если ребро входит в цикл из `report.Cycles`, оно выделяется классом `is-drift` / `tg-svg-edge-danger` и маркером `url(#tg-arrow-danger)`.
3. **Отрисовка конфликтов `owned_paths` (`PathOverlaps`)**:
   - Для каждой уникальной пары конфликтующих узлов `(ChangeA, ChangeB)` рисуется пунктирная линия конфликта (`stroke-dasharray`, класс `tg-svg-edge-conflict` / danger) между центрами/краями узлов с подписью-пилюлей количества пересечений и `<title>` с перечнем конфликтующих путей (`PathA <-> PathB`).
   - Сами узлы, участвующие в `PathOverlaps`, получают визуальный класс конфликта (например, `is-conflict` / красная рамка и бейдж "Конфликт путей").
4. **Карточки узлов в SVG**:
   - Каждый узел отображает:
     - slug изменения (с `truncateSVGText` и полным именем в `<title>`),
     - индикатор статуса: `Готова` (`Ready && !hasConflict`), `Заблокирована` (`len(BlockedBy) > 0`), `Конфликт` (участвует в `PathOverlaps`), `Ошибка` (`ParseError != "" || len(MissingDependencies) > 0 || inCycle`),
     - краткий превью `owned_paths` (например, первый путь и `+N`, полный список в `<title>`).
   - Все текстовые значения экранируются через `html.EscapeString`.
   - SVG имеет `viewBox`, `role="img"` и осмысленный `aria-label`.

## Сводные панели под графом в `tasks.templ`

Помимо SVG-графа, в режиме `view=waves` рендерятся структурированные HTML-блоки (доступные для копирования, чтения скринридерами и точной диагностики):

1. **Баннер предупреждений** (если есть `PathOverlaps`, `Cycles` или узлы с `ParseError`/`MissingDependencies`):
   - Сводка: количество конфликтов `owned_paths`, циклов и ошибок.
2. **Секция "Пересечения owned_paths"** (при `len(PathOverlaps) > 0`):
   - Список всех записей `WavePathOverlap`: `ChangeA` (`PathA`) <-> `ChangeB` (`PathB`) с красной подсветкой.
3. **Секция "Циклы зависимостей"** (при `len(Cycles) > 0`):
   - Цепочки вида `a -> b -> a`.
4. **Список узлов по волнам**:
   - Для каждого `WaveNodeReport`: номер волны, статус, список `owned_paths` (`<code>`), `depends_on` / `blocked_by`, `missing_dependencies` и `parse_error`.

## Тестирование и верификация

- Unit-тесты для `renderWaveGraphSVG`: пустой отчет, несколько волн с зависимостями, пересечения `owned_paths` (проверка классов конфликта и подписей), циклы зависимостей, `ParseError`/`MissingDependencies`, экранирование спецсимволов (XSS-безопасность).
- HTTP-тесты для `GET /tasks?view=waves`:
  - без аутентификации -- страница входа (не утекают данные волн);
  - с аутентификацией и пустым отчетом -- пустое состояние;
  - с аутентификацией и фикстурой волн с зависимостями и конфликтами `owned_paths` -- HTTP 200, наличие `<svg`, узлов, ребер, блока пересечений `owned_paths` и активной вкладки "Граф волн";
  - `GET /tasks` (без `view=waves`) -- сохраняет список задач и существующие тесты.
