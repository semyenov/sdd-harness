# Спецификация: гейт происхождения данных OpenViking

## Назначение

Обеспечить защиту общего контекста OpenViking (`viking://resources/`) от cross-session taint с помощью проверки provenance и правила no-write-up для недоверенных внешних данных.

## ADDED Requirements

### Requirement: Валидация обязательных полей provenance

`ValidateWriteProvenance` MUST требовать непустой `Source` и валидный `IntegrityLevel` из множества `trusted_spec`, `trusted_human`, `untrusted_external`.

#### Scenario: Пустой Source отклоняется
- GIVEN `ProvenanceMeta` с пустым `Source` и `IntegrityLevel: "trusted_spec"`
- WHEN вызывается `ValidateWriteProvenance("viking://resources/arch/spec.md", meta)`
- THEN возвращается ошибка, оборачивающая `ErrInvalidProvenance`

#### Scenario: Неизвестный IntegrityLevel отклоняется
- GIVEN `ProvenanceMeta` с `Source: "spec"` и `IntegrityLevel: "unknown_level"`
- WHEN вызывается `ValidateWriteProvenance("viking://resources/arch/spec.md", meta)`
- THEN возвращается ошибка, оборачивающая `ErrInvalidProvenance`

### Requirement: Запрет no-write-up для untrusted_external в viking://resources/

При записи в `viking://resources/` система MUST возвращать `ErrUntrustedWriteBlocked`, если `IntegrityLevel == "untrusted_external"` и отсутствует подтверждение человека (`Endorsed == false`) или пуст `ProposalID`.

#### Scenario: Запись untrusted_external без endorsement заблокирована
- GIVEN `ProvenanceMeta{Source: "owa", IntegrityLevel: "untrusted_external", Endorsed: false, ProposalID: "prop-123"}`
- WHEN вызывается `ValidateWriteProvenance("viking://resources/notes/mail.md", meta)`
- THEN возвращается ошибка, удовлетворяющая `errors.Is(err, ErrUntrustedWriteBlocked)`

#### Scenario: Запись untrusted_external без ProposalID заблокирована
- GIVEN `ProvenanceMeta{Source: "confluence", IntegrityLevel: "untrusted_external", Endorsed: true, ProposalID: ""}`
- WHEN вызывается `ValidateWriteProvenance("viking://resources/notes/page.md", meta)`
- THEN возвращается ошибка, удовлетворяющая `errors.Is(err, ErrUntrustedWriteBlocked)`

#### Scenario: Запись untrusted_external с endorsement и ProposalID разрешена
- GIVEN `ProvenanceMeta{Source: "pr_comment", IntegrityLevel: "untrusted_external", Endorsed: true, ProposalID: "prop-456", ActorID: "reviewer-1"}`
- WHEN вызывается `ValidateWriteProvenance("viking://resources/notes/review.md", meta)`
- THEN `ValidateWriteProvenance` возвращает `nil`

### Requirement: Разрешение доверенных уровней целостности

Для `IntegrityLevel`, равного `trusted_spec` или `trusted_human`, система MUST разрешать запись в `viking://resources/` при непустом `Source`.

#### Scenario: Запись trusted_spec и trusted_human разрешена
- GIVEN `ProvenanceMeta` с `Source: "spec"`, `IntegrityLevel: "trusted_spec"` и `ProvenanceMeta` с `Source: "human_approved"`, `IntegrityLevel: "trusted_human"`
- WHEN вызывается `ValidateWriteProvenance("viking://resources/specs/core.md", meta)`
- THEN в обоих случаях возвращается `nil`

### Requirement: Тегирование уровня доверия (TagTrustTier)

`TagTrustTier` MUST возвращать `"trusted_spec"`, `"trusted_human"` или `"untrusted_external"` в соответствии с `IntegrityLevel`, а для неизвестных или пустых значений работать fail-closed и возвращать `"untrusted_external"`.

#### Scenario: Тегирование известных и неизвестных уровней доверия
- GIVEN `ProvenanceMeta` с `IntegrityLevel` равным `"trusted_spec"`, `"trusted_human"`, `"untrusted_external"` и `"invalid"`
- WHEN вызывается `TagTrustTier(meta)`
- THEN возвращаются соответственно `"trusted_spec"`, `"trusted_human"`, `"untrusted_external"` и `"untrusted_external"`
