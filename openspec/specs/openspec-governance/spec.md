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
