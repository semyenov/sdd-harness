# Design: IFC Taint-теги и capability-ворота в ctx hook

## Архитектура

Механизм IFC работает полностью в памяти без обращений к сети, БД или диску, укладываясь в бюджет fast-path `ctx hook` (`<25 ms`, целевая задержка проверки `<1 ms`).

### Типы данных (`internal/harness/ifc_taint.go`)

- `IntegrityLevel`:
  - `IntegrityTrusted = "trusted"`
  - `IntegrityUntrustedExternal = "untrusted_external"`
- `ConfidentialityLevel`:
  - `ConfidentialityPublic = "public"`
  - `ConfidentialityInternal = "internal"`
  - `ConfidentialityRestricted = "restricted"`
- `TaintTag`:
  - `Integrity IntegrityLevel`
  - `Confidentiality ConfidentialityLevel`
  - `Source string` (например `owa`, `achat`, `confluence`, `pr_comment`)
- `SessionTaintState`:
  - `Tainted bool`
  - `Sources []string`
  - `Endorsed bool`
- `PolicyDecision = hookwire.Response`
- `StatusIFCTaintBlocked = "ifc_taint_blocked"`

### Логика capability-ворот (`EvaluateIFCCapabilityGate`)

1. Если `in.Taint == nil || !in.Taint.Tainted || in.Taint.Endorsed`, ворота не блокируют вызов и возвращают `(PolicyDecision{}, false)`.
2. Если инструмент относится к строгому allowlist read-only инструментов (`isReadOnlyTool(toolLower)`), ворота разрешают вызов и возвращают `(PolicyDecision{}, false)`.
3. Для всех остальных инструментов (запись/удаление файлов, shell-команды, внешние публикации вроде `post_*`/`send_*`/`publish_*`/`create_*`/`update_*`/`delete_*`, а также неизвестные инструменты в режиме fail-closed) ворота возвращают `(PolicyDecision{Decision: hookwire.DecisionDeny, Status: StatusIFCTaintBlocked, Reason: ...}, true)` с понятным сообщением на русском, перечисляющим источники taint (если заданы) и требующим явного подтверждения человека (`Endorsed: true`).

### Интеграция в `PolicyEngine.Evaluate`

`EvaluateIFCCapabilityGate(in)` вызывается в начале `PolicyEngine.Evaluate(in)` до прочих проверок, чтобы в tainted-сессии без endorsement любые side-effect вызовы немедленно отклонялись с кодом `ifc_taint_blocked`.
