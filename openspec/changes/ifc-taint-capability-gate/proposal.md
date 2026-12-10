# Proposal: IFC Taint-теги и capability-ворота в ctx hook

## Проблема

При подключении внешних источников данных (корпоративная почта `owa`, мессенджер `achat`, страницы `confluence`, комментарии к PR `pr_comment` и т.п.) в контекст агентной сессии может попадать недоверенный внешний контент с риском indirect prompt injection. Без детерминированного контроля информационных потоков (Information Flow Control, IFC) в fast-path хука `ctx hook` (`<25 ms`) скомпрометированная сессия способна выполнить side-effect операции: запись файлов, запуск shell-команд или публикацию во внешние системы.

## Решение

Добавить в `internal/harness` легковесный fail-closed механизм IFC taint-тегов и capability-ворот:
- Ввести типы `IntegrityLevel` (`trusted`, `untrusted_external`), `ConfidentialityLevel` (`public`, `internal`, `restricted`), `TaintTag` (`Integrity`, `Confidentiality`, `Source`) и `SessionTaintState` (`Tainted`, `Sources`, `Endorsed`).
- Добавить опциональное поле `Taint *SessionTaintState` в `ToolCheckInput`.
- Реализовать функцию `EvaluateIFCCapabilityGate(in ToolCheckInput) (PolicyDecision, bool)` и интегрировать её в `PolicyEngine.Evaluate`:
  - при `in.Taint != nil && in.Taint.Tainted && !in.Taint.Endorsed` блокировать side-effect инструменты (запись/редактирование/удаление файлов, shell-команды, внешние публикации и любые не-read-only инструменты в режиме fail-closed) с `DecisionDeny`, статусом `ifc_taint_blocked` и понятным сообщением на русском, требующим явного подтверждения человека (`Endorsed: true`);
  - read-only инструменты оставлять разрешёнными;
  - при `Taint == nil`, `Tainted == false` или `Endorsed == true` не блокировать вызов.

## Объём изменений

- `openspec/changes/ifc-taint-capability-gate/` -- спецификация, дизайн и задачи.
- `internal/harness/ifc_taint.go` -- типы IFC taint и функция `EvaluateIFCCapabilityGate`.
- `internal/harness/policy.go` -- поле `Taint *SessionTaintState` в `ToolCheckInput` и вызов `EvaluateIFCCapabilityGate` в `PolicyEngine.Evaluate`.
- `internal/harness/ifc_taint_test.go` -- unit-тесты и benchmark (`<1 ms`).
