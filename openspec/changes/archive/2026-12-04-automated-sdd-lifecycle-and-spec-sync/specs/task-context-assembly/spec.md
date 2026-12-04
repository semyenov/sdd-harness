# Возможность: task-context-assembly

## MODIFIED Requirements

### Requirement: Автоматическая синхронизация материалов контекста в harnessd без потери данных при сбое
При обработке SSE-событий `spec.updated` и `context.updated`, а также на `SessionStart` и первом полном `BeforeTurn` при пустом или отсутствующем `.context/materials/`, `harnessd` SHALL выполнять ограниченную по времени (<= 5s) синхронизацию пакета материалов через канонический маршрут `POST /api/v1/context/pack` (используя имя репозитория как резервный запрос при отсутствии активного изменения) и материализовать полученные материалы в `.context/materials/` и `.context/brief.md` с корректными UTF-8 именами файлов. Если `control-plane` недоступен или вернул пустой набор материалов, `harnessd` MUST сохранять существующие `.context/materials/` (`PreserveMaterials=true`) вместо их удаления.

#### Scenario: harnessd запрашивает материалы по каноническому маршруту /api/v1/context/pack на первом BeforeTurn
- **GIVEN** worktree с пустым `.context/materials/` и без предшествующего `SessionStart`, а `control-plane` отвечает на `POST /api/v1/context/pack`
- **WHEN** `harnessd` обрабатывает первый `BeforeTurn`
- **THEN** `harnessd` запрашивает `POST /api/v1/context/pack`, материализует материалы в `.context/materials/` и `.context/brief.md` и отражает их в `InjectContext`

#### Scenario: SSE context.updated при недоступном control-plane сохраняет существующие материалы
- **GIVEN** в worktree уже материализован файл `.context/materials/01-runbook.md`, а `control-plane` временно недоступен для `POST /api/v1/context/pack`
- **WHEN** `ApplyEventEffectsDurably` обрабатывает событие `context.updated`
- **THEN** `.context/materials/01-runbook.md` остается на диске и сохраняется в индексе `.context/brief.md`
