# Design: OpenViking Provenance Gate

## Data Model

`ProvenanceMeta` фиксирует происхождение записываемых данных в `internal/openviking`:
- `Source string` -- источник данных (например, `spec`, `human_approved`, `owa`, `achat`, `confluence`, `pr_comment`);
- `IntegrityLevel string` -- уровень целостности: `trusted_spec`, `trusted_human`, `untrusted_external`;
- `Endorsed bool` -- признак явного подтверждения человеком (human endorsement);
- `ProposalID string` -- идентификатор утвержденного governance-предложения;
- `ActorID string` -- идентификатор актора (не содержит сырых PII или секретов).

## Rules

1. `ValidateWriteProvenance(targetURI string, meta ProvenanceMeta) error`:
   - Проверяет, что `strings.TrimSpace(meta.Source)` не пуст.
   - Проверяет, что `strings.TrimSpace(meta.IntegrityLevel)` принадлежит множеству `{trusted_spec, trusted_human, untrusted_external}`.
   - При нарушении возвращает ошибку, оборачивающую `ErrInvalidProvenance`.
   - Если `targetURI` начинается с `viking://resources/`:
     - `trusted_spec` и `trusted_human` разрешены;
     - `untrusted_external` блокируется с `ErrUntrustedWriteBlocked`, если `!meta.Endorsed` или `strings.TrimSpace(meta.ProposalID) == ""`;
     - `untrusted_external` с `Endorsed == true` и непустым `ProposalID` разрешен.
   - Для остальных URI (вне `viking://resources/`) запись с валидным `ProvenanceMeta` разрешена.

2. `TagTrustTier(meta ProvenanceMeta) string`:
   - Возвращает нормализованный уровень доверия (`"trusted_spec"`, `"trusted_human"` или `"untrusted_external"`).
   - Для пустых или неизвестных значений работает fail-closed и возвращает `"untrusted_external"`.
