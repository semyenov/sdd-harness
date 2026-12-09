---
wave: 1
depends_on: []
owned_paths:
  - internal/harness/engine_hooks.go
  - internal/harness/stop_unmanaged_test.go
---
# Proposal: Не блокировать Stop-хук в неуправляемых каталогах без OpenSpec/SDD (fix-stop-hook-unmanaged-workspace)

## Why

Когда агент (Codex, agy, pi-go) с глобально установленными хуками `ctx hook` запускается вне репозитория (например, в `$HOME` `/Users/aleksandrsemenov`) или в обычном проекте без OpenSpec/SDD, `Engine.handleStop` (`internal/harness/engine_hooks.go:109-136`) безусловно вызывает `openspec.ValidateAllActive(sess.WorktreeRoot)` для фазы `PhaseSpec`.

В результате агент на каждом ходе получает 3 блокировки подряд:
`OpenSpec validation failed (attempt 1/3..3/3): openspec/config.yaml: missing openspec/config.yaml`, хотя в каталоге вообще нет ни `openspec/`, ни `.ctx/session.json`, ни привязанной спецификации.

## What Changes

1. В `internal/harness/engine_hooks.go` (`handleStop`, ветка `sess.Phase == contracts.PhaseSpec`) проверять, является ли `sess.WorktreeRoot` SDD/OpenSpec-управляемым workspace (`isOpenSpecManagedWorkspace(sess.WorktreeRoot, sess.SpecSlug)`):
   - Управляемым считается каталог, где выполняется хотя бы одно из условий: `sess.SpecSlug != ""`, существует `.ctx/session.json` (`HasSessionFile`), существует `openspec/config.yaml`, или существует каталог `openspec/changes`.
   - Если ни одно условие не выполнено (например, `$HOME` или обычный репозиторий без OpenSpec), `handleStop` немедленно возвращает `DecisionAllow` со статусом `"unmanaged_workspace"` и не вызывает `openspec.ValidateAllActive`.
   - Если каталог управляемый (например, есть `.ctx/session.json` или `openspec/changes/`, но удален/сломан `openspec/config.yaml`), строгая валидация OpenSpec сохраняется без ослабления.
2. Добавить автоматизированные тесты в `internal/harness/stop_unmanaged_test.go`, покрывающие:
   - неуправляемый каталог вне git / без `openspec/` -> `DecisionAllow` (`unmanaged_workspace`) без блокировки;
   - управляемый SDD-каталог (с `.ctx/session.json` или `openspec/changes/`), но без `openspec/config.yaml` -> `DecisionContinue` (блокировка сохраняется);
   - валидный OpenSpec-каталог -> `DecisionAllow` (`spec_valid`).

## Impact

- Агенты в `$HOME` и сторонних проектах без OpenSpec больше не зацикливаются на 3 попытках Stop-хука.
- В реальных OpenSpec/SDD-репозиториях строгая проверка спецификаций перед остановкой сохраняется полностью.
