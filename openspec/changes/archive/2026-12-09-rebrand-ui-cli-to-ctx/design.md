# Design: rebrand-ui-cli-to-ctx

## Naming Mapping (User-Facing Layer Only)

| Было | Стало |
|---|---|
| `SDD Harness` (UI бренд, `<title>`, уведомления, docs) | `CTX` |
| `Control Plane` / `control-plane` (UI тексты, CLI статус/help, `architecture.yaml`, docs) | `CTX Hub` (`ctx-hub` как container ID в `architecture.yaml`) |
| `harnessd` (пользовательские описания, `architecture.yaml`, docs) | `CTX Daemon` (`ctx-daemon` как container ID в `architecture.yaml`, команда `ctx daemon`) |
| `harness-hook` (пользовательские описания, `architecture.yaml`, docs) | `CTX Hook` (`ctx-hook` как container ID в `architecture.yaml`, команда `ctx hook`) |

## Backward Compatibility Guarantees

- `go.mod`, все пути импортов и пакеты (`internal/harness`, `internal/api`, ...) не меняются.
- Все env-переменные (`CONTROL_PLANE_URL`, `SDD_ACTOR_TOKEN`, `SDD_DESKTOP_NOTIFY`, ...) и флаги CLI не меняются.
- В `cmd/ctx/main.go` сохраняется `argv[0]` dispatch для `harnessd` и `harness-hook`.
- В `cmd/ctx/apply_cmd.go` сохраняется распознавание путей и Make-целей (`make install-local`, `make reload-cp`).
- В `openspec/architecture.yaml` сохраняются `repo_id: semyenov/sdd-harness`, `remote_urls` и все 18 C3-компонентов (чтобы `ctx agent arch check` проходил с `violations=0` и `ctx repo sync` обновлял существующий репозиторий, а не создавал дубликат).

## Verification

- `go vet ./...`
- `go test -race ./internal/api/... ./internal/harness/... ./cmd/ctx/...`
- `ctx agent arch check --dir .`
- `ctx agent spec validate --change rebrand-ui-cli-to-ctx`
