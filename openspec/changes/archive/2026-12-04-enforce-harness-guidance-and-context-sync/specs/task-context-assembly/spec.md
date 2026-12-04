# Возможность: task-context-assembly

## ADDED Requirements

### Requirement: Автоматическая синхронизация материалов контекста в harnessd без потери данных при сбое
При обработке SSE-событий `spec.updated` и `context.updated`, а также на `SessionStart` при пустом или отсутствующем `.context/materials/`, `harnessd` SHALL выполнять ограниченную по времени (<= 2s) синхронизацию пакета материалов через `POST /api/v1/context-pack` и материализовать полученные материалы в `.context/materials/` и `.context/brief.md`. Если `control-plane` недоступен или вернул пустой набор материалов, `harnessd` MUST сохранять существующие `.context/materials/` (`PreserveMaterials=true`) вместо их удаления.

#### Scenario: SSE context.updated обновляет материалы из control-plane
- **GIVEN** `harnessd` имеет активную сессию worktree и подключенный `control-plane`, возвращающий обновленные материалы из `POST /api/v1/context-pack`
- **WHEN** `ApplyEventEffectsDurably` обрабатывает событие `context.updated`
- **THEN** `harnessd` материализует обновленные файлы в `.context/materials/` и отражает их в `.context/brief.md`

#### Scenario: SSE context.updated при недоступном control-plane сохраняет существующие материалы
- **GIVEN** в worktree уже материализован файл `.context/materials/01-runbook.md`, а `control-plane` временно недоступен для `POST /api/v1/context-pack`
- **WHEN** `ApplyEventEffectsDurably` обрабатывает событие `context.updated`
- **THEN** `.context/materials/01-runbook.md` остается на диске и сохраняется в индексе `.context/brief.md`

#### Scenario: SessionStart автоматически материализует материалы при пустом .context/materials/
- **GIVEN** worktree запускает сессию `SessionStart` с пустым каталогом `.context/materials/`, а callback `OnFetchContextPack` возвращает релевантные материалы
- **WHEN** `harnessd` обрабатывает `SessionStart`
- **THEN** `harnessd` материализует `.context/materials/` и `.context/brief.md` до возврата стартового `InjectContext`
