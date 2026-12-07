## ADDED Requirements

### Requirement: Цикл совместного редактирования с человеком (Human Co-Editing Loop) в harnessd
`harnessd` MUST отслеживать SHA-256 файлов, записанных агентом на `PostToolUse` (`AgentWrittenHashes`), и на `SessionStart` / `BeforeTurn` сравнивать текущее состояние измененных файлов worktree (`ObservedFileHashes`), чтобы отличать правки агента от ручных правок человека в редакторе, инжектировать отдельное уведомление `HUMAN EDITS DETECTED: <files>` (не путая с `LOCAL SPEC CHANGED` или `SPEC DRIFT`) и не дублировать уведомление на следующих ходах при отсутствии новых правок человека.

#### Scenario: Различение правок агента и ручных правок человека без ложных повторов
- GIVEN агент в `phase=implement` записал файл `internal/app.go` и `harnessd` зафиксировал его SHA-256 на `PostToolUse`
- WHEN происходит следующий `BeforeTurn` без внешних изменений, а затем человек вручную изменяет `internal/app.go` и создает/правит `docs/note.md` в редакторе
- THEN на первом `BeforeTurn` уведомление `HUMAN EDITS DETECTED` отсутствует; на `BeforeTurn` после ручных правок в `InjectContext` появляется `HUMAN EDITS DETECTED` с перечислением измененных человеком файлов (`internal/app.go`, `docs/note.md`); на последующем `BeforeTurn` без новых правок человека уведомление не повторяется

### Requirement: Локальное неблокирующее L0 уведомление о продвижении main для соседних worktree
`harnessd` MUST отслеживать локальный SHA основной ветки (`main`/`master`) для активных feature-worktree без запуска тяжелых подпроцессов и при ее продвижении инжектировать однократное неблокирующее L0-уведомление `L0 MAIN ADVANCED` на следующем `BeforeTurn`.

#### Scenario: Уведомление feature-worktree при продвижении ветки main
- GIVEN активный feature-worktree `feat/wave-b` уже наблюдал базовый коммит ветки `main` на предыдущем ходе
- WHEN в репозитории ветка `main` продвигается на новый коммит (например, после слияния параллельной волны)
- THEN следующий `BeforeTurn` в `feat/wave-b` инжектирует неблокирующее уведомление `L0 MAIN ADVANCED` с рекомендацией проверить конфликты через `ctx agent brief --dir .` и не повторяет его до следующего продвижения `main`
