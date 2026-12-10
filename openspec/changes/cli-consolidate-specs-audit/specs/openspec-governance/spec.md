# Delta: openspec-governance

## ADDED Requirements

### Requirement: Аудит каноничности каталогов openspec/specs/ (ctx agent spec audit)
Функция `openspec.AuditSpecs(root string) (*SpecAuditReport, error)` SHALL читать список `canonical_capabilities` из `openspec/config.yaml`, сканировать каталоги в `openspec/specs/` в детерминированном порядке, классифицировать каждый каталог как `canonical` (присутствует в `canonical_capabilities`) или `non_canonical` (отсутствует в `canonical_capabilities`, кандидат на консолидацию) и подсчитывать количество блоков `### Requirement:` и `#### Scenario:` в `spec.md` с игнорированием заголовков внутри fenced code blocks. Команда `ctx agent spec audit [--dir .] [--json] [--strict]` MUST выводить структурированный отчет в формате JSON при флаге `--json` или в читаемом Markdown/текстовом формате по умолчанию, а при флаге `--strict` MUST завершаться с ошибкой (exit code 1), если обнаружен хотя бы один `non_canonical` каталог.

#### Scenario: Классификация canonical и non_canonical каталогов с подсчетом требований и сценариев
- **GIVEN** репозиторий с `openspec/config.yaml`, где в `canonical_capabilities` указан `openspec-governance`, и двумя каталогами в `openspec/specs/`: `openspec-governance` (2 требования, 3 сценария, включая пример внутри fenced code block) и `fix-legacy-bug` (1 требование, 1 сценарий)
- **WHEN** вызывается `openspec.AuditSpecs(root)` или `ctx agent spec audit --dir <root> --json`
- **THEN** `openspec-governance` классифицируется как `canonical` с `requirements=2` и `scenarios=3`, а `fix-legacy-bug` как `non_canonical` с `requirements=1` и `scenarios=1`
- **AND** сводка отчета содержит `total=2`, `canonical=1`, `non_canonical=1`, `total_requirements=3`, `total_scenarios=4`

#### Scenario: Строгий режим --strict завершается ошибкой при наличии non_canonical каталогов
- **GIVEN** репозиторий с хотя бы одним `non_canonical` каталогом в `openspec/specs/`
- **WHEN** выполняется `ctx agent spec audit --dir <root> --strict`
- **THEN** команда выводит отчет и завершается с ненулевым кодом возврата
- **AND** если все каталоги в `openspec/specs/` являются `canonical`, команда с `--strict` завершается успешно с кодом возврата 0
