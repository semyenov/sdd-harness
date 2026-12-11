# Задачи: Настраиваемый язык спецификаций OpenSpec и перевод базовых спецификаций на русский

## Фаза 1: Ядро конфигурации и валидации OpenSpec (`internal/openspec`)

- [x] **1.1 Добавить поддержку поля `language` в `internal/openspec/config.go`**
  - Добавить константы `LanguageRU`, `LanguageEN`, поле `Config.Language`, `NormalizeLanguage`, `EffectiveLanguage` и `SetConfigLanguage` с сохранением остальных полей и комментариев `openspec/config.yaml`.
  - Покрыть модульными тестами (`config_and_ctxignore_test.go`).
- [x] **1.2 Добавить валидацию языка и локализованный детектор плейсхолдеров в `internal/openspec/openspec.go`**
  - Реализовать `ValidateConfig`, `ValidateSpecLanguage`, интегрировать в `ValidateChange` и `ValidateAllActive` (включая проверку базовых `openspec/specs/*/spec.md` при заданном `language`).
  - Расширить `IsScaffoldSpecPlaceholder` для распознавания русского и английского каркаса.
  - Покрыть модульными тестами (`openspec_test.go`).
- [x] **1.3 Локализовать генератор черновика `AGENTS.md` в `internal/openspec/discover_drafts.go`**
  - Добавить `BuildAgentsMDDraftForLanguage` и использовать `cfg.EffectiveLanguage()` в `GenerateDiscoverDrafts`.
  - Покрыть тестами (`discover_drafts_test.go`).

## Фаза 2: Локализация шаблонов и CLI (`internal/ctxclient`, `cmd/ctx`)

- [x] **2.1 Локализовать `ScaffoldOpenSpecChange` и `StartFeature`**
  - Добавить `ScaffoldOpenSpecChangeWithLang` с русскими и английскими шаблонами для `proposal.md`, `design.md`, `tasks.md` и `specs/<cap>/spec.md`.
  - Пробросить `StartFeatureOptions.Language` в `internal/ctxclient/workflow.go`.
  - Покрыть тестами (`openspec_scaffold_canonical_test.go`, `workflow_test.go`).
- [x] **2.2 Добавить выбор языка в `ctx init`, `ctx agent start` и подкоманду `spec lang`**
  - Поддержать `InitRepoOptions.Language` в `internal/ctxclient/init_repo.go` и флаг `--lang` (`--language`) в `cmd/ctx/init_cmd.go`.
  - Добавить флаг `--lang` в `cmd/ctx/agent_cmd.go` (`AgentStartCmd`) и подкоманду `lang [ru|en]` в `SpecCmd` и `AgentSpecCmd`.
  - Покрыть герметичными тестами (`init_repo_test.go`, `init_cmd_test.go`, `agent_spec_cmd_test.go`).

## Фаза 3: Конфигурация репозитория и полный перевод `openspec/specs/`

- [x] **3.1 Включить `language: ru` в `openspec/config.yaml` и перевести все 53 файла `openspec/specs/*/spec.md` на русский язык**
  - Обновить `openspec/config.yaml` (`language: ru` и правило в `rules.specs`).
  - Перевести все англоязычные и смешанные базовые спецификации в `openspec/specs/*/spec.md` на русский язык с полным сохранением требований, сценариев, глаголов RFC 2119 и `GIVEN`/`WHEN`/`THEN`.
- [x] **3.2 Выполнить полную верификацию**
  - Запустить `ctx agent spec validate --dir .` (проверка `language: ru` по всем спецификациям).
  - Запустить `go vet ./internal/openspec/... ./internal/ctxclient/... ./cmd/ctx/...`.
  - Запустить `go test -race ./internal/openspec/... ./internal/ctxclient/... ./cmd/ctx/...`.
  - Запустить `golangci-lint run --new-from-rev=HEAD ./internal/openspec/... ./internal/ctxclient/... ./cmd/ctx/...`.
  - Запустить `ctx agent arch check --dir .`.
