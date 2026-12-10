# Tasks: Pre-flight аудит brownfield-репозитория (`ctx doctor --brownfield`)

## 1. Реализация движка pre-flight аудита в `internal/ctxclient`

- [x] 1.1 Создать `internal/ctxclient/doctor_brownfield.go` со структурами `BrownfieldDoctorOptions`, `BrownfieldCounts`, `BrownfieldReport` и функцией `RunBrownfieldDoctor`.
- [x] 1.2 Реализовать 7 независимых read-only проверок: `git_repo`, `openspec_init`, `architecture_c4`, `agents_md`, `agent_hooks`, `build_test_tooling`, `gitignore_hygiene`.
- [x] 1.3 Убедиться, что проверка `agents_md` учитывает пороги `fitness.agents_md_max_lines` и `fitness.agents_md_max_tokens` из `openspec/architecture.yaml` (или дефолты `openspec.DefaultAgentsMDMaxLines` / `openspec.DefaultAgentsMDMaxTokens`), а `architecture_c4` не дублирует предупреждения `agents_md_*`.
- [x] 1.4 Убедиться, что все git-вызовы используют нативный `git` через `os/exec` с явными срезами аргументов и таймаутом.

## 2. Интеграция флага `--brownfield` в CLI `cmd/ctx`

- [x] 2.1 Добавить флаг `--brownfield` в `DoctorCmd` (`cmd/ctx/auth_doctor.go`).
- [x] 2.2 Добавить валидацию несовместимости `--brownfield` и `--fix` с понятным сообщением об ошибке.
- [x] 2.3 Реализовать человекочитаемый и `--json` вывод для `ctx doctor --brownfield` и возврат ненулевого статуса при `report.OK == false`.

## 3. Автоматизированное тестирование и верификация

- [x] 3.1 Написать герметичные unit-тесты в `internal/ctxclient/doctor_brownfield_test.go`, покрывающие все сценарии спецификации (готовый репозиторий, не-git каталог, отсутствующие/невалидные OpenSpec и C4, превышение бюджета `AGENTS.md`, отсутствие хуков/манифестов/gitignore).
- [x] 3.2 Написать CLI-тесты в `cmd/ctx/auth_doctor_test.go` для `ctx doctor --brownfield`, `ctx doctor --brownfield --json`, `ctx doctor --brownfield --fix` и автономной работы без CTX Hub.
- [x] 3.3 Выполнить полную верификацию: `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.
