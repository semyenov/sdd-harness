# Дизайн: Настраиваемый язык спецификаций OpenSpec и перевод базовых спецификаций на русский

## Architecture

Изменение охватывает три существующих C3-компонента без добавления новых зависимостей и без нарушения границ `openspec/architecture.yaml`:

1. **`internal/openspec` (конфигурация, валидация и генератор черновиков):**
   - В `openspec.Config` (`internal/openspec/config.go`) добавляется поле `Language string` (`yaml:"language" json:"language,omitempty"`), константы `LanguageRU = "ru"`, `LanguageEN = "en"`, функция `NormalizeLanguage(raw string) (string, error)`, метод `(c *Config) EffectiveLanguage() string` (возвращает `"ru"` или `"en"`, по умолчанию `"en"` при пустом значении для обратной совместимости) и функция `SetConfigLanguage(repoRoot, lang string) error`, безопасно обновляющая или вставляющая строку `language: <lang>` в `openspec/config.yaml` с сохранением остальных ключей и комментариев.
   - В `internal/openspec/openspec.go`:
     - `ValidateConfig(repoRoot string) []Issue` проверяет синтаксис `openspec/config.yaml` и допустимость `language` (допускаются только пустое значение, `ru`, `en`). Вызывается из `ValidateAllActive` и `ValidateChange`.
     - `ValidateSpecLanguage(relPath, content, lang string) []Issue` проверяет соответствие языка текста спецификации настроенному `language`:
       - удаляет fenced code blocks, инлайн-блоки в обратных кавычках, URL (`http://`, `https://`, `viking://`), структурные маркеры OpenSpec/RFC-2119/GWT (`Capability`, `Specification`, `Requirements`, `ADDED`, `MODIFIED`, `REMOVED`, `Requirement`, `Scenario`, `SHALL`, `MUST`, `SHOULD`, `MAY`, `NOT`, `GIVEN`, `WHEN`, `THEN`, `AND`) и аббревиатуры в верхнем регистре;
       - для `language: ru` требует наличие кириллицы в прозе и преобладание кириллических букв над латинскими прозаическими словами нижнего регистра длиной >= 4 символов (порог >= 65% кириллицы среди прозаических букв, чтобы технические термины вроде `worktree`, `backoff`, `slug`, `frontmatter` не вызывали ложных срабатываний);
       - для `language: en` отклоняет спецификации с заметной долей кириллической прозы (>= 15% букв прозы или >= 5 кириллических слов).
     - `ValidateChange` применяет `ValidateSpecLanguage` к каждой дельта-спецификации при заданном `cfg.Language`.
     - `ValidateAllActive` применяет `ValidateSpecLanguage` также к базовым спецификациям `openspec/specs/*/spec.md` при заданном `cfg.Language`, гарантируя автоматический контроль единообразия языка всего репозитория.
     - `IsScaffoldSpecPlaceholder` распознает как английский, так и русский шаблон-заглушку.
   - В `internal/openspec/discover_drafts.go`:
     - добавляется `BuildAgentsMDDraftForLanguage(rep *DiscoverReport, lang string) string` (`BuildAgentsMDDraft` сохраняет обратную совместимость);
     - `GenerateDiscoverDrafts` читает `LoadConfig(root)` и рендерит `AGENTS.md` на языке `cfg.EffectiveLanguage()`.

2. **`internal/ctxclient` (инициализация репозитория и генерация каркасов OpenSpec):**
   - `InitRepoOptions` получает поле `Language string`, `InitRepoResult` -- поле `Language string`.
   - `InitRepoHooks` валидирует `opts.Language` через `openspec.NormalizeLanguage` до любых записей на диск.
   - `runInitOpenSpecStep`:
     - при создании нового `openspec/config.yaml` записывает `language: <lang>`, если флаг `--lang` задан;
     - если `openspec/config.yaml` уже существует и `--lang` задан явно без `--force`, обновляет только поле `language:` через `openspec.SetConfigLanguage` (сохраняя `canonical_capabilities`, `context`, `rules`), а при `--dry-run` возвращает `InitStepPlanned`.
   - `ScaffoldOpenSpecChangeWithLang(repoRoot, rawSlug, rawCapability, title, why, langOverride string) (string, error)` выбирает язык (явный `langOverride` -> `cfg.EffectiveLanguage()`), и генерирует локализованные шаблоны `proposal.md`, `design.md`, `tasks.md` и `specs/<cap>/spec.md` на русском (`ru`) или английском (`en`). Существующая `ScaffoldOpenSpecChange` делегирует в нее с пустым `langOverride`.
   - `StartFeatureOptions` получает необязательное поле `Language string`, передаваемое в `ScaffoldOpenSpecChangeWithLang`.

3. **`cmd/ctx` (интерфейс командной строки):**
   - `InitCmd`: флаг `--lang` (алиас `--language`) с выводом `language=<lang>` в текстовой сводке и JSON.
   - `AgentStartCmd`: необязательный флаг `--lang` (алиас `--language`).
   - `SpecCmd` и `AgentSpecCmd`: подкоманда `lang [ru|en] [--dir .]` (`SpecLangCmd`), выводящая текущий настроенный и эффективный язык без аргумента либо переключающая `language:` в `openspec/config.yaml` с аргументом `ru` или `en`.

4. **Репозиторий `sdd-harness` (`openspec/config.yaml` и `openspec/specs/*/spec.md`):**
   - В `openspec/config.yaml` добавляется `language: ru` и правило в `rules.specs` о ведении текста спецификаций на русском языке с сохранением структурных маркеров RFC 2119 и `GIVEN`/`WHEN`/`THEN`.
   - Все 53 файла `openspec/specs/*/spec.md` приводятся к русскому языку без потери требований и сценариев.

## Code Map

- `internal/openspec/config.go` -- поле `Config.Language`, `NormalizeLanguage`, `EffectiveLanguage`, `SetConfigLanguage`.
- `internal/openspec/openspec.go` -- `ValidateConfig`, `ValidateSpecLanguage`, обновление `ValidateChange`, `ValidateAllActive`, `IsScaffoldSpecPlaceholder`.
- `internal/openspec/discover_drafts.go` -- локализованный черновик `AGENTS.md` для `ru` и `en`.
- `internal/ctxclient/init_repo.go` -- поддержка `InitRepoOptions.Language` в `InitRepoHooks` и `runInitOpenSpecStep`.
- `internal/ctxclient/openspec_workflow.go` -- локализованные русские и английские шаблоны в `ScaffoldOpenSpecChangeWithLang`.
- `internal/ctxclient/workflow.go` -- передача `StartFeatureOptions.Language` при создании каркаса.
- `cmd/ctx/init_cmd.go` -- флаг `--lang` (`--language`) для `ctx init`.
- `cmd/ctx/agent_cmd.go` -- флаг `--lang` для `ctx agent start` и подкоманда `ctx agent spec lang`.
- `cmd/ctx/spec_proposal_cmd.go` -- подкоманда `ctx spec lang`.
- `openspec/config.yaml` и `openspec/specs/*/spec.md` -- `language: ru` и полный перевод всех базовых спецификаций на русский.

## Spec Change Log

<!-- Append-only: фиксировать причину правки, измененный раздел, предотвращенное ошибочное состояние и инструкции KEEP. -->

## Review Triage Log

<!-- Append-only: фиксировать счетчики триажа (intent_gap, bad_spec, patch, defer, reject) и закрытые замечания. -->

## Verification Strategy

- Модульные тесты в `internal/openspec`: парсинг/нормализация/валидация `language`, `SetConfigLanguage` (сохранение комментариев и остальных секций), `ValidateSpecLanguage` (позитивные и негативные кейсы для `ru`/`en`, отсутствие ложных срабатываний на backtick-идентификаторах и аббревиатурах), `IsScaffoldSpecPlaceholder` для `ru`/`en`, `GenerateDiscoverDrafts` для `ru`/`en`.
- Модульные тесты в `internal/ctxclient` и `cmd/ctx`: `ctx init --lang ru|en` (новый и существующий `config.yaml`, `--dry-run`, ошибка на неподдерживаемом языке), `ScaffoldOpenSpecChange` с `language: ru` и `language: en`, `ctx spec lang` / `ctx agent spec lang`, `ctx agent start --lang`.
- Сквозная проверка репозитория: `ctx agent spec validate --dir .` (валидирует `language: ru` и все 53 переведенных файла в `openspec/specs/`), `go vet`, `go test -race`, `golangci-lint`, `ctx agent arch check --dir .`.
