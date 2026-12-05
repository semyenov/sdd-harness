# Проектирование: ctx unlock и снятие блокировки аудита в inline helper

## Context

`harness.AuditSpool` уже поддерживает `UnresolvedMarkers()` и `ReconcileAuditGap(session, operator, reason)` с живой подхватой из `harnessd` без перезапуска демона.

## Code Map

- `cmd/ctx/human_cmd.go` — `UnlockCmd` (`[reason]`, `--session`, `--state-dir`, `-y`/`--yes`).
- `cmd/ctx/main.go` — регистрация `Unlock` в группе `Утверждение и поиск:` и упоминание в `conciseUsage`.
- `internal/tui/inlinehelper/{helper.go,view.go,theme.go}` — загрузка `UnresolvedMarkers()`, режим `modeUnlock` и пункт меню `Снять блокировку аудита (N)`.
- `internal/harness/policy.go` — добавление `unlock` в `reGovernanceBypassCmd`.
- `internal/harness/audit_spool.go` — короткая подсказка `(run ctx unlock)` в тексте блокировки маркера.

## Decisions

1. **Причина опциональна**: `ctx unlock` работает без флагов и аргументов, подставляя осмысленную причину по умолчанию для журнала `audit.reconcile`.
2. **Строго для человека**: `PolicyEngine` блокирует `ctx unlock` так же, как `ctx approve`, `ctx reject` и `ctx audit reconcile`.

## Spec Change Log

- Исходная версия `human-ctx-unlock`.

## Review Triage Log

- Без замечаний.
