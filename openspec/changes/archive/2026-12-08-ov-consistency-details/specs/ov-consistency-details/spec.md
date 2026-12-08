# Capability: ov-consistency-details

## ADDED Requirements

### Requirement: Разбор расширенных полей расхождений в `ConsistencyReport`
When `(*Client).CheckConsistency` разбирает ответ OpenViking, `parseConsistencyReport` SHALL извлекать категории расхождений (`fs_only`, `vector_only`, `missing_in_vector`, `missing_in_fs`, `drifted`, `mismatched`, `stale`, `unindexed`, `missing`, `orphans` и вложенные `details`/`counts`) в `Breakdown`, вычислять суммарный `IssueCount` и формировать санитизированный `Summary`, даже если верхнеуровневое поле `issue_count` отсутствует.

#### Scenario: Ответ OpenViking с полями `fs_only` и `vector_only` заполняет `IssueCount`, `Breakdown` и `Summary`
- **GIVEN** сервер OpenViking возвращает `{"consistent": false, "fs_only": ["a.md", "b.md"], "vector_only": ["c.md"]}` без поля `issue_count`
- **WHEN** вызывается `(*Client).CheckConsistency(ctx, "viking://resources")`
- **THEN** возвращается `ConsistencyReport` с `Consistent=false`, `IssueCount=3`, `Breakdown={"fs_only": 2, "vector_only": 1}` и непустым санитизированным `Summary`

#### Scenario: Ответ `consistent=false` без деталей возвращает явный `Summary`
- **GIVEN** сервер OpenViking возвращает `{"consistent": false}` без списков и счетчиков
- **WHEN** вызывается `(*Client).CheckConsistency(ctx, "viking://resources")`
- **THEN** возвращается `Consistent=false`, `IssueCount=0` и `Summary="inconsistent_no_details"`
