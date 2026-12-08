# Capability: extract-gitops-package

## ADDED Requirements

### Requirement: Самодостаточный пакет `internal/gitops` для нативных Git-операций
When выполняются базовые операции с `git`, файловые блокировки слияния (`RepoMergeLock`) или построение `ReviewDiffReport`, они SHALL реализовываться в листовом пакете `internal/gitops` (только stdlib Go и нативный бинарник `git` через `os/exec`) с полной обратной совместимостью `internal/ctxclient`.

#### Scenario: `internal/gitops` не имеет внутренних импортов и проходит тесты с `-race`
- **GIVEN** выделенный пакет `internal/gitops` и тонкие делегаты в `internal/ctxclient`
- **WHEN** выполняется проверка `go list` и `go test -race ./internal/gitops/... ./internal/ctxclient/...`
- **THEN** `internal/gitops` не имеет импортов других `internal/` пакетов, а все тесты `internal/gitops` и `internal/ctxclient` проходят без ошибок
