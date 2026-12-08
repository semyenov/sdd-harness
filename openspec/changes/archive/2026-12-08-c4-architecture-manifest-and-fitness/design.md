# Design: Манифест `openspec/architecture.yaml` и C3 фитнес-функция

## Architecture

1. **`internal/openspec/architecture.go`**:
   - Структуры `ArchitectureManifest` (`SchemaVersion: "v1"`, `RepoID`, `DisplayName`, `Kind`, `Stack`, `DefaultBranch`, `RemoteURLs`, `C1`, `Containers`, `Components`).
   - `NormalizeRemoteURL(raw string) string`: удаляет учетные данные, схему, хост и суффикс `.git` (например `ssh://git.example.internal/riskint/ri-adapter-bki-formats.git` -> `riskint/ri-adapter-bki-formats`).
   - `LoadArchitecture(repoRoot)` / `ValidateArchitecture(m)`: проверяет обязательные поля, уникальность `containers[].id` и `components[].id`, корректность `kind`/`stack`, отсутствие дублей `depends_on` по `(provider_repo_id, contract_slug)`.
   - `CanonicalArchitectureSHA256(m)`: детерминированный SHA-256 от канонического JSON-представления манифеста.
   - `GenerateGoArchitectureManifest(ctx, repoRoot)`: генерирует стартовый `openspec/architecture.yaml` из `go list -json ./...` и `git remote`.

2. **`internal/openspec/arch_fitness.go`**:
   - `CheckArchitecture(ctx, repoRoot)` -> `ArchitectureCheckReport`:
     - `ManifestValid bool`, `ArchitectureSHA256 string`, `C3Status string` (`"passed" | "failed" | "skipped_non_go" | "missing"`), `Violations []ArchitectureViolation`.
   - Для `stack == "go"`:
     - Загружает пакеты через `go list -json ./...` (с явными аргументами, без shell).
     - Маппит каждый пакет на C3-компонент (exact или prefix `pkg/...`). Ошибки `uncovered_package` и `overlapping_component` — fail-closed.
     - Проверяет прямые внутренние импорты против `allowed_imports`.
     - Для компонентов с `stdlib_only: true` запускает `go list -deps -json <pkgs...>` и проверяет, что все транзитивные зависимости — либо Go stdlib (`Standard == true`), либо разрешенные внутренние пакеты компонента/его `allowed_imports`.

3. **CLI (`cmd/ctx/arch_cmd.go`, `cmd/ctx/agent_cmd.go`, `cmd/ctx/core_cmd.go`)**:
   - `ctx agent arch init [--dir .] [--force]`
   - `ctx agent arch check [--dir .] [--json]`
   - Интеграция в `CheckCmd.Run`: если в `c.Dir` есть `openspec/architecture.yaml`, добавляет результат `arch-c3` в отчет проверок.

4. **`openspec/architecture.yaml` в корне `sdd-harness`**:
   - Фиксирует C1, 4 C2-контейнера (`control-plane`, `ctx`, `harnessd`, `harness-hook`) и C3-слои (`contracts`, `hookwire`, `adapters`, `security`, `gitops`, `openspec`, `openviking`, `store`, `web`, `contextpack`, `sources`, `jobs`, `mcp`, `api`, `harness`, `ctxclient`, `tui`, `cmd-*`).

## Code Map

- `internal/openspec/architecture.go` — схема, парсер, валидатор, `NormalizeRemoteURL`, `CanonicalArchitectureSHA256`, генератор.
- `internal/openspec/arch_fitness.go` — C3 фитнес-проверка (`go list -json ./...` и `go list -deps -json`).
- `internal/openspec/architecture_test.go` — unit- и интеграционные тесты (включая проверку самого `sdd-harness`, 7 клонов `ri-adapter-bki-formats` vs `ri-adapter-bki-formats-deploy`, транзитивное нарушение `stdlib_only`, `uncovered` и `overlap`).
- `cmd/ctx/arch_cmd.go`, `cmd/ctx/agent_cmd.go`, `cmd/ctx/core_cmd.go` — CLI-команды `arch init|check` и интеграция в `check`.
- `openspec/architecture.yaml` — исполняемая архитектура `sdd-harness`.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go build ./...`, `go vet ./...`
- `go test -race -count=1 ./internal/openspec/...`
- `go test -count=1 ./cmd/ctx/...`
- `./bin/ctx agent arch check --dir <wt>` -> PASS на самом `sdd-harness`.
- `ctx agent spec validate --dir <wt> --change c4-architecture-manifest-and-fitness`
