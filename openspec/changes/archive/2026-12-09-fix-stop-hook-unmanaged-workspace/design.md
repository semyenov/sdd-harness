# Design: fix-stop-hook-unmanaged-workspace

## Root Cause

В `internal/harness/engine_hooks.go:108-136`:
```go
if sess.Phase == contracts.PhaseSpec {
    if issues := openspec.ValidateAllActive(sess.WorktreeRoot); len(issues) > 0 { ... }
```
`resolveSession` для любого незнакомого каталога создает `SessionBinding` с `Phase: contracts.PhaseSpec` и пустым `SpecSlug`. Далее `handleStop` сразу валидирует `openspec/config.yaml`, даже если каталог не является SDD/OpenSpec-проектом.

## Solution

Добавить хелпер `isOpenSpecManagedWorkspace(worktreeRoot, specSlug string) bool` в `internal/harness/engine_hooks.go`:
- возвращает `true`, если:
  - `strings.TrimSpace(specSlug) != ""`
  - ИЛИ `HasSessionFile(worktreeRoot)`
  - ИЛИ существует `filepath.Join(worktreeRoot, "openspec", "config.yaml")`
  - ИЛИ существует `filepath.Join(worktreeRoot, "openspec", "changes")`
- иначе возвращает `false`.

В `handleStop` при `sess.Phase == contracts.PhaseSpec`:
```go
if !isOpenSpecManagedWorkspace(sess.WorktreeRoot, sess.SpecSlug) {
    return hookwire.Response{Decision: hookwire.DecisionAllow, Status: "unmanaged_workspace"}
}
```
Это не ослабляет ни одного SDD-инварианта: в любом репозитории с OpenSpec или `.ctx/session.json` проверка остается fail-closed.

## Verification

- `go vet ./...`
- `go test -race ./internal/harness/...`
- `ctx agent spec validate --dir . --change fix-stop-hook-unmanaged-workspace`

## Spec Change Log

- **2026-12-09 (Discovery during test verification):** Обнаружено, что реальная блокировка в `/Users/aleksandrsemenov` возникала при наличии случайного `~/.ctx/session.json` (`phase=spec, spec_slug=""`) без `openspec/`. Поэтому `isOpenSpecManagedWorkspace` НЕ должен считать наличие одного только `.ctx/session.json` с пустым `SpecSlug` признаком OpenSpec-репозитория; достаточно проверять `specSlug != ""`, `openspec/config.yaml` или `openspec/changes/`. KEEP: не ослаблять проверку при заданном `specSlug` или наличии `openspec/changes/`.
