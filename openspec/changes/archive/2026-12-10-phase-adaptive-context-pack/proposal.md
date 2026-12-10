# Proposal: phase-adaptive-context-pack (SDD-23)

## Проблема
Сейчас `ctx agent pack` собирает контекст одинаково для всех фаз (`spec`, `implement`, `review`) и не помечает свежесть подтянутых материалов. В фазе `spec` нужны архитектурные спеки и решения, а в `implement` — конкретные файлы/AST-символы затрагиваемого пакета.

## Решение
1. Добавить в `internal/contextpack/` параметры `Phase` (`spec|implement|review`) и `PathScope []string` для фазово-адаптивного ранжирования и фильтрации по путям.
2. Добавить вычисление маркера свежести (`Freshness`: `fresh | aging | stale`) по `UpdatedAt` относительно `now` (пороги: `<= 7d` fresh, `<= 30d` aging, `> 30d` stale).
3. Покрыть unit-тестами (`go test -race ./internal/contextpack/...`).
