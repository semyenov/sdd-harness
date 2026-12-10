# Tasks: Граф волн, зависимостей и пересечений owned_paths в /tasks

- [x] 1. Добавить `WavePlanProvider` в `internal/api/server.go` (`Dependencies`) и подключить его в `cmd/ctx-serve/` через `openspec.AnalyzeActiveWavesAcrossRoots` (с безопасным fallback при отсутствии корней).
- [x] 2. Реализовать SSR SVG рендерер графа волн в `internal/api/wave_graph_svg.go`:
  - раскладка узлов по колонкам волн (явный `Wave` или топологическая глубина с защитой от циклов);
  - ребра зависимостей (`BlockedBy`) и выделение циклов (`Cycles`);
  - ребра и подсветка конфликтов пересечения `owned_paths` (`PathOverlaps`);
  - статусные бейджи узлов (`ready`, `blocked`, `conflict`, `error`) и экранирование всех строк через `html.EscapeString`.
- [x] 3. Расширить `internal/api/tasks_page.go` и `internal/api/views/tasks.templ`:
  - поддержать query-параметр `view=list|waves` с сохранением обратной совместимости `/tasks`;
  - добавить переключатель режимов "Список" / "Граф волн" с индикатором конфликтов и HTMX-навигацией;
  - добавить секцию графа волн: встроенный SSR SVG, сводку конфликтов `owned_paths`, список циклов/ошибок и карточки узлов;
  - перегенерировать `tasks_templ.go` (`templ generate`) и добавить необходимые CSS-классы для SVG-конфликтов (если не покрыты существующими `.tg-svg-*`).
- [x] 4. Написать автоматизированные тесты в `internal/api/wave_graph_svg_test.go` и `internal/api/tasks_page_test.go`, покрывающие каждый `Scenario:` из спецификации (аутентификация, пустой граф, волны и зависимости, подсветка пересечений `owned_paths`, циклы и ошибки разбора, переключение режимов `list`/`waves`).
- [x] 5. Провести верификацию: `make check`, `ctx agent spec validate`, `ctx agent arch check --dir .`.
