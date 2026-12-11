# Дизайн: Перевод 3 оставшихся англоязычных блоков требований

## Architecture

Только документационные правки двух базовых спецификаций в `openspec/specs/` без изменений Go-кода и без влияния на C3-границы.

## Code Map

- `openspec/specs/openviking-and-context-pack/spec.md` -- перевод 2 требований из `f41c9718`.
- `openspec/specs/ctx-cli-and-home/spec.md` -- перевод 1 требования из `e7a501b4`.

## Verification Strategy

- `ctx agent spec validate --dir .` и `go run ./cmd/ctx agent spec validate --dir .`.
- Проверка отсутствия англоязычных заголовков `### Requirement:` / `#### Scenario:` без кириллицы по всем 53 файлам `openspec/specs/*/spec.md`.
