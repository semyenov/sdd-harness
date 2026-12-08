# Design: Очистка шаблонных заглушек в `openspec/specs/` и защита `ArchiveChange` (`openspec-scaffold-placeholder-cleanup`)

## Детектор нетронутой заглушки

В `internal/openspec/openspec.go`:
```go
func IsScaffoldSpecPlaceholder(content string) bool
```
Возвращает `true`, только если выполнены все условия:
1. В файле ровно 1 заголовок `### Requirement:` (по `reReqHeading`).
2. Содержится `"The system SHALL implement "` и `" as specified in this change."`.
3. Содержится `"#### Scenario: Primary workflow succeeds"`.
4. Содержатся строки `"- **GIVEN** the required inputs are configured"` и `"- **THEN** the system produces the expected verified result"`.

## Двухпроходная архивация в `ArchiveChange`

1. Проход 1: прочитать `specs/<cap>/spec.md` для всех каталогов, вычислить `isPlaceholder := IsScaffoldSpecPlaceholder(string(raw))`, выставить `hasRealDelta = true` при наличии хотя бы одного `!isPlaceholder`.
2. Проход 2: если `hasRealDelta && entry.isPlaceholder`, пропустить запись в `openspec/specs/<cap>/spec.md` и удалить `specs/<cap>` перед переносом в `openspec/changes/archive/`.
3. Если `!hasRealDelta`, сохранить текущее поведение (чтобы не сломать тесты, архивирующие минимальный scaffold).

## Очистка `openspec/specs/`

- Удалить 21 чисто-шаблонный каталог из `openspec/specs/`.
- В `openspec/specs/harnessd-merge-audit-and-spec-ergonomics/spec.md` и `openspec/specs/ov-sdk-transport-and-resilience/spec.md` удалить только шаблонный блок `### Requirement: <slug>` (сохранив все реальные `### Requirement:`).
