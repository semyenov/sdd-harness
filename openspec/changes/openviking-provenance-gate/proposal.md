# Proposal: OpenViking Provenance Gate

## Problem

Агенты, читающие недоверенные внешние источники (`owa`, `achat`, `confluence`, `pr_comment`), могут переносить taint между сессиями, записывая недоверенные данные в общий иерархический контекст `viking://resources/`. Без проверки происхождения (provenance) и правила no-write-up (Biba integrity) недоверенный контент попадает в доверенный слой памяти и влияет на последующие сессии.

## Proposed Solution

Добавить в `internal/openviking` provenance-гейт (`provenance_gate.go`):
- структуру метаданных происхождения `ProvenanceMeta` (`Source`, `IntegrityLevel`, `Endorsed`, `ProposalID`, `ActorID`);
- валидатор записи `ValidateWriteProvenance(targetURI string, meta ProvenanceMeta) error`, который требует непустой `Source` и валидный `IntegrityLevel`, а для записей в `viking://resources/` применяет правило no-write-up и возвращает `ErrUntrustedWriteBlocked` при попытке записать `untrusted_external` без подтверждения человека (`Endorsed: true`) и `ProposalID`;
- классификатор уровня доверия `TagTrustTier(meta ProvenanceMeta) string`, возвращающий `"trusted_spec"`, `"trusted_human"` или `"untrusted_external"` (fail-closed для неизвестных значений).

## Scope

- `openspec/changes/openviking-provenance-gate/`
- `internal/openviking/provenance_gate.go`
- `internal/openviking/provenance_gate_test.go`
