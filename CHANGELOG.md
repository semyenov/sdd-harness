# Changelog

Все значимые изменения проекта CTX (`sdd-harness`) фиксируются в этом файле.

Формат основан на [Keep a Changelog](https://keepachangelog.com/ru/1.1.0/), а версионирование следует [Semantic Versioning](https://semver.org/lang/ru/).

## [0.5.0] - 2026-12-11

Релиз объединяет сквозную связность архитектуры C1-C4, спецификаций, задач и единых канонических URL (`sdd-101` и Волны 1-4), комплексное усиление безопасности API/MCP/хуков, надежность PostgreSQL 17 и синхронизации (включая Confluence DC и River), а также обновления CLI, локального демона, Docker и документации.

### Security

- **API и источники (`/api/v1/sources`):** санитизация PAT и секретных параметров конфигурации при чтении и сериализации источников; редакция PII в заголовках коннекторов до записи в хранилище и очередь предложений.
- **RBAC и изоляция управления:** обязательные проверки ролей для регистрации репозиториев (`/api/v1/repos/register`) и утверждения архитектурных решений (`/api/v1/adrs/{id}/approve`); строгий аудит и проверка существования объектов без existence oracle.
- **MCP и OpenViking:** передача `WithActorIdentity` на границе `/mcp` -> OpenViking и жесткая изоляция скоупа `project_id`/`repo_id` для ADR и контекстного поиска.
- **Канал поставки (`/install.sh` и `/downloads`):** allowlist допустимых `Host`-заголовков при генерации `/install.sh`, поддержка Windows `.exe`-артефактов и fail-closed верификация контрольных сумм.
- **Локальный harness и политика (`ctx hook` / `ctx daemon`):** защита от symlink escape за пределы worktree (`EvalSymlinks` и проверка корня), детерминированный quote-aware fail-closed shell allowlist в фазах `spec`/`review`, санитизация вывода аудита Stop-gate и OOM-лимиты на чтение/обработку буферов.
- **Обновление зависимостей и линтеры безопасности:** устранены все уязвимости вызываемого кода по `govulncheck ./...` и предсуществующие lint-замечания (`errorlint`, `perfsprint`, криптостойкий `crypto/rand` джиттер в Confluence DC без `gosec G404`).

### Added

- **Единые канонические URL (`sdd-101` + Волна 1):**
  - Фундамент нулевых коллизий в `internal/contracts` (реестры зарезервированных сегментов L1/L2, строгая валидация slug, единый построитель канонических URL, предмиграционный `AuditURLCollisions`).
  - Канонические маршруты проекта и репозитория: `/<project>/tasks/<key>`, `/<project>/architecture`, `/<project>/<repo>/architecture`, `/<project>/<repo>/specs/<slug>` и просмотр ревизии `/<project>/<repo>/specs/<slug>/revisions/<rev>` с таблицей неизменяемых снимков `spec_revisions`, уникальностью `(project_id, repo_slug)` и регистронезависимым `(project_key, ticket_key)`.
  - Прямая навигация C2 -> C3 -> Specs -> Consumers на `/architecture` и странице спецификации, автоматическое определение `spec_kind="contract"` по `exposes[]` при регистрации репозитория и явная пометка "принадлежность не объявлена" для общих библиотек.
- **Трассируемость задач, спецификаций и сценариев (`SDD-99`, Волна 2):**
  - Миграция PostgreSQL 17 для таблицы `task_spec_links` и колонки `admissions.task_id`, сервис `TaskTraceabilityService` и Huma v2 REST-эндпоинты (`/api/v1/tasks/{id}/spec-links`, `/scenario-evidence`, `/traceability`, `/api/v1/specs/{slug}/traceability`).
  - Непереносимость проверок сценариев между ревизиями спецификации (автоматический статус `stale` при смене `spec_revision`/`spec_sha256`), атомарная привязка/создание `draft`-спеки при создании задачи и явный флаг `missing_spec_link` для legacy-задач без авто-привязки.
- **Pure-Go C1-C4 трассировщик кода и происхождение связей (`SDD-100`, Волна 3):**
  - Детерминированный pure-Go трассировщик (`internal/openspec/c4_trace.go`) на базе `go/parser` + `go/ast` + нативного `git` (`os/exec`), разделяющий 4 типа оснований ребер (`EdgeEvidenceKind`: `manifest_declaration`, `allowed_import`, `code_symbol`, `di_wiring`) и выполняющий обратное разрешение `ReverseResolveC4` из `file[:line]` или символа к C3/C2/C1 и `specs[]`.
  - Манифест-ориентированная проверка дрейфа `DetectSpecDriftWithManifest` и read-only API `GET /api/v1/architecture/trace`, `GET /api/v1/architecture/reverse` и HTMX-фрагмент `/api/v1/architecture/trace/fragment`.
- **ADR-линковка, завершение и преемственность задач (Волна 4):**
  - Первоклассная сущность ADR (`/adrs`, `/adrs/{id}`, `internal/adrparser`, MCP `sdd_list_adrs`/`sdd_get_adr`) и сквозная линковка ADR с архитектурой и задачами.
  - Протокол 3 фактов завершения (`0e838558`) и структурированная сводка продолжения (`adea3ba4`) для бесшовной передачи и возобновления задач между сессиями.
- **Модернизированный портал GitHub Pages (`scripts/gen_pages.go`):**
  - Автоматическая генерация страниц `docs/ROADMAP.md` и `docs/adr/ADR-*.md`, бейджи YAML frontmatter, рендеринг GitHub Alerts, правое оглавление (TOC), поиск `Cmd+K` (`search-index.json`), кнопки копирования кода, мобильное меню и переключатель темы.

### Changed

- **PostgreSQL 17 и надежность синхронизации:**
  - Атомарная запись `abstract_l0`/`overview_l1` в транзакции, жизненный цикл `pending_delete` + `exposure='active'`, отзыв материалов по `.ctxignore`, мульти-репозиторный `CreateRecoverySnapshot` и единый PG `LISTEN/NOTIFY` Fan-Out Broker.
  - Структурированные классы ошибок в River-воркерах и реконсиляторе OpenViking (`ReconcileAuthoritativeProjections`), дедупликация задач через River `UniqueOpts`, а также пагинация, retry/backoff и общий `PublishPendingIntents` в коннекторе Confluence DC.
- **Web UI v2 и контекст:**
  - Полный переход на pure-Go `templ` SSR (удален legacy `html/template`), двухуровневый переключатель Project -> Repository в сайдбаре, верхний переключатель документов `[data-doc-tabs]` на многодокументных `/pages/{id}` и слоистая сборка `ContextPack` (`L0-L3`, `ExpandL1Neighbors`, gating `team_decision` на пустом запросе).
- **CLI, Harness и Docker:**
  - Обновление встроенного навыка `ctx` (`embed_skills.go` с `references/*.md`), валидация `canonical_capabilities` при `ctx agent start`, fail-fast обработка ошибок смены фазы и синхронизации задачи в `StartFeature`, параллельные проверки и пропуск предупреждения `mtime` в consumer-репозиториях для `ctx doctor`.
  - Параметризация `ALPINE_IMAGE` и исправления монтирования репозиториев и `core.quotepath` в `deploy/docker/`.

### Fixed

- **Гонки и стабильность хранилища/демона:** устранена гонка `RunMigrations`, защищен `AcceptTaskHandoff` (обновление `agent_sessions` + проверка ACL), синхронизированы `AuditSpool`, клонирование `*SessionBinding` в `SessionsSnapshot` и монотонные метки времени lease, введен одноэкземплярный `flock` на сокете `ctx daemon`.
- **Фронтенд и навигация:** устранены detached-слушатели `mainEl` и `document.body` при переходах `hx-boost`, убран N+1 в графе зависимостей `/architecture`, выровнены проверки GitHub Pages в `cmd/ctx-serve/github_installer_test.go` и `Makefile` / CI (`-tags pagesgen ./scripts`).
- **Качество кода и сборка:** исправлены проверки `go1.26` `modernize`, `errorlint`, `perfsprint` и `gosec G404` для 100% зеленого `make check`.

## [0.4.0] - 2026-12-10

- Однокомандный brownfield onboarding (`ctx init`, `ctx agent discover --generate-drafts`), мультиязычный C4/C3-анализ через pure-Go `gotreesitter`, резервное копирование PostgreSQL 17, локальные коннекторы Exchange OWA и A-Chat Express, keyboard-first `/inbox`, граф волн, дерево делегирования и строгий набор Go 1.26 линтеров в CI.
