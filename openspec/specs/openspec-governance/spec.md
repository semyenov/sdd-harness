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

### Requirement: Валидация канонической таксономии возможностей
Когда `openspec/config.yaml` задает непустой список `canonical_capabilities`, `openspec.ValidateChange` (`ctx agent spec validate`) SHALL отклонять любую дельта-спецификацию `openspec/changes/<slug>/specs/<cap>/spec.md`, у которой `<cap>` отсутствует в `canonical_capabilities` и еще не существует в `openspec/specs/<cap>`, если только `openspec/changes/<slug>/proposal.md` явно не объявляет `new_capability: true`.

#### Scenario: Неканоническая новая возможность без явного разрешения не проходит валидацию
- **GIVEN** `openspec/config.yaml` объявляет `canonical_capabilities: [ctx-cli-and-home, openspec-governance]`
- **AND** каталог `openspec/specs/ad-hoc-fix` не существует
- **AND** `openspec/changes/my-fix/proposal.md` не объявляет `new_capability: true`
- **WHEN** `ValidateChange` валидирует `openspec/changes/my-fix`, содержащее `specs/ad-hoc-fix/spec.md`
- **THEN** валидация возвращает ошибку о том, что `ad-hoc-fix` отсутствует в `canonical_capabilities`

#### Scenario: Неканоническая новая возможность с явным разрешением проходит валидацию
- **GIVEN** `openspec/config.yaml` объявляет `canonical_capabilities: [ctx-cli-and-home, openspec-governance]`
- **AND** `openspec/changes/new-domain/proposal.md` объявляет `new_capability: true`
- **WHEN** `ValidateChange` валидирует `openspec/changes/new-domain`, содержащее `specs/new-domain/spec.md`
- **THEN** валидация завершается успешно без ошибки канонической возможности

#### Scenario: Существующий каталог возможности в openspec/specs сохраняет обратную совместимость
- **GIVEN** `openspec/config.yaml` объявляет `canonical_capabilities: [ctx-cli-and-home]`
- **AND** каталог `openspec/specs/legacy-cap` уже существует
- **WHEN** `ValidateChange` валидирует `openspec/changes/update-legacy`, содержащее `specs/legacy-cap/spec.md`
- **THEN** валидация завершается успешно без требования `new_capability: true`

### Requirement: Детерминированная генерация черновиков для brownfield-репозитория
`ctx agent discover --generate-drafts` MUST детерминированно генерировать черновики `openspec/architecture.yaml` и `AGENTS.md` на основе отчета `DiscoverRepository` (языки, модули, AST-граф символов и импортов, команды верификации). Без флага `--force` существующие файлы MUST NOT перезаписываться. Сгенерированный `openspec/architecture.yaml` MUST проходить `ValidateArchitecture` и `CheckArchitecture` (`ctx agent arch check`).

#### Scenario: Генерация черновиков в brownfield-репозитории без существующих файлов
- **GIVEN** репозиторий с пакетами исходного кода Go и без файлов `openspec/architecture.yaml` и `AGENTS.md`
- **WHEN** выполняется `ctx agent discover --dir <repo> --generate-drafts`
- **THEN** файлы `openspec/architecture.yaml` и `AGENTS.md` создаются детерминированно
- **AND** `CheckArchitecture` успешно проходит на сгенерированном `openspec/architecture.yaml`

#### Scenario: Существующие файлы сохраняются, если не указан --force
- **GIVEN** репозиторий, в котором уже есть `openspec/architecture.yaml` и `AGENTS.md`
- **WHEN** выполняется `ctx agent discover --dir <repo> --generate-drafts` без `--force`
- **THEN** ни один из файлов не изменяется и оба отображаются в отчете как пропущенные
- **WHEN** выполняется `ctx agent discover --dir <repo> --generate-drafts --force`
- **THEN** оба файла перезаписываются заново сгенерированными черновиками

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

### Requirement: Обнаружение изменений production-кода без обновлений спецификаций

`DetectSpecDrift` SHALL проверять `changedFiles` и выявлять файлы production-кода в `cmd/` или `internal/` (исключая `*_test.go`), которые были изменены без сопутствующей правки в `openspec/specs/` или `openspec/changes/`.

#### Scenario: Изменение production-кода без обновлений спецификаций возвращает orphan_changes
- **GIVEN** `changedFiles` содержит `internal/openspec/spec_drift.go` и `cmd/ctx/main.go` и не содержит файлов в `openspec/specs/` или `openspec/changes/`
- **WHEN** вызывается `DetectSpecDrift`
- **THEN** `Status` равен `"orphan_changes"`
- **AND** `OrphanCodeFiles` содержит `cmd/ctx/main.go` и `internal/openspec/spec_drift.go` в отсортированном порядке

#### Scenario: Изменение production-кода вместе с правкой спецификации считается чистым
- **GIVEN** `changedFiles` содержит `internal/openspec/spec_drift.go` и `openspec/changes/spec-drift-and-rework-telemetry/specs/spec-drift/spec.md`
- **WHEN** вызывается `DetectSpecDrift`
- **THEN** `Status` равен `"clean"`
- **AND** `OrphanCodeFiles` пуст

#### Scenario: Изменения только тестов и не-production файлов считаются чистыми
- **GIVEN** `changedFiles` содержит только `internal/openspec/spec_drift_test.go` и `README.md`
- **WHEN** вызывается `DetectSpecDrift`
- **THEN** `Status` равен `"clean"`
- **AND** `OrphanCodeFiles` пуст

### Requirement: Расчет краткосрочного rework-churn по окну коммитов

`ComputeShortTermChurn` SHALL агрегировать правки файлов по `commitFiles`, вычислять `TotalEdits`, `UniqueFiles`, `ReworkRatio` (долю уникальных файлов, измененных не менее двух раз) и возвращать `HighChurnFiles` в лексикографическом порядке.

#### Scenario: Повторные правки одних и тех же файлов формируют rework ratio и список high-churn
- **GIVEN** окно из 3 коммитов, в котором `internal/a.go` изменен в 3 коммитах, `internal/b.go` -- в 2 коммитах, а `internal/c.go` и `internal/d.go` -- по 1 разу
- **WHEN** вызывается `ComputeShortTermChurn`
- **THEN** `TotalEdits` равен 7
- **AND** `UniqueFiles` равен 4
- **AND** `ReworkRatio` равен 0.5
- **AND** `HighChurnFiles` равен `["internal/a.go", "internal/b.go"]`

#### Scenario: Пустое окно коммитов возвращает нулевой churn
- **GIVEN** пустой срез `commitFiles`
- **WHEN** вызывается `ComputeShortTermChurn`
- **THEN** `TotalEdits` равен 0
- **AND** `UniqueFiles` равен 0
- **AND** `ReworkRatio` равен 0
- **AND** `HighChurnFiles` пуст

### Requirement: Преобразование измененных Go-файлов в отсортированный список уникальных Go-пакетов

`ResolveChangedGoPackages` SHALL сопоставлять относительные к корню репозитория пути измененных `.go`-файлов с отсортированным дедуплицированным срезом шаблонов Go-пакетов (`./<dir>` или `.` для корневых Go-файлов).

#### Scenario: Несколько Go-файлов в разных пакетах преобразуются в отсортированный список уникальных пакетов
- **GIVEN** измененные файлы `internal/api/server.go`, `cmd/ctx/main.go` и `internal/api/routes.go`
- **WHEN** вызывается `ResolveChangedGoPackages`
- **THEN** функция возвращает `[]string{"./cmd/ctx", "./internal/api"}`

#### Scenario: Ведущий префикс dot-slash и дублирующиеся пути нормализуются
- **GIVEN** измененные файлы `./internal/openspec/diff_packages.go` и `internal/openspec/diff_packages_test.go`
- **WHEN** вызывается `ResolveChangedGoPackages`
- **THEN** функция возвращает `[]string{"./internal/openspec"}`

### Requirement: Эскалация к полному прогону тестов при изменении зависимостей или контрактов

`ResolveChangedGoPackages` SHALL возвращать `[]string{"./..."}` всякий раз, когда в `changedFiles` присутствует `go.mod`, `go.sum` или любой файл в `internal/contracts/`.

#### Scenario: Изменение go.mod запускает полный прогон пакетов
- **GIVEN** измененные файлы `internal/api/server.go` и `go.mod`
- **WHEN** вызывается `ResolveChangedGoPackages`
- **THEN** функция возвращает `[]string{"./..."}`

#### Scenario: Изменение go.sum запускает полный прогон пакетов
- **GIVEN** измененный файл `go.sum`
- **WHEN** вызывается `ResolveChangedGoPackages`
- **THEN** функция возвращает `[]string{"./..."}`

#### Scenario: Изменение internal/contracts запускает полный прогон пакетов
- **GIVEN** измененные файлы `internal/contracts/types.go` и `docs/guide.md`
- **WHEN** вызывается `ResolveChangedGoPackages`
- **THEN** функция возвращает `[]string{"./..."}`

### Requirement: Игнорирование изменений, затрагивающих только документацию

`ResolveChangedGoPackages` SHALL игнорировать изменения в `docs/`, `openspec/` и `README.md`, возвращая пустой срез, если ни один тестируемый Go-пакет не затронут.

#### Scenario: Правки только документации возвращают пустой список пакетов
- **GIVEN** измененные файлы `docs/architecture.md`, `README.md` и `openspec/changes/diff-fast-verification/proposal.md`
- **WHEN** вызывается `ResolveChangedGoPackages`
- **THEN** функция возвращает пустой срез `[]string{}`

### Requirement: Блокировка перехода в статус done без утвержденного приемочного чекпоинта

Когда `PATCH /api/v1/tasks/{id}` запрашивает `status: "done"` для задачи, чей текущий статус не `done`, и запрос не является административным переопределением `force: true`, сервер MUST проверить наличие хотя бы одной связанной с задачей страницы `action_page` в статусе `answered`. Если таковой нет, сервер MUST отклонить запрос с кодом `409 Conflict`.

#### Scenario: Переход в статус done без утвержденного чекпоинта возвращает 409 Conflict
- **GIVEN** существующая задача в статусе `in_review` без `action_page` в статусе `answered`
- **WHEN** участник `member` вызывает `PATCH /api/v1/tasks/{id}` со `status: "done"`
- **THEN** сервер отвечает `409 Conflict` с сообщением об ошибке на русском языке, предписывающим опубликовать `checkpoint --stage review` и дождаться утверждения

#### Scenario: Переход в статус done с утвержденным чекпоинтом завершается с 200 OK
- **GIVEN** существующая задача в статусе `in_review` с привязанной к ней `action_page` в статусе `answered`
- **WHEN** участник `member` вызывает `PATCH /api/v1/tasks/{id}` со `status: "done"`
- **THEN** сервер отвечает `200 OK` и обновляет статус задачи на `done`

### Requirement: Принудительное переопределение перехода в done только для администратора

`PATCH /api/v1/tasks/{id}` MUST поддерживать опциональное поле `force: true`, которое обходит гейт приемочного чекпоинта ТОЛЬКО когда аутентифицированный актор имеет роль `admin`.

#### Scenario: Администратор с force=true обходит гейт чекпоинта
- **GIVEN** существующая задача в статусе `in_review` без `action_page` в статусе `answered`
- **WHEN** актор с ролью `admin` вызывает `PATCH /api/v1/tasks/{id}` со `status: "done"` и `force: true`
- **THEN** сервер отвечает `200 OK` и обновляет статус задачи на `done`

#### Scenario: Не-администратор с force=true отклоняется с 409 Conflict
- **GIVEN** существующая задача в статусе `in_review` без `action_page` в статусе `answered`
- **WHEN** актор без роли администратора (`member`) вызывает `PATCH /api/v1/tasks/{id}` со `status: "done"` и `force: true`
- **THEN** сервер отвечает `409 Conflict`

### Requirement: Поддержка флага --force в CLI ctx agent close

`ctx agent close` MUST поддерживать булев флаг `--force`, добавляющий `force: true` в тело запроса `PATCH /api/v1/tasks/{id}`.

#### Scenario: ctx agent close --force отправляет force=true в теле PATCH
- **GIVEN** Git-репозиторий с коммитом и задача в CTX Hub
- **WHEN** выполняется `ctx agent close --task <id> --summary "Done" --force`
- **THEN** CLI отправляет `PATCH /api/v1/tasks/{id}` с полем `force: true` в JSON-полезной нагрузке

### Requirement: Слепой пакет ревью удаляет заметки исполнителя и цепочку рассуждений агента

`BuildBlindReviewBundle` MUST исключать `ExecutorNotes` и `AgentCoT` из возвращаемого `BlindReviewBundle` и записывать `"executor_notes"` и/или `"agent_cot"` в `StrippedFields` всякий раз, когда соответствующие входные поля непусты.

#### Scenario: Заметки исполнителя и CoT агента удаляются и фиксируются
- **GIVEN** структура `BlindReviewInput` с непустыми `SpecMarkdown`, `GitDiff`, `ExecutorNotes` и `AgentCoT`
- **WHEN** вызывается `BuildBlindReviewBundle(in)`
- **THEN** возвращается `BlindReviewBundle`, чья JSON-сериализация не содержит ни содержимого `ExecutorNotes`, ни `AgentCoT`, а `StrippedFields` равно `["executor_notes", "agent_cot"]`

#### Scenario: Чистые входные данные без заметок исполнителя и CoT дают пустой StrippedFields
- **GIVEN** структура `BlindReviewInput` с непустыми `SpecMarkdown` и `GitDiff` и пустыми `ExecutorNotes` и `AgentCoT`
- **WHEN** вызывается `BuildBlindReviewBundle(in)`
- **THEN** возвращается `BlindReviewBundle` с пустым срезом `StrippedFields`

### Requirement: Слепой пакет ревью требует непустую спецификацию и git diff

`BuildBlindReviewBundle` MUST отклонять входные данные с пустым или состоящим только из пробелов `SpecMarkdown` (`ErrEmptySpecMarkdown`), пустым или состоящим только из пробелов `GitDiff` (`ErrEmptyGitDiff`) или некорректно сформированным `SpecSHA256` (`ErrInvalidSpecSHA256`).

#### Scenario: Пустой SpecMarkdown отклоняется
- **GIVEN** структура `BlindReviewInput` с пустым или состоящим только из пробелов `SpecMarkdown` и непустым `GitDiff`
- **WHEN** вызывается `BuildBlindReviewBundle(in)`
- **THEN** функция возвращает ошибку, оборачивающую `ErrEmptySpecMarkdown`

#### Scenario: Пустой GitDiff отклоняется
- **GIVEN** структура `BlindReviewInput` с непустым `SpecMarkdown` и пустым или состоящим только из пробелов `GitDiff`
- **WHEN** вызывается `BuildBlindReviewBundle(in)`
- **THEN** функция возвращает ошибку, оборачивающую `ErrEmptyGitDiff`

### Requirement: Слепой пакет ревью формирует детерминированный аудитный SHA-256

`BuildBlindReviewBundle` MUST вычислять детерминированный 64-символьный `BundleSHA256` в нижнем hex-регистре по санитизированной полезной нагрузке ревью (`SpecMarkdown`, `SpecSHA256`, `GitDiff` и нормализованному `ChangedFiles`), независимо от порядка элементов в `ChangedFiles` и содержимого удаленных `ExecutorNotes`/`AgentCoT`.

#### Scenario: Идентичное санитизированное содержимое дает идентичный BundleSHA256
- **GIVEN** два значения `BlindReviewInput` с одинаковыми `SpecMarkdown` и `GitDiff`, одинаковым набором `ChangedFiles` в разном порядке и различными значениями `ExecutorNotes` и `AgentCoT`
- **WHEN** для обоих входных наборов вызывается `BuildBlindReviewBundle`
- **THEN** оба возвращенных значения `BlindReviewBundle` имеют точно такой же 64-символьный hex `BundleSHA256`

### Requirement: Подтвержденные критические и высокие замечания остаются блокирующими

`ApplyFixGuidedVerificationFilter` MUST помечать замечания уровня `critical` и `high` как `verified` и учитывать их в `BlockingCount` и `VerifiedCount`, когда `Verified` равно `true`, а `CounterfactualTest` непуст.

#### Scenario: Подтвержденное критическое замечание с контрфактическим тестом остается блокирующим
- **GIVEN** запись `ReviewFinding` от `Blind Hunter` с `Severity: "critical"`, `Verified: true` и непустым `CounterfactualTest`
- **WHEN** вызывается `ApplyFixGuidedVerificationFilter`
- **THEN** возвращенное замечание имеет `VerificationStatus`, равный `"verified"`, `BlockingCount` равен `1`, `VerifiedCount` равен `1`, а `DowngradedCount` равен `0`

#### Scenario: Подтвержденное высокое замечание с контрфактическим тестом остается блокирующим
- **GIVEN** запись `ReviewFinding` от `Edge Case Hunter` с `Severity: "high"`, `Verified: true` и непустым `CounterfactualTest`
- **WHEN** вызывается `ApplyFixGuidedVerificationFilter`
- **THEN** возвращенное замечание имеет `VerificationStatus`, равный `"verified"`, `BlockingCount` равен `1`, `VerifiedCount` равен `1`, а `DowngradedCount` равен `0`

### Requirement: Неподтвержденные критические и высокие замечания понижаются до рекомендательных

`ApplyFixGuidedVerificationFilter` MUST понижать замечания уровня `critical` и `high` до `unverified_advisory` и увеличивать `DowngradedCount` без увеличения `BlockingCount` всякий раз, когда `Verified` равно `false` либо `CounterfactualTest` пуст или состоит только из пробелов.

#### Scenario: Неподтвержденное критическое замечание понижается
- **GIVEN** запись `ReviewFinding` с `Severity: "critical"`, `Verified: false` и непустым `CounterfactualTest`
- **WHEN** вызывается `ApplyFixGuidedVerificationFilter`
- **THEN** возвращенное замечание имеет `VerificationStatus`, равный `"unverified_advisory"`, `BlockingCount` равен `0`, `VerifiedCount` равен `0`, а `DowngradedCount` равен `1`

#### Scenario: Высокое замечание без контрфактического теста понижается, даже если Verified равно true
- **GIVEN** запись `ReviewFinding` с `Severity: "high"`, `Verified: true` и пустым или состоящим только из пробелов `CounterfactualTest`
- **WHEN** вызывается `ApplyFixGuidedVerificationFilter`
- **THEN** возвращенное замечание имеет `VerificationStatus`, равный `"unverified_advisory"`, `BlockingCount` равен `0`, `VerifiedCount` равен `0`, а `DowngradedCount` равен `1`

### Requirement: Замечания уровня medium и low проходят без требования верификации

`ApplyFixGuidedVerificationFilter` MUST помечать замечания уровня `medium` и `low` как `not_required` и MUST NOT учитывать их как блокирующие, подтвержденные или пониженные.

#### Scenario: Замечания medium и low получают статус not_required
- **GIVEN** записи `ReviewFinding` с `Severity: "medium"` и `Severity: "low"`
- **WHEN** вызывается `ApplyFixGuidedVerificationFilter`
- **THEN** оба возвращенных замечания имеют `VerificationStatus`, равный `"not_required"`, а `BlockingCount`, `VerifiedCount` и `DowngradedCount` равны `0`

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

### Requirement: Защита от обхода пути (path traversal) в имени изменения
`internal/openspec/openspec.go` MUST предоставлять общую вспомогательную функцию `validateChangeName(name string) error`, отклоняющую пустые или состоящие только из пробелов имена, `"archive"`, `"."`, `".."`, имена с `/` или `\`, а также имена с управляющими ASCII-символами (`< 0x20` или `0x7f`). Функции `ValidateChange`, `ArchiveChange` и `ChangeSpecBundle` MUST вызывать `validateChangeName` до построения путей файловой системы и до любых операций чтения или переименования.

#### Scenario: Имена с обходом пути и зарезервированные имена изменений отклоняются
- **GIVEN** корень репозитория с валидными файлами в `openspec/changes/` и `openspec/specs/`
- **WHEN** `ValidateChange`, `ArchiveChange` или `ChangeSpecBundle` вызываются с `changeName`, равным `"../specs"`, `"archive"`, `"."`, `".."`, `"nested/change"` или `"win\\change"`
- **THEN** `ValidateChange` возвращает ошибку валидации, отклоняющую некорректное имя изменения без чтения за пределами `openspec/changes/`
- **AND** `ArchiveChange` возвращает ошибку без изменения или переименования каталогов
- **AND** `ChangeSpecBundle` возвращает `("", "", false)`

#### Scenario: Управляющие символы и пустые имена изменений отклоняются
- **GIVEN** корень репозитория
- **WHEN** `ValidateChange`, `ArchiveChange` или `ChangeSpecBundle` вызываются с `changeName`, равным `""`, `"   "`, `"bad\x00name"`, `"bad\nname"` или `"bad\x7fname"`
- **THEN** `validateChangeName` возвращает ошибку, и все три точки входа завершаются в режиме fail-closed без обращения к файловой системе

#### Scenario: Валидные имена изменений в kebab-case принимаются
- **GIVEN** валидный каталог изменения OpenSpec `openspec/changes/feat-valid-1`
- **WHEN** `ValidateChange` и `ChangeSpecBundle` вызываются с `changeName = "feat-valid-1"`
- **THEN** `validateChangeName` возвращает `nil`, и выполняются стандартная валидация и сборка бандла спецификации

### Requirement: Общее мемоизированное сопоставление glob-шаблонов для Project Scope и CtxIgnore
Функция `matchGlob` в `internal/openspec/ctxignore.go` MUST мемоизировать рекурсию по сегментам `(patIdx, tgtIdx)` с помощью DP-кэша `[2]int`, чтобы шаблоны с несколькими сегментами `**` выполнялись за полиномиальное время без экспоненциального перебора. Функция `matchGlobPath` в `internal/openspec/project_scope.go` MUST делегировать сопоставление glob-шаблонов в общую мемоизированную функцию `matchGlob`, чтобы `archive_paths` и `ignore_paths` точно сопоставляли рекурсивные маски (например, `docs/**/*.md`, `**/*.bak` и шаблоны с несколькими `**`), сохраняя сопоставление по префиксу каталога для правил без масок.

#### Scenario: Область проекта точно сопоставляет рекурсивные wildcard-шаблоны
- **GIVEN** структура OpenSpec `Config` с `ArchivePaths: ["docs/**/*.md", "a/**/b/**/*.txt"]` и `IgnorePaths: ["**/*.bak", "tmp/"]`
- **WHEN** `IsArchivedOrIgnoredPath` проверяет `"docs/guide/intro.md"`, `"docs/readme.md"`, `"a/x/y/b/z/notes.txt"`, `"nested/dir/cache.bak"`, `"tmp/file.go"` и `"docs/guide/intro.txt"`
- **THEN** для первых пяти путей возвращается `true`
- **AND** для `"docs/guide/intro.txt"` возвращается `false`

#### Scenario: Шаблоны с множеством двойных звездочек выполняются за полиномиальное время без зависания
- **GIVEN** шаблон со множеством подряд идущих сегментов `**`, например `"**/**/**/**/**/**/**/**/nonexistent.md"`, и глубокий несовпадающий путь из 30 сегментов
- **WHEN** `matchGlob` и `IsArchivedOrIgnoredPath` сопоставляют шаблон с путем
- **THEN** обе функции детерминированно возвращают `false` за полиномиальное время без зависания

### Requirement: Единообразная обработка CommonMark-блоков кода во всех сканерах Markdown OpenSpec
Функции `GenerateTaskRegistryFromSpecs` (`internal/openspec/tasks_registry.go`), `countRequirementsAndScenarios` (`internal/openspec/spec_audit.go`) и `ParseSpecInvariants` (`internal/openspec/invariant_spec.go`) MUST переиспользовать совместимые с CommonMark хелперы `parseFenceOpen` и `isFenceClose` из `internal/openspec/openspec.go`, чтобы заголовки внутри блоков кода -- включая обратные кавычки, тильды (`~~~`) и вложенные 3-кавычковые блоки внутри 4-кавычковых -- игнорировались единообразно, а однострочные инлайн-фрагменты в обратных кавычках не открывали блок кода.

#### Scenario: Реестр задач игнорирует сценарии внутри блоков кода и вложенных блоков
- **GIVEN** спецификация изменения `specs/openspec-governance/spec.md`, содержащая один реальный `#### Scenario: Real scenario` и фиктивные строки `#### Scenario: Fake scenario` внутри 3-кавычкового блока и внутри 4-кавычкового блока с вложенными 3-кавычковыми маркерами
- **WHEN** `GenerateTaskRegistryFromSpecs` формирует `tasks.json`
- **THEN** результирующий список `TaskRegistry.Scenarios` содержит только `"Real scenario"` и исключает все фиктивные сценарии из блоков кода

#### Scenario: Аудит спецификаций игнорирует требования и сценарии внутри вложенных 4-кавычковых блоков кода
- **GIVEN** спецификация возможности с 1 реальным требованием, 1 реальным сценарием и примером в 4-кавычковом блоке с вложенными 3-кавычковыми маркерами и фиктивными строками `### Requirement:` и `#### Scenario:`
- **WHEN** `AuditSpecs` сканирует репозиторий
- **THEN** запись возможности содержит `Requirements == 1` и `Scenarios == 1`

#### Scenario: Парсер инвариантов игнорирует инварианты внутри вложенных 4-кавычковых блоков кода
- **GIVEN** документ OpenSpec Markdown с 1 реальным `#### Invariant: Real invariant` и фиктивным `#### Invariant: Fenced invariant` внутри 4-кавычкового блока с вложенными 3-кавычковыми маркерами
- **WHEN** `ParseSpecInvariants` разбирает Markdown
- **THEN** возвращается ровно 1 инвариант с названием `"Real invariant"`, а фиктивный инвариант внутри блока кода игнорируется

### Requirement: Настраиваемый язык спецификаций в openspec/config.yaml
Конфигурация `openspec/config.yaml` SHALL поддерживать необязательное поле `language` со значениями `ru` или `en` (без учета регистра и пробелов). При отсутствии поля `language` система MUST сохранять обратную совместимость с эффективным языком `en`, а при указании неподдерживаемого значения валидатор MUST возвращать ошибку валидации с указанием `openspec/config.yaml`.

#### Scenario: Загрузка и нормализация поддерживаемого языка
- **GIVEN** в репозитории присутствует `openspec/config.yaml` с полем `language: RU`
- **WHEN** вызывается `openspec.LoadConfig`
- **THEN** поле `Config.Language` нормализуется к `"ru"`, а `EffectiveLanguage()` возвращает `"ru"`

#### Scenario: Отсутствующее поле language сохраняет обратную совместимость
- **GIVEN** в репозитории присутствует `openspec/config.yaml` без поля `language`
- **WHEN** вызываются `openspec.LoadConfig` и `openspec.ValidateAllActive`
- **THEN** валидация конфигурации проходит без ошибок, а `EffectiveLanguage()` возвращает `"en"`

#### Scenario: Неподдерживаемый язык отклоняется валидатором
- **GIVEN** в `openspec/config.yaml` указано `language: de`
- **WHEN** выполняется `openspec.ValidateAllActive` или `openspec.ValidateChange`
- **THEN** возвращается ошибка валидации для `openspec/config.yaml` с перечислением поддерживаемых значений `ru` и `en`

### Requirement: Валидация соответствия языка текста спецификаций
Если в `openspec/config.yaml` явно задан `language` (`ru` или `en`), валидатор OpenSpec SHALL проверять соответствие языка прозы спецификаций настроенному значению в активных дельта-спецификациях (`ValidateChange`) и в базовых спецификациях `openspec/specs/*/spec.md` (`ValidateAllActive`). При анализе языка валидатор MUST игнорировать блоки кода, инлайн-идентификаторы в обратных кавычках, URL, аббревиатуры в верхнем регистре и обязательные структурные маркеры OpenSpec (`ADDED`, `MODIFIED`, `REMOVED`, `Requirements`, `Requirement`, `Scenario`, глаголы RFC 2119 и `GIVEN`/`WHEN`/`THEN`/`AND`).

#### Scenario: Русскоязычная спецификация с техническими терминами проходит проверку при language=ru
- **GIVEN** в `openspec/config.yaml` задано `language: ru`
- **WHEN** валидируется спецификация на русском языке с глаголами `SHALL`/`MUST`, условиями `GIVEN`/`WHEN`/`THEN` и идентификаторами в обратных кавычках
- **THEN** `ValidateSpecLanguage` не возвращает ошибок

#### Scenario: Англоязычная спецификация отклоняется при language=ru
- **GIVEN** в `openspec/config.yaml` задано `language: ru`
- **WHEN** валидируется спецификация, текст требований и сценариев которой написан на английском языке
- **THEN** `ValidateChange` и `ValidateAllActive` возвращают ошибку несоответствия языка для этого файла спецификации

#### Scenario: Русскоязычная спецификация отклоняется при language=en
- **GIVEN** в `openspec/config.yaml` задано `language: en`
- **WHEN** валидируется спецификация, текст требований и сценариев которой написан на русском языке
- **THEN** `ValidateChange` и `ValidateAllActive` возвращают ошибку несоответствия языка для этого файла спецификации

### Requirement: Безопасное обновление языка в openspec/config.yaml
Функция `openspec.SetConfigLanguage` SHALL валидировать переданный код языка (`ru` или `en`) и обновлять или добавлять поле `language:` в `openspec/config.yaml`, сохраняя существующие секции `schema`, `base_branch`, `canonical_capabilities`, `context`, `rules` и комментарии.

#### Scenario: Переключение языка в существующем openspec/config.yaml сохраняет все остальные секции
- **GIVEN** в `openspec/config.yaml` определены `schema`, `canonical_capabilities`, `context` и `rules` без поля `language`
- **WHEN** вызывается `openspec.SetConfigLanguage(repoRoot, "ru")`
- **THEN** в файл записывается `language: ru`, а все существующие секции и комментарии остаются нетронутыми

### Requirement: Локализованный каркас изменений OpenSpec и распознавание плейсхолдеров
Генератор каркаса изменений (`ScaffoldOpenSpecChange` / `ScaffoldOpenSpecChangeWithLang`) SHALL формировать `proposal.md`, `design.md`, `tasks.md` и `specs/<cap>/spec.md` на языке `ru` или `en` в соответствии с явным параметром или полем `language` в `openspec/config.yaml`, сохраняя обязательные структурные маркеры OpenSpec. Функция `openspec.IsScaffoldSpecPlaceholder` MUST распознавать нетронутые шаблоны-заглушки на обоих языках (`ru` и `en`).

#### Scenario: Создание каркаса изменения при language=ru
- **GIVEN** в `openspec/config.yaml` установлено `language: ru`
- **WHEN** вызывается `ScaffoldOpenSpecChange` для нового изменения
- **THEN** созданные `proposal.md`, `design.md`, `tasks.md` и `specs/<cap>/spec.md` содержат русскоязычный шаблон, проходят `ValidateChange` без ошибок и распознаются функцией `IsScaffoldSpecPlaceholder`

#### Scenario: Создание каркаса изменения при language=en
- **GIVEN** в `openspec/config.yaml` установлено `language: en` или поле `language` отсутствует
- **WHEN** вызывается `ScaffoldOpenSpecChange` для нового изменения
- **THEN** созданные файлы содержат англоязычный шаблон, проходят `ValidateChange` без ошибок и распознаются функцией `IsScaffoldSpecPlaceholder`

### Requirement: Единый русский язык базовых спецификаций репозитория sdd-harness
В репозитории `sdd-harness` файл `openspec/config.yaml` SHALL задавать `language: ru`, а все базовые спецификации в `openspec/specs/*/spec.md` (включая недавно добавленные требования в `openviking-and-context-pack` и `ctx-cli-and-home`) MUST быть переведены на русский язык без потери требований и сценариев и проходить `ctx agent spec validate --dir .`.

#### Scenario: Полная валидация переведенных базовых спецификаций без остаточных англоязычных блоков
- **GIVEN** в `openspec/config.yaml` установлено `language: ru` и все 53 файла `openspec/specs/*/spec.md` переведены на русский язык без исключений
- **WHEN** выполняется `ctx agent spec validate --dir .`
- **THEN** команда завершается с кодом 0 и выводит `openspec validation OK`
