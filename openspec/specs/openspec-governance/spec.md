# Capability: openspec-governance

Каноническая структура `openspec/`, правило 11 доменных возможностей, строгая валидация спецификаций и дельт на чистом Go, очистка шаблонных плейсхолдеров, семантическое 3-way слияние базовых спецификаций, закрепление и переприкрепление SHA-256 (`repin`), а также атомарная архивация и финализация изменений (`ctx agent finish`).

## Requirements

### Requirement: Каноническая структура каталога openspec/
Спецификации проекта MUST храниться в каталоге `openspec/` в совместимой с OpenSpec структуре: `openspec/config.yaml` (`schema: spec-driven`), `openspec/architecture.yaml` (C4-манифест), базовые спецификации возможностей `openspec/specs/<capability>/spec.md`, активные изменения `openspec/changes/<change>/` (содержащие `proposal.md`, `design.md`, `tasks.md` и дельты `specs/<capability>/spec.md`) и архив завершенных изменений `openspec/changes/archive/YYYY-MM-DD-<change>/`. Изменение production-кода в `cmd/` или `internal/` MUST начинаться с валидной спецификации, покрывающей возможность; при расхождении кода со спецификацией сначала устраняется расхождение в спецификации. `ctxclient.ScaffoldOpenSpecChange` SHALL генерировать валидный каркас изменения с нормализацией латинских и кириллических slug в kebab-case и автоматическим выводом существующей возможности при однозначном совпадении.

#### Scenario: Генерация валидного каркаса OpenSpec и проверка наличия config.yaml
- **GIVEN** репозиторий без активного изменения `feat-demo`
- **WHEN** вызывается `ScaffoldOpenSpecChange` с именем изменения, а затем `openspec.ValidateAllActive`
- **THEN** создаются `openspec/config.yaml`, `proposal.md`, `design.md`, `tasks.md` и `specs/<capability>/spec.md`
- **AND** `ValidateAllActive` завершается с нулем ошибок, а при удалении `openspec/config.yaml` возвращает ошибку валидации

### Requirement: Канонический каталог 11 доменных возможностей и запрет одноразовых папок
Все новые функции, исправления багов и рефакторинги MUST оформляться как дельта-спецификации (`## ADDED Requirements`, `## MODIFIED Requirements`, `## REMOVED Requirements`) к одной или нескольким из 11 канонических доменных возможностей в `openspec/specs/`:
- `ctx-cli-and-home`
- `harness-daemon-and-hooks`
- `team-hub-and-auth`
- `tasks-and-agent-mail`
- `action-pages`
- `web-ui-and-design-system`
- `openviking-and-context-pack`
- `sources-and-personal-connectors`
- `c4-architecture-and-multirepo`
- `security-and-audit`
- `openspec-governance`

Авторы MUST NOT создавать в `openspec/specs/` одноразовые каталоги возможностей вида `fix-*`, `refactor-*` или каталоги под отдельные тикеты. Введение новой корневой возможности в `openspec/specs/` MAY выполняться только для принципиально нового архитектурного домена с явным обоснованием в `proposal.md`.

#### Scenario: Багфикс или улучшение применяет дельту к канонической возможности
- **GIVEN** задача по исправлению поведения публикации OpenViking или рефакторингу CLI
- **WHEN** автор создает изменение в `openspec/changes/<change>/`
- **THEN** дельта размещается в `openspec/changes/<change>/specs/openviking-and-context-pack/spec.md` (или `ctx-cli-and-home/spec.md`) с секциями `MODIFIED`/`ADDED`/`REMOVED`
- **AND** после архивации в `openspec/specs/` обновляется каноническая спецификация без появления новой папки `fix-*` или `refactor-*`

### Requirement: Строгая валидация спецификаций, дельт, волн и очистка шаблонного плейсхолдера
Валидатор `internal/openspec` (`ValidateChange`, `ValidateAllActive`, `ValidateSpecMarkdown`, CLI `ctx agent spec validate`) MUST проверять наличие непустых `proposal.md`, `tasks.md` и как минимум одного файла `specs/<capability>/spec.md`, объявление секции `## ADDED|MODIFIED|REMOVED Requirements` для дельт, наличие хотя бы одного блока `### Requirement:` с глаголом RFC 2119 (`SHALL`, `MUST`, `SHOULD`, `MAY`), наличие хотя бы одного `#### Scenario:` с условиями `WHEN` и `THEN` для каждого требования (корректно игнорируя заголовки внутри fenced code blocks), а также отсутствие циклов `depends_on` в метаданных волн `proposal.md`. Функция `IsScaffoldSpecPlaceholder` SHALL распознавать нетронутый шаблонный плейсхолдер каркаса; при наличии реальных дельт рядом с таким плейсхолдером `ArchiveChange` MUST автоматически удалять каталог плейсхолдера, не перенося его в `openspec/specs/`.

#### Scenario: Отклонение неполной дельты и игнорирование fenced code blocks
- **GIVEN** дельта-спецификация с требованием без глагола RFC 2119 или сценарием без `THEN`, а также валидная спецификация с примером заголовков внутри блока тройных бэктиков
- **WHEN** выполняется `openspec.ValidateSpecMarkdown`
- **THEN** неполная спецификация возвращает точные ошибки по каждому нарушению
- **AND** заголовки внутри fenced code block не нарушают структуру требований и сценариев валидной спецификации

#### Scenario: Автоочистка шаблонного плейсхолдера при архивации
- **GIVEN** активное изменение содержит реальную дельту `specs/openspec-governance/spec.md` и нетронутый шаблонный файл `specs/my-change/spec.md`, сгенерированный `ScaffoldOpenSpecChange`
- **WHEN** вызывается `openspec.ArchiveChange`
- **THEN** шаблонный каталог `specs/my-change/` удаляется и не создает мусорную папку `openspec/specs/my-change/`
- **AND** реальная дельта корректно сливается в `openspec/specs/openspec-governance/spec.md`

### Requirement: Семантическое 3-way слияние базовых спецификаций при merge-sync и финализации
Функция `openspec.MergeBaselineSpec3Way` SHALL выполнять детерминированное семантическое 3-way слияние базовых спецификаций `openspec/specs/<capability>/spec.md` по блокам `### Requirement:`, объединяя непересекающиеся добавления, изменения и удаления из `ours` и `theirs` относительно `base`, проверяя итоговый Markdown через `ValidateSpecMarkdown` и возвращая список конфликтов при расходящихся правках одного требования, заголовка или преамбулы. Команда `ctx agent merge-sync` (`MergeSyncWorktree`) SHALL безопасно сливать `main`/`master` в связанный worktree ветки фичи (запрещая запуск в основном корне, на `main`/`master` или в detached HEAD), автоматически разрешать чистые конфликты `openspec/specs/*/spec.md` через `MergeBaselineSpec3Way`, переключать фазу `review` в `implement` при оставшихся конфликтах и поддерживать режимы `--continue` (с проверкой отсутствия маркеров `<<<<<<<`/`=======`/`>>>>>>>`) и `--abort`. Слияние `ctx agent finish --merge` SHALL аналогично автоматически разрешать чистые семантические конфликты базовых спецификаций и откатывать `main` при любом реальном или не-spec конфликте.

#### Scenario: Автоматическое слияние непересекающихся требований в openspec/specs/
- **GIVEN** ветка `main` и ветка фичи в связанном worktree независимо добавили разные блоки `### Requirement:` в один файл `openspec/specs/openspec-governance/spec.md`
- **WHEN** агент выполняет `ctx agent merge-sync --dir <worktree>`
- **THEN** `MergeBaselineSpec3Way` объединяет оба требования в единый валидный документ без конфликтов
- **AND** `merge-sync` создает merge-коммит, сбрасывает устаревший снимок ревью и обновляет `.context/brief.md`

#### Scenario: Обнаружение реального семантического конфликта и отказ --continue при маркерах
- **GIVEN** обе ветки по-разному изменили один и тот же блок `### Requirement:` в `openspec/specs/openspec-governance/spec.md`
- **WHEN** выполняется `ctx agent merge-sync`, а затем попытка `ctx agent merge-sync --continue` без удаления маркеров конфликта
- **THEN** `merge-sync` возвращает статус `conflicts` с перечислением конфликтующего файла и переводит фазу `review` в `implement`
- **AND** `--continue` завершается ошибкой до полного устранения маркеров `<<<<<<<`/`=======`/`>>>>>>>`

### Requirement: Закрепление SHA-256 спецификации, обнаружение drift и переприкрепление (repin)
Активное локальное изменение OpenSpec SHALL закрепляться за сессией worktree через детерминированный SHA-256 дайджест объединенных дельта-спецификаций (`openspec.ChangeSpecBundle`), сохраняемый в `.ctx/session.json` и материализуемый в `.context/spec.md` и `.context/brief.md`. Если в фазе `implement` или `review` локальные файлы спецификации изменены и актуальный SHA-256 расходится с закрепленным `SpecSHA256` (`LOCAL SPEC CHANGED`), `FinishChange` MUST блокировать финализацию fail-closed до выполнения `ctx agent spec repin` (`RepinLocalSpec`), который перепроверяет изменение через `ValidateChange`, обновляет `.context/spec.md` с сохранением `.context/materials/` и записывает новый `SpecSHA256`. Серверное утверждение спецификаций (`POST /api/v1/specs/{slug}/approve`, `ctx spec approve`) MUST проверять точное совпадение `expected_sha256` и `expected_revision`.

#### Scenario: Блокировка finish при LOCAL SPEC CHANGED и разблокировка через repin
- **GIVEN** worktree находится в фазе `implement` с закрепленным `SpecSHA256` изменения `feat-x`, после чего файл `openspec/changes/feat-x/specs/openspec-governance/spec.md` редактируется
- **WHEN** агент запускает `ctx agent finish feat-x`, а затем выполняет `ctx agent spec repin feat-x`
- **THEN** первый запуск `finish` завершается ошибкой `LOCAL SPEC CHANGED` без архивации
- **AND** `repin` валидирует измененную спецификацию, обновляет `SpecSHA256` и `.context/spec.md` с сохранением `.context/materials/`, после чего `finish` допускается к выполнению

### Requirement: Атомарная архивация, верификация снимка ревью и финализация (ctx agent finish)
`openspec.ArchiveChange` SHALL валидировать изменение, сливать все дельты в канонические файлы `openspec/specs/<capability>/spec.md` через `mergeDeltaIntoBaseline` (формируя единую секцию `## Requirements` без сырых заголовков `ADDED`/`MODIFIED`/`REMOVED`; `NormalizeAllBaselines` приводит существующие базовые спеки к этому же формату) и переносить каталог изменения в `openspec/changes/archive/YYYY-MM-DD-<change>/`. Команда `ctx agent finish` (`FinishChange`) SHALL последовательно проверять отсутствие `LOCAL SPEC CHANGED`, проходить C3-проверку архитектуры (`checkFinishArchitectureGate`), сверять состояние рабочего дерева с зафиксированным снимком ревью `ctx agent diff` (включая защиту от TOCTOU и запрет служебных/чувствительных путей `.ctx`, `.context`, `.worktrees`, `.env`, `*.pem`, `*.key` и симлинков за пределы worktree), выполнять архивацию с повторной проверкой `ValidateAllActive` и очисткой архивной привязки сессии, безопасно создавать коммит (с откатом индекса при сбое Git-хука) и при флагах `--merge`/`--cleanup` сливать чистую ветку в чистый `main`/`master` под `sdd-merge.lock`, инициировать синхронизацию контекста и удалять слитый worktree и ветку.

#### Scenario: Полная финализация с архивацией, проверкой снимка ревью и очисткой привязки
- **GIVEN** связанный worktree в фазе `review` с валидным активным изменением, актуальным снимком `ctx agent diff` и чистым `main`
- **WHEN** агент выполняет `ctx agent finish <change> --commit "<msg>" --snapshot <sha> --merge --cleanup`
- **THEN** изменение сливается в `openspec/specs/`, переносится в `openspec/changes/archive/YYYY-MM-DD-<change>/`, архивная привязка очищается
- **AND** проверяются только разрешенные файлы снимка и производные архива, создается коммит, выполняется слияние в `main` под `sdd-merge.lock`, синхронизируется контекст и удаляется worktree

#### Scenario: Блокировка коммита запрещенных файлов или дрейфа после снимка ревью
- **GIVEN** сохранен снимок `ctx agent diff`, после чего в рабочем дереве модифицирован файл вне производных архива или добавлен чувствительный файл `.env`
- **WHEN** вызывается `ctx agent finish <change> --commit "<msg>"`
- **THEN** команда завершается ошибкой fail-closed до создания коммита и не включает запрещенные или непроверенные файлы в индекс Git

### Requirement: Canonical Capability Taxonomy Validation
When `openspec/config.yaml` defines a non-empty `canonical_capabilities` list, `openspec.ValidateChange` (`ctx agent spec validate`) SHALL reject any delta specification `openspec/changes/<slug>/specs/<cap>/spec.md` whose `<cap>` is not in `canonical_capabilities` and does not already exist in `openspec/specs/<cap>`, unless `openspec/changes/<slug>/proposal.md` explicitly declares `new_capability: true`.

#### Scenario: Non-canonical new capability without opt-in fails validation
- **GIVEN** `openspec/config.yaml` declares `canonical_capabilities: [ctx-cli-and-home, openspec-governance]`
- **AND** `openspec/specs/ad-hoc-fix` does not exist
- **AND** `openspec/changes/my-fix/proposal.md` does not declare `new_capability: true`
- **WHEN** `ValidateChange` validates `openspec/changes/my-fix` containing `specs/ad-hoc-fix/spec.md`
- **THEN** validation returns an issue reporting that `ad-hoc-fix` is not in `canonical_capabilities`

#### Scenario: Non-canonical new capability with explicit opt-in passes validation
- **GIVEN** `openspec/config.yaml` declares `canonical_capabilities: [ctx-cli-and-home, openspec-governance]`
- **AND** `openspec/changes/new-domain/proposal.md` declares `new_capability: true`
- **WHEN** `ValidateChange` validates `openspec/changes/new-domain` containing `specs/new-domain/spec.md`
- **THEN** validation succeeds without a canonical capability error

#### Scenario: Existing capability directory in openspec/specs remains backward compatible
- **GIVEN** `openspec/config.yaml` declares `canonical_capabilities: [ctx-cli-and-home]`
- **AND** `openspec/specs/legacy-cap` already exists
- **WHEN** `ValidateChange` validates `openspec/changes/update-legacy` containing `specs/legacy-cap/spec.md`
- **THEN** validation succeeds without requiring `new_capability: true`

### Requirement: Deterministic Brownfield Draft Generation
`ctx agent discover --generate-drafts` MUST deterministically generate draft `openspec/architecture.yaml` and `AGENTS.md` files from the `DiscoverRepository` report (languages, modules, AST symbol/import graph, and verification commands). Without `--force`, existing files MUST NOT be overwritten. The generated `openspec/architecture.yaml` MUST pass `ValidateArchitecture` and `CheckArchitecture` (`ctx agent arch check`).

#### Scenario: Generate drafts on a brownfield repository without existing files
- **GIVEN** a repository with Go source packages and no `openspec/architecture.yaml` or `AGENTS.md`
- **WHEN** `ctx agent discover --dir <repo> --generate-drafts` is executed
- **THEN** `openspec/architecture.yaml` and `AGENTS.md` are created deterministically
- **AND** `CheckArchitecture` succeeds on the generated `openspec/architecture.yaml`

#### Scenario: Existing files are preserved unless --force is specified
- **GIVEN** a repository that already contains `openspec/architecture.yaml` and `AGENTS.md`
- **WHEN** `ctx agent discover --dir <repo> --generate-drafts` is executed without `--force`
- **THEN** neither file is modified and both are reported as skipped
- **WHEN** `ctx agent discover --dir <repo> --generate-drafts --force` is executed
- **THEN** both files are overwritten with freshly generated drafts

### Requirement: Аудит каноничности каталогов openspec/specs/ (ctx agent spec audit)
Функция `openspec.AuditSpecs(root string) (*SpecAuditReport, error)` SHALL читать список `canonical_capabilities` из `openspec/config.yaml`, сканировать каталоги в `openspec/specs/` в детерминированном порядке, классифицировать каждый каталог как `canonical` (присутствует в `canonical_capabilities`) или `non_canonical` (отсутствует в `canonical_capabilities`, кандидат на консолидацию) и подсчитывать количество блоков `### Requirement:` и `#### Scenario:` в `spec.md` с игнорированием заголовков внутри fenced code blocks. Команда `ctx agent spec audit [--dir .] [--json] [--strict]` MUST выводить структурированный отчет в формате JSON при флаге `--json` или в читаемом Markdown/текстовом формате по умолчанию, а при флаге `--strict` MUST завершаться с ошибкой (exit code 1), если обнаружен хотя бы один `non_canonical` каталог.

#### Scenario: Классификация canonical и non_canonical каталогов с подсчетом требований и сценариев
- **GIVEN** репозиторий с `openspec/config.yaml`, где в `canonical_capabilities` указан `openspec-governance`, и двумя каталогами в `openspec/specs/`: `openspec-governance` (2 требования, 3 сценария, включая пример внутри fenced code block) и `fix-legacy-bug` (1 требование, 1 сценарий)
- **WHEN** вызывается `openspec.AuditSpecs(root)` или `ctx agent spec audit --dir <root> --json`
- **THEN** `openspec-governance` классифицируется как `canonical` с `requirements=2` и `scenarios=3`, а `fix-legacy-bug` как `non_canonical` с `requirements=1` и `scenarios=1`
- **AND** сводка отчета содержит `total=2`, `canonical=1`, `non_canonical=1`, `total_requirements=3`, `total_scenarios=4`

#### Scenario: Строгий режим --strict завершается ошибкой при наличии non_canonical каталогов
- **GIVEN** репозиторий с хотя бы одним `non_canonical` каталогом в `openspec/specs/`
- **WHEN** выполняется `ctx agent spec audit --dir <root> --strict`
- **THEN** команда выводит отчет и завершается с ненулевым кодом возврата
- **AND** если все каталоги в `openspec/specs/` являются `canonical`, команда с `--strict` завершается успешно с кодом возврата 0

### Requirement: Detect orphan production code changes without spec updates

`DetectSpecDrift` SHALL inspect `changedFiles` and identify production code files under `cmd/` or `internal/` (excluding `*_test.go`) that were modified without any companion edit under `openspec/specs/` or `openspec/changes/`.

#### Scenario: Production code edited without spec updates emits orphan_changes
- GIVEN `changedFiles` contains `internal/openspec/spec_drift.go` and `cmd/ctx/main.go` and no files under `openspec/specs/` or `openspec/changes/`
- WHEN `DetectSpecDrift` is called
- THEN `Status` is `"orphan_changes"`
- AND `OrphanCodeFiles` contains `cmd/ctx/main.go` and `internal/openspec/spec_drift.go` in sorted order

#### Scenario: Production code edited alongside a spec change is clean
- GIVEN `changedFiles` contains `internal/openspec/spec_drift.go` and `openspec/changes/spec-drift-and-rework-telemetry/specs/spec-drift/spec.md`
- WHEN `DetectSpecDrift` is called
- THEN `Status` is `"clean"`
- AND `OrphanCodeFiles` is empty

#### Scenario: Test-only and non-production edits are clean
- GIVEN `changedFiles` contains only `internal/openspec/spec_drift_test.go` and `README.md`
- WHEN `DetectSpecDrift` is called
- THEN `Status` is `"clean"`
- AND `OrphanCodeFiles` is empty

### Requirement: Compute short-term rework churn across a commit window

`ComputeShortTermChurn` SHALL aggregate file edits across `commitFiles`, compute `TotalEdits`, `UniqueFiles`, `ReworkRatio` (fraction of unique files edited at least twice), and return `HighChurnFiles` sorted lexicographically.

#### Scenario: Repeated edits to the same files produce rework ratio and high-churn list
- GIVEN a 3-commit window where `internal/a.go` is edited in 3 commits, `internal/b.go` in 2 commits, and `internal/c.go` and `internal/d.go` in 1 commit each
- WHEN `ComputeShortTermChurn` is called
- THEN `TotalEdits` is 7
- AND `UniqueFiles` is 4
- AND `ReworkRatio` is 0.5
- AND `HighChurnFiles` is `["internal/a.go", "internal/b.go"]`

#### Scenario: Empty commit window returns zero churn
- GIVEN an empty `commitFiles` slice
- WHEN `ComputeShortTermChurn` is called
- THEN `TotalEdits` is 0
- AND `UniqueFiles` is 0
- AND `ReworkRatio` is 0
- AND `HighChurnFiles` is empty

### Requirement: Resolve changed Go files to sorted unique Go packages

`ResolveChangedGoPackages` SHALL map repository-relative changed `.go` file paths to a sorted, deduplicated slice of Go package patterns (`./<dir>` or `.` for root Go files).

#### Scenario: Multiple Go files across packages resolve to sorted unique package list
- GIVEN changed files `internal/api/server.go`, `cmd/ctx/main.go`, and `internal/api/routes.go`
- WHEN `ResolveChangedGoPackages` is called
- THEN it returns `[]string{"./cmd/ctx", "./internal/api"}`

#### Scenario: Leading dot-slash and duplicate paths are normalized
- GIVEN changed files `./internal/openspec/diff_packages.go` and `internal/openspec/diff_packages_test.go`
- WHEN `ResolveChangedGoPackages` is called
- THEN it returns `[]string{"./internal/openspec"}`

### Requirement: Escalate to full test run on dependency or contract changes

`ResolveChangedGoPackages` SHALL return `[]string{"./..."}` whenever `go.mod`, `go.sum`, or any file under `internal/contracts/` is present in `changedFiles`.

#### Scenario: Modifying go.mod triggers full package run
- GIVEN changed files `internal/api/server.go` and `go.mod`
- WHEN `ResolveChangedGoPackages` is called
- THEN it returns `[]string{"./..."}`

#### Scenario: Modifying go.sum triggers full package run
- GIVEN changed files `go.sum`
- WHEN `ResolveChangedGoPackages` is called
- THEN it returns `[]string{"./..."}`

#### Scenario: Modifying internal/contracts triggers full package run
- GIVEN changed files `internal/contracts/types.go` and `docs/guide.md`
- WHEN `ResolveChangedGoPackages` is called
- THEN it returns `[]string{"./..."}`

### Requirement: Ignore documentation-only changes

`ResolveChangedGoPackages` SHALL ignore changes under `docs/`, `openspec/`, and `README.md`, returning an empty slice when no testable Go packages are affected.

#### Scenario: Documentation-only edits return empty package list
- GIVEN changed files `docs/architecture.md`, `README.md`, and `openspec/changes/diff-fast-verification/proposal.md`
- WHEN `ResolveChangedGoPackages` is called
- THEN it returns an empty slice `[]string{}`

### Requirement: Block transition to done without an approved acceptance checkpoint

When `PATCH /api/v1/tasks/{id}` requests `status: "done"` on a task whose current status is not `done`, and the request is not an admin `force: true` override, the server MUST check for at least one `action_page` linked to the task with status `answered`. If none exists, the server MUST reject the request with `409 Conflict`.

#### Scenario: Transition to done without approved checkpoint returns 409 Conflict
- **GIVEN** an existing task in status `in_review` with no answered `action_page`
- **WHEN** a member calls `PATCH /api/v1/tasks/{id}` with `status: "done"`
- **THEN** the server responds with `409 Conflict` and a Russian error message instructing to publish `checkpoint --stage review` and wait for approval

#### Scenario: Transition to done with approved checkpoint succeeds with 200 OK
- **GIVEN** an existing task in status `in_review` with an answered `action_page` linked to that task
- **WHEN** a member calls `PATCH /api/v1/tasks/{id}` with `status: "done"`
- **THEN** the server responds with `200 OK` and updates the task status to `done`

### Requirement: Admin-only force override for transitioning to done

`PATCH /api/v1/tasks/{id}` MUST accept an optional `force: true` field that bypasses the acceptance checkpoint gate ONLY when the authenticated actor has role `admin`.

#### Scenario: Admin with force=true bypasses checkpoint gate
- **GIVEN** an existing task in status `in_review` with no answered `action_page`
- **WHEN** an `admin` actor calls `PATCH /api/v1/tasks/{id}` with `status: "done"` and `force: true`
- **THEN** the server responds with `200 OK` and updates the task status to `done`

#### Scenario: Non-admin with force=true is rejected with 409 Conflict
- **GIVEN** an existing task in status `in_review` with no answered `action_page`
- **WHEN** a non-admin (`member`) actor calls `PATCH /api/v1/tasks/{id}` with `status: "done"` and `force: true`
- **THEN** the server responds with `409 Conflict`

### Requirement: CLI ctx agent close supports --force flag

`ctx agent close` MUST support a `--force` boolean flag that includes `force: true` in the `PATCH /api/v1/tasks/{id}` payload.

#### Scenario: ctx agent close --force sends force=true in PATCH body
- **GIVEN** a git repository with a commit and a CTX Hub task
- **WHEN** `ctx agent close --task <id> --summary "Done" --force` is executed
- **THEN** the CLI sends `PATCH /api/v1/tasks/{id}` with `force: true` in the JSON payload

### Requirement: Blind review bundle strips executor notes and agent chain-of-thought

`BuildBlindReviewBundle` MUST exclude `ExecutorNotes` and `AgentCoT` from the returned `BlindReviewBundle` and record `"executor_notes"` and/or `"agent_cot"` in `StrippedFields` whenever those inputs are non-empty.

#### Scenario: Executor notes and agent CoT are stripped and recorded
- **GIVEN** a `BlindReviewInput` with non-empty `SpecMarkdown`, `GitDiff`, `ExecutorNotes`, and `AgentCoT`
- **WHEN** `BuildBlindReviewBundle(in)` is called
- **THEN** it returns a `BlindReviewBundle` whose JSON serialization contains neither the `ExecutorNotes` nor `AgentCoT` content, and `StrippedFields` equals `["executor_notes", "agent_cot"]`

#### Scenario: Clean input without executor notes or CoT has empty StrippedFields
- **GIVEN** a `BlindReviewInput` with non-empty `SpecMarkdown` and `GitDiff`, and empty `ExecutorNotes` and `AgentCoT`
- **WHEN** `BuildBlindReviewBundle(in)` is called
- **THEN** it returns a `BlindReviewBundle` with an empty `StrippedFields` slice

### Requirement: Blind review bundle requires non-empty spec and git diff

`BuildBlindReviewBundle` MUST reject inputs with empty or whitespace-only `SpecMarkdown` (`ErrEmptySpecMarkdown`), empty or whitespace-only `GitDiff` (`ErrEmptyGitDiff`), or a malformed `SpecSHA256` (`ErrInvalidSpecSHA256`).

#### Scenario: Empty SpecMarkdown is rejected
- **GIVEN** a `BlindReviewInput` with empty or whitespace-only `SpecMarkdown` and non-empty `GitDiff`
- **WHEN** `BuildBlindReviewBundle(in)` is called
- **THEN** it returns an error wrapping `ErrEmptySpecMarkdown`

#### Scenario: Empty GitDiff is rejected
- **GIVEN** a `BlindReviewInput` with non-empty `SpecMarkdown` and empty or whitespace-only `GitDiff`
- **WHEN** `BuildBlindReviewBundle(in)` is called
- **THEN** it returns an error wrapping `ErrEmptyGitDiff`

### Requirement: Blind review bundle produces a deterministic audit SHA-256

`BuildBlindReviewBundle` MUST compute a deterministic 64-character lowercase hex `BundleSHA256` over the sanitized review payload (`SpecMarkdown`, `SpecSHA256`, `GitDiff`, and normalized `ChangedFiles`), independent of `ChangedFiles` input order or stripped `ExecutorNotes`/`AgentCoT` content.

#### Scenario: Identical sanitized content produces identical BundleSHA256
- **GIVEN** two `BlindReviewInput` values with identical `SpecMarkdown` and `GitDiff`, the same `ChangedFiles` in different orders, and different `ExecutorNotes` and `AgentCoT` values
- **WHEN** `BuildBlindReviewBundle` is called on both inputs
- **THEN** both returned `BlindReviewBundle` values have the exact same 64-character hex `BundleSHA256`

### Requirement: Verified critical and high findings remain blocking

`ApplyFixGuidedVerificationFilter` MUST mark `critical` and `high` findings as `verified` and count them in `BlockingCount` and `VerifiedCount` when `Verified` is `true` and `CounterfactualTest` is non-empty.

#### Scenario: Verified critical finding with counterfactual test remains blocking
- **GIVEN** a `ReviewFinding` from `Blind Hunter` with `Severity: "critical"`, `Verified: true`, and a non-empty `CounterfactualTest`
- **WHEN** `ApplyFixGuidedVerificationFilter` is called
- **THEN** the returned finding has `VerificationStatus` equal to `"verified"`, `BlockingCount` is `1`, `VerifiedCount` is `1`, and `DowngradedCount` is `0`

#### Scenario: Verified high finding with counterfactual test remains blocking
- **GIVEN** a `ReviewFinding` from `Edge Case Hunter` with `Severity: "high"`, `Verified: true`, and a non-empty `CounterfactualTest`
- **WHEN** `ApplyFixGuidedVerificationFilter` is called
- **THEN** the returned finding has `VerificationStatus` equal to `"verified"`, `BlockingCount` is `1`, `VerifiedCount` is `1`, and `DowngradedCount` is `0`

### Requirement: Unverified critical and high findings are downgraded to advisory

`ApplyFixGuidedVerificationFilter` MUST downgrade `critical` and `high` findings to `unverified_advisory` and increment `DowngradedCount` without incrementing `BlockingCount` whenever `Verified` is `false` or `CounterfactualTest` is empty or whitespace-only.

#### Scenario: Unverified critical finding is downgraded
- **GIVEN** a `ReviewFinding` with `Severity: "critical"`, `Verified: false`, and a non-empty `CounterfactualTest`
- **WHEN** `ApplyFixGuidedVerificationFilter` is called
- **THEN** the returned finding has `VerificationStatus` equal to `"unverified_advisory"`, `BlockingCount` is `0`, `VerifiedCount` is `0`, and `DowngradedCount` is `1`

#### Scenario: High finding without counterfactual test is downgraded even if Verified is true
- **GIVEN** a `ReviewFinding` with `Severity: "high"`, `Verified: true`, and an empty or whitespace-only `CounterfactualTest`
- **WHEN** `ApplyFixGuidedVerificationFilter` is called
- **THEN** the returned finding has `VerificationStatus` equal to `"unverified_advisory"`, `BlockingCount` is `0`, `VerifiedCount` is `0`, and `DowngradedCount` is `1`

### Requirement: Medium and low findings pass through without verification requirement

`ApplyFixGuidedVerificationFilter` MUST mark `medium` and `low` findings as `not_required` and MUST NOT count them as blocking, verified, or downgraded.

#### Scenario: Medium and low findings receive not_required status
- **GIVEN** `ReviewFinding` entries with `Severity: "medium"` and `Severity: "low"`
- **WHEN** `ApplyFixGuidedVerificationFilter` is called
- **THEN** both returned findings have `VerificationStatus` equal to `"not_required"`, and `BlockingCount`, `VerifiedCount`, and `DowngradedCount` are all `0`

### Requirement: Пакетная архивация вмерженных изменений из openspec/changes/
Процесс сопровождения `openspec/` MUST архивировать в `openspec/changes/archive/YYYY-MM-DD-<change>/` только те изменения из `openspec/changes/`, чья реализация подтверждена в истории `main` (`git log main`). При архивации все дельта-требования MUST быть слиты в канонические спецификации `openspec/specs/<canonical>/spec.md` без сохранения сырых заголовков `## ADDED|MODIFIED|REMOVED Requirements`, а после архивации всех изменений, использовавших grandfathered-исключения, соответствующие временные записи SHOULD быть удалены из `canonical_capabilities` в `openspec/config.yaml`. Изменения без подтвержденной реализации в `main` MUST NOT архивироваться.

#### Scenario: Архивация подтвержденного вмерженного изменения со слиянием дельты
- **GIVEN** активное изменение `openspec/changes/<change>/` имеет подтвержденный коммит реализации в `main` и валидную дельту для канонической возможности
- **WHEN** выполняется архивация изменения в `openspec/changes/archive/YYYY-MM-DD-<change>/` и запускается `ctx agent spec validate`
- **THEN** дельта-требования присутствуют в `openspec/specs/<canonical>/spec.md` внутри единой секции `## Requirements`
- **AND** исходный каталог `openspec/changes/<change>/` перенесен в `openspec/changes/archive/`, а `ctx agent spec validate` завершается без ошибок

#### Scenario: Отказ от архивации незавершенного изменения без коммита в main
- **GIVEN** активное изменение в `openspec/changes/<wip-change>/` не имеет подтвержденной реализации в `main`
- **WHEN** проводится аудит кандидатов на архивацию по `git log main`
- **THEN** каталог `openspec/changes/<wip-change>/` остается в активных изменениях и не переносится в `openspec/changes/archive/`
- **AND** его незавершенные дельты не сливаются в базовые спецификации `openspec/specs/`

### Requirement: Безошибочная консолидация неканонических capabilities в 11 канонических доменов
Консолидация неканонических каталогов `openspec/specs/<non-canonical>/spec.md` (выявленных командой `ctx agent spec audit`) в 11 канонических capabilities из `openspec/config.yaml` MUST сохранять все блоки `### Requirement:` и все их `#### Scenario:` с соблюдением глаголов RFC 2119 и структуры `GIVEN`/`WHEN`/`THEN`. После переноса исходный неканонический каталог MUST быть удален, `ctx agent spec validate` MUST завершаться без ошибок, а `ctx agent spec audit` MUST фиксировать уменьшение счетчика `non_canonical` ровно на число консолидированных каталогов. Консолидация, приводящая к потере требований или нарушению синтаксиса спецификации, MUST отклоняться валидатором до коммита.

#### Scenario: Консолидация пачки неканонических capabilities без потери требований и сценариев
- **GIVEN** `ctx agent spec audit` сообщает о наличии неканонических capabilities в `openspec/specs/` с известным числом требований и сценариев
- **WHEN** требования и сценарии первой пачки переносятся в целевые канонические файлы `openspec/specs/<canonical>/spec.md`, исходные каталоги удаляются и выполняются `ctx agent spec validate` и `ctx agent spec audit`
- **THEN** `ctx agent spec validate` завершается с нулем ошибок
- **AND** `ctx agent spec audit` показывает уменьшение `non_canonical` на размер пачки при сохранении всех перенесенных требований и сценариев

#### Scenario: Обнаружение невалидной спецификации после некорректной консолидации
- **GIVEN** при переносе блока `### Requirement:` в канонический файл был потерян глагол RFC 2119 или условие `THEN` в `#### Scenario:`
- **WHEN** запускается `ctx agent spec validate`
- **THEN** валидатор завершается с ненулевым кодом возврата и указывает конкретный файл и нарушение
- **AND** изменения не допускаются к коммиту до исправления спецификации

### Requirement: Проверка импорта корневого пакета модуля и wildcard-паттерна ./... в C3 фитнес-функции

Функция `checkGoC3Boundaries` (`internal/openspec/arch_fitness.go`) MUST проверять правило `allowed_imports` не только для подпакетов вида `<modPath>/...`, но и для прямого импорта корневого пакета самого Go-модуля (`imp == modPath`, например компонента `embed` с `packages: ["."]`). Функция `componentMatchesPkg` MUST сопоставлять wildcard-паттерн `./...` (`base == "."`) как с корневым пакетом `"."`, так и с любым непустым относительным подпакетом модуля.

#### Scenario: checkGoC3Boundaries фиксирует запрещенный импорт корневого пакета модуля
- **GIVEN** Go-модуль `example.com/demo` с корневым пакетом `.` (компонент `root`) и пакетом `internal/worker` (компонент `worker`, у которого `allowed_imports` не включает `root`), причем `internal/worker` импортирует `"example.com/demo"`
- **WHEN** выполняется `openspec.CheckArchitecture(ctx, repoRoot)`
- **THEN** отчет возвращает `C3Status == "failed"` и нарушение `Rule == "forbidden_import"` для компонента `worker` с `ForbiddenImport == "."`

#### Scenario: componentMatchesPkg сопоставляет паттерн ./... с корнем и подпакетами модуля
- **GIVEN** компонент `C3Component` с `Packages: []string{"./..."}`
- **WHEN** вызывается `componentMatchesPkg` для относительных путей `"."`, `"cmd/ctx"` и `"internal/openspec"`
- **THEN** функция возвращает `true` для всех трех путей и `false` для пустой строки `""`

### Requirement: Строгая валидация границ слов WHEN/THEN и пропуск code fences в proposal.md

Функция `ValidateSpecMarkdown` (`internal/openspec/openspec.go`) MUST проверять наличие условий `WHEN` и `THEN` в теле каждого `#### Scenario:` по границам слов (`\bWHEN\b` и `\bTHEN\b`, без учета регистра), отклоняя ложные совпадения подстрок внутри других слов (например `WHENEVER` или `AUTHENTICATE`). Функция `proposalAllowsNewCapability` MUST отслеживать и пропускать fenced code blocks (` ``` ` и `~~~`), чтобы пример директивы `new_capability: true` внутри блока кода в `proposal.md` не отключал проверку `canonical_capabilities`.

#### Scenario: ValidateSpecMarkdown отклоняет сценарий с подстроками WHENEVER и AUTHENTICATE вместо WHEN и THEN
- **GIVEN** спецификация с требованием `### Requirement:` (содержащим глагол `SHALL`) и сценарием `#### Scenario: False positive check`, тело которого содержит только слова `WHENEVER` и `AUTHENTICATE` без отдельных слов `WHEN` и `THEN`
- **WHEN** выполняется `openspec.ValidateSpecMarkdown`
- **THEN** валидатор возвращает ошибку, сообщающую о необходимости условий `WHEN` и `THEN` в сценарии

#### Scenario: proposalAllowsNewCapability игнорирует new_capability: true внутри fenced code block
- **GIVEN** `openspec/config.yaml` с `canonical_capabilities: [openspec-governance]` и изменение `openspec/changes/demo/` с неканонической дельтой `specs/custom-cap/spec.md`, в чьем `proposal.md` строка `new_capability: true` встречается только внутри fenced code block
- **WHEN** выполняется `openspec.ValidateChange(repoRoot, "demo")`
- **THEN** `proposalAllowsNewCapability` возвращает `false` и `ValidateChange` отклоняет неканоническую возможность `custom-cap`

### Requirement: Синхронизация доказательств сценариев с привязкой к `(spec_revision, spec_sha256)` поверх `task_assignments`
`control-plane` SHALL предоставлять эндпоинт `POST /api/v1/tasks/{id}/scenario-evidence` (доступный ролям `member` и `admin`; `403 Forbidden` для `viewer`) и сервисный метод `TaskTraceabilityService.RecordScenarioEvidence`, переиспользующие таблицу `task_assignments(task_id, requirement_ref, coverage_json)` и контракт полей `tasks.json` (`scenario_id`, `evidence_hash`, `spec_sha256`, `spec_revision`, `status` в `passing|failing|pending`, опционально `requirement_ref`, `commit_sha`, `admission_id`, `note`). Каждая запись доказательства MUST проходить fail-closed сканирование секретов и маскирование PII (с возвратом `422 Unprocessable Entity` при наличии секрета и `503 Service Unavailable` при недоступном сканере), сохранять `actor_id` и метку времени `verified_at`, фиксировать отредактированное событие аудита без сырого текста и сохранять полную историю подтверждений по всем `(spec_revision, spec_sha256)` без затирания предыдущих ревизий.

#### Scenario: Запись подтверждения сценария фиксирует `evidence_hash`, `spec_revision`, `spec_sha256` и `commit_sha`
- **GIVEN** задача `T1` связана со спецификацией `S1` (ревизия `1`, `current_sha256 = "sha_v1"`) по сценарию `"governance/revision-evidence"`
- **WHEN** участник `member` отправляет `POST /api/v1/tasks/{T1}/scenario-evidence` с `scenario_id = "governance/revision-evidence"`, `status = "passing"`, `evidence_hash = "evhash001"`, `spec_revision = 1`, `spec_sha256 = "sha_v1"` и `commit_sha = "abc1234"`
- **THEN** сервер отвечает `200 OK` с сохраненной записью доказательства в `task_assignments.coverage_json`
- **AND** `GET /api/v1/tasks/{T1}/traceability` и `GET /api/v1/specs/{S1.slug}/traceability` отображают сценарий `"governance/revision-evidence"` со статусом `passing`, `evidence_hash = "evhash001"` и `commit_sha = "abc1234"`

#### Scenario: Отклонение невалидного статуса, роли `viewer` или секрета в заметке доказательства
- **GIVEN** существующая задача `T1` и аутентифицированные участники `viewer` и `member`
- **WHEN** `viewer` отправляет `POST /api/v1/tasks/{T1}/scenario-evidence`, либо `member` отправляет пустой `evidence_hash` или неподдерживаемый `status = "unknown"`, либо заметку с фрагментом секрета, детектируемым сканером
- **THEN** запрос от `viewer` отклоняется с `403 Forbidden`, а невалидные поля или секрет отклоняются с `422 Unprocessable Entity` без записи в `task_assignments`

### Requirement: Непереносимость прошлых проверок сценариев при выпуске новой ревизии спецификации
При изменении `current_sha256` или увеличении `revision` спецификации старые подтверждения сценариев MUST NOT переноситься на новую ревизию. Все ранее записанные проверки MUST сохраняться в историческом массиве `historical_evidence` за их исходными `(spec_revision, spec_sha256)`, а в прямой (`GET /api/v1/tasks/{id}/traceability`) и обратной (`GET /api/v1/specs/{slug}/traceability`) проекциях для новой ревизии спецификации такой сценарий MUST отображаться со статусом `stale` (и попадать в `unverified_scenarios`), а привязанная запись `task_spec_links` MUST отмечать `revision_drifted: true`. Сценарий без единой проверки за всю историю MUST отображаться со статусом `unverified`. Только новая запись доказательства с актуальными `(spec_revision, spec_sha256)` MUST переводить текущий статус сценария обратно в `passing`.

#### Scenario: Выход новой ревизии спецификации оставляет старую проверку в истории и помечает текущую ревизию как `stale`
- **GIVEN** спецификация `S1` (ревизия `1`, `current_sha256 = "sha_v1"`) имеет связанную задачу `T1` и подтвержденный сценарий `"governance/check-v1"` со статусом `passing` и `evidence_hash = "ev_v1"` на `(rev=1, sha="sha_v1")`
- **WHEN** спецификация `S1` обновляется до ревизии `2` с новым `current_sha256 = "sha_v2"`, после чего запрашиваются `GET /api/v1/tasks/{T1}/traceability` и `GET /api/v1/specs/{S1.slug}/traceability`
- **THEN** в обеих проекциях `revision_drifted` равен `true`, текущий статус сценария `"governance/check-v1"` равен `stale` (не `passing`), сценарий присутствует в `unverified_scenarios`, а проверка `(rev=1, sha="sha_v1", evidence_hash="ev_v1")` сохранена в `historical_evidence`
- **WHEN** для `T1` записывается новое подтверждение сценария `"governance/check-v1"` с `spec_revision = 2`, `spec_sha256 = "sha_v2"` и `evidence_hash = "ev_v2"`
- **THEN** текущий статус сценария становится `passing` с `evidence_hash = "ev_v2"`, сценарий исчезает из `unverified_scenarios`, а историческая проверка `ev_v1` за ревизию `1` по-прежнему доступна в `historical_evidence`

### Requirement: Релизная документация и CHANGELOG в формате Keep a Changelog для релиза v0.5.0

Репозиторий MUST содержать файл `CHANGELOG.md` в формате Keep a Changelog с разделом `v0.5.0`, сформированным строго по подтвержденной истории `git log v0.4.0..HEAD` и структурированным по направлениям: Security & Governance Hardening, PostgreSQL 17 & Sync Reliability, Сквозная связность C1-C4 / Specs / Tasks / URLs (Волны 1-4 и `sdd-101`), а также CLI, Harness & Docker. Документация в `README.md`, `docs/README.md`, `docs/architecture.md`, `docs/workflow-and-collaboration.md`, `docs/security-and-resilience.md` и `docs/ROADMAP.md` MUST отражать ключевые возможности и гарантии `v0.5.0` (единые канонические URL `/<project>/<repo>/...` и `/revisions/<rev>`, C1-C4 трассировщик и основания ребер `EdgeEvidenceKind` / `ReverseResolveC4`, `task_spec_links` / сценарии / `admissions`, 3 факта завершения, сводку продолжения и усиление безопасности), MUST NOT содержать сырые секреты или PII, и MUST успешно собираться генератором GitHub Pages (`scripts/gen_pages.go`) без битых локальных ссылок.

#### Scenario: Проверка CHANGELOG.md для релиза v0.5.0 по фактической истории git
- **GIVEN** репозиторий в состоянии подготовки релиза `v0.5.0` с коммитами `v0.4.0..HEAD`
- **WHEN** проверяется файл `CHANGELOG.md`
- **THEN** файл соответствует структуре Keep a Changelog и содержит раздел `v0.5.0` со всеми четырьмя тематическими направлениями изменений, подтвержденными историей `git log v0.4.0..HEAD`
- **AND** текст `CHANGELOG.md` не содержит секретов, сырых PII или декоративных символов

#### Scenario: Обновленная документация docs/ собирается генератором GitHub Pages без битых ссылок
- **GIVEN** обновленные файлы `README.md`, `docs/README.md`, `docs/architecture.md`, `docs/workflow-and-collaboration.md`, `docs/security-and-resilience.md` и `docs/ROADMAP.md`
- **WHEN** выполняется `go test -race -tags pagesgen ./scripts` и `go test -race ./cmd/ctx-serve -run TestGitHubReleaseAndPagesConfiguration`
- **THEN** генератор `scripts/gen_pages.go` собирает сайт в герметичный временный каталог без ошибок, предупреждений о битых ссылках или непереписанных `.md`-ссылок
- **AND** сгенерированные `docs/roadmap.html`, страницы документации и `search-index.json` проходят все проверки `scripts/gen_pages_test.go`

### Requirement: Чистое прохождение линтеров перед релизом v0.5.0 (errorlint, perfsprint, gosec G404)

Тестовый хелпер `validateGitHubPagesArtifact` в `cmd/ctx-serve/github_installer_test.go` MUST оборачивать ненулевые ошибки `os.Stat` с помощью `%w` (с отдельной обработкой случая `err == nil`) и использовать `errors.New` для статических сообщений об ошибках без аргументов форматирования, чтобы исключить замечания `errorlint` и `perfsprint` при сохранении fail-closed поведения. Расчет джиттера retry/backoff в `internal/sources/confluence/client.go` MUST использовать криптостойкий источник случайности из стандартной библиотеки (`crypto/rand`) с диапазоном множителя `[0.5, 1.0]` и безопасным fallback при ошибке чтения энтропии, не импортируя `math/rand/v2` и не вызывая `gosec G404` без `//nolint`.

#### Scenario: Отсутствие замечаний errorlint и perfsprint в github_installer_test.go
- **GIVEN** обновленный файл `cmd/ctx-serve/github_installer_test.go`
- **WHEN** выполняются `golangci-lint run ./cmd/ctx-serve/...` и `go test -race ./cmd/ctx-serve -run 'TestGitHubReleaseAndPagesConfiguration|TestGitHubPagesArtifactValidation'`
- **THEN** линтер завершается с кодом возврата `0` без замечаний `errorlint` и `perfsprint`
- **AND** все позитивные и fail-closed негативные тесты проверки артефакта GitHub Pages проходят успешно

#### Scenario: Криптостойкий джиттер retry/backoff в Confluence-клиенте без gosec G404
- **GIVEN** обновленный `internal/sources/confluence/client.go` с хелпером джиттера на базе `crypto/rand`
- **WHEN** выполняются `golangci-lint run ./internal/sources/confluence/...` и `go test -race ./internal/sources/confluence/...`
- **THEN** линтер завершается с кодом возврата `0` без замечаний `gosec G404` и без директив `//nolint`
- **AND** вычисляемая задержка backoff остается в пределах `[0.5 * delay, 1.0 * delay]`, а все тесты пагинации и retry/backoff клиента Confluence проходят успешно

#### Scenario: Полный прогон make check и arch check завершается без ошибок перед релизом v0.5.0
- **GIVEN** применены все изменения документации и исправления 4 lint-замечаний в рамках `docs-and-release-v050-prep`
- **WHEN** выполняются `make check` и `ctx agent arch check --dir .`
- **THEN** `golangci-lint run ./...`, `govulncheck ./...`, `go vet ./...`, `go test -race ./...`, `go test -race -tags pagesgen ./scripts`, `ctx agent spec validate --dir .` и `ctx agent arch check --dir .` завершаются с кодом возврата `0`

### Requirement: Change Name Path Traversal Guard
`internal/openspec/openspec.go` MUST provide a shared `validateChangeName(name string) error` helper that rejects empty or whitespace-only names, `"archive"`, `"."`, `".."`, names containing `/` or `\`, and names containing ASCII control characters (`< 0x20` or `0x7f`). `ValidateChange`, `ArchiveChange`, and `ChangeSpecBundle` MUST call `validateChangeName` before constructing filesystem paths or performing any filesystem read or rename operation.

#### Scenario: Path traversal and reserved change names are rejected
- **GIVEN** a repository root containing valid files in `openspec/changes/` and `openspec/specs/`
- **WHEN** `ValidateChange`, `ArchiveChange`, or `ChangeSpecBundle` is called with `changeName` set to `"../specs"`, `"archive"`, `"."`, `".."`, `"nested/change"`, or `"win\\change"`
- **THEN** `ValidateChange` returns a validation issue rejecting the invalid change name without reading outside `openspec/changes/`
- **AND** `ArchiveChange` returns an error without modifying or renaming any directory
- **AND** `ChangeSpecBundle` returns `("", "", false)`

#### Scenario: Control characters and empty change names are rejected
- **GIVEN** a repository root
- **WHEN** `ValidateChange`, `ArchiveChange`, or `ChangeSpecBundle` is called with `changeName` set to `""`, `"   "`, `"bad\x00name"`, `"bad\nname"`, or `"bad\x7fname"`
- **THEN** `validateChangeName` returns an error and all three entrypoints fail closed without touching the filesystem

#### Scenario: Valid kebab-case change names are accepted
- **GIVEN** a valid OpenSpec change directory `openspec/changes/feat-valid-1`
- **WHEN** `ValidateChange` and `ChangeSpecBundle` are called with `changeName = "feat-valid-1"`
- **THEN** `validateChangeName` returns `nil` and normal validation and spec bundling proceed

### Requirement: Shared Memoized Glob Matching for Project Scope and CtxIgnore
`matchGlob` in `internal/openspec/ctxignore.go` MUST memoize segment recursion over `(patIdx, tgtIdx)` using a `[2]int` DP cache so patterns containing multiple `**` segments execute in polynomial time without exponential backtracking. `matchGlobPath` in `internal/openspec/project_scope.go` MUST delegate glob matching to the shared memoized `matchGlob` so `archive_paths` and `ignore_paths` accurately match recursive wildcard globs (such as `docs/**/*.md`, `**/*.bak`, and multi-`**` patterns) while preserving directory-prefix matching for bare directory rules.

#### Scenario: Project scope matches recursive wildcard globs accurately
- **GIVEN** an OpenSpec `Config` with `ArchivePaths: ["docs/**/*.md", "a/**/b/**/*.txt"]` and `IgnorePaths: ["**/*.bak", "tmp/"]`
- **WHEN** `IsArchivedOrIgnoredPath` evaluates `"docs/guide/intro.md"`, `"docs/readme.md"`, `"a/x/y/b/z/notes.txt"`, `"nested/dir/cache.bak"`, `"tmp/file.go"`, and `"docs/guide/intro.txt"`
- **THEN** the first five paths return `true`
- **AND** `"docs/guide/intro.txt"` returns `false`

#### Scenario: Multi-double-star globs complete in polynomial time without backtracking blowup
- **GIVEN** a pattern with many consecutive `**` segments such as `"**/**/**/**/**/**/**/**/nonexistent.md"` and a deep non-matching target path of 30 segments
- **WHEN** `matchGlob` and `IsArchivedOrIgnoredPath` evaluate the pattern against the target path
- **THEN** both return `false` deterministically in polynomial time without hanging

### Requirement: CommonMark Fence Parity Across OpenSpec Markdown Scanners
`GenerateTaskRegistryFromSpecs` (`internal/openspec/tasks_registry.go`), `countRequirementsAndScenarios` (`internal/openspec/spec_audit.go`), and `ParseSpecInvariants` (`internal/openspec/invariant_spec.go`) MUST reuse the CommonMark-compliant `parseFenceOpen` and `isFenceClose` helpers from `internal/openspec/openspec.go` so headings inside fenced code blocks -- including backtick fences, tilde (`~~~`) fences, and inner 3-backtick blocks nested inside 4-backtick fences -- are ignored consistently, and single-line inline backtick spans do not open a fence.

#### Scenario: Task registry ignores scenarios inside fenced and nested code blocks
- **GIVEN** a change spec `specs/openspec-governance/spec.md` containing one real `#### Scenario: Real scenario` and fake `#### Scenario: Fake scenario` lines inside both a 3-backtick fence and a 4-backtick fence enclosing inner 3-backtick markers
- **WHEN** `GenerateTaskRegistryFromSpecs` generates `tasks.json`
- **THEN** the resulting `TaskRegistry.Scenarios` contains only `"Real scenario"` and excludes every fenced fake scenario

#### Scenario: Spec audit ignores requirements and scenarios inside nested 4-backtick fences
- **GIVEN** a capability spec containing 1 real requirement with 1 real scenario plus a 4-backtick fenced example containing inner 3-backtick fences and fake `### Requirement:` and `#### Scenario:` lines
- **WHEN** `AuditSpecs` scans the repository
- **THEN** the capability entry reports `Requirements == 1` and `Scenarios == 1`

#### Scenario: Invariant parser ignores invariants inside nested 4-backtick fences
- **GIVEN** OpenSpec Markdown containing 1 real `#### Invariant: Real invariant` and a fake `#### Invariant: Fenced invariant` inside a 4-backtick fence enclosing inner 3-backtick markers
- **WHEN** `ParseSpecInvariants` parses the Markdown
- **THEN** it returns exactly 1 invariant titled `"Real invariant"` and ignores the fenced invariant
