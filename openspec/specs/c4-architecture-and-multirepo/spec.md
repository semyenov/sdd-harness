# Capability: c4-architecture-and-multirepo

Декларативная исполняемая C4-архитектура репозиториев (`openspec/architecture.yaml`) объединяет описание системного контекста C1, контейнеров и контрактов C2, границ пакетов C3, автоматических фитнес-функций, мульти-репозиторного реестра зависимостей с контролем дрифта и интерактивного портала `/architecture`. Спецификация определяет единый контракт между CLI (`ctx agent arch`, `ctx repo`), локальным демоном, REST API `ctx-serve` и SSR-диаграммами.

## Requirements

### Requirement: Декларативный C4-манифест openspec/architecture.yaml и детерминированные сводки L0/L1
Каждый репозиторий с включенной C4-архитектурой SHALL описывать свою структуру в файле `openspec/architecture.yaml` (`schema_version: v1`), содержащем каноническую идентичность (`repo_id`, `display_name`, `kind` из допустимого множества `service`/`library`/`schemas`/`web`/`dag`/`infra`/`docs`/`platform`/`cli`, `stack` из `go`/`jvm`/`ts`/`python`/`infra`/`docs`, `default_branch`, нормализованные `remote_urls`), системный контекст C1 (`c1.system`, `external_actors`, `external_systems`), контейнеры C2 (`containers[]` с `id`, `kind`, `stack`, `description`, `maintainers`, `exposes[]`, `depends_on[]`), компоненты C3 (`components[]` с `id`, `description`, `packages[]` с поддержкой шаблонов `/...`, `allowed_imports[]`, `stdlib_only`) и корневые `exposes[]`/`depends_on[]`. Функции `ParseArchitecture` и `ValidateArchitecture` MUST нормализовать `repo_id`, `kind`, `stack` и `remote_urls` (приводя SSH/HTTPS/SCP URL к виду `org/repo`), отклонять неподдерживаемые `schema_version`/`kind`/`stack`, пустые `packages`, а также дубликаты `container.id`, `component.id` и `(provider_repo_id, contract_slug)`. Функция `CanonicalArchitectureSHA256` MUST вычислять детерминированный SHA-256 от отсортированного JSON-представления манифеста, а `RenderC4L0Summary` и `RenderC4L1Overview` SHALL формировать детерминированные компактные текстовые сводки (L0 для C1/C2 и брифинга, L1 с контрактами и C3-границами).

#### Scenario: Валидный C4-манифест нормализуется, дает детерминированный SHA-256 и сводки L0/L1
- **GIVEN** файл `openspec/architecture.yaml` с `schema_version: v1`, `repo_id`, `remote_urls` в форматах SSH и HTTPS, описанием `c1`, `containers` и `components`
- **WHEN** система выполняет `ParseArchitecture`, `CanonicalArchitectureSHA256`, `RenderC4L0Summary` и `RenderC4L1Overview`
- **THEN** `remote_urls` нормализуются к дедуплицированному виду `org/repo`, SHA-256 остается идентичным при перестановке порядка контейнеров или компонентов, а сводки L0 и L1 содержат отсортированные C1/C2 и C3 сведения.

#### Scenario: Некорректный C4-манифест с дубликатом компонента или неизвестным стеком отклоняется
- **GIVEN** YAML-манифест с двумя компонентами C3 с одинаковым `id` или неподдерживаемым значением `stack`
- **WHEN** система вызывает `ParseArchitecture`
- **THEN** валидатор возвращает структурированную ошибку и не допускает манифест к проверке C3 и синхронизации.

### Requirement: Инициализация манифеста и исполняемые C3 фитнес-функции границ пакетов
Команда `ctx agent arch init` SHALL генерировать стартовый `openspec/architecture.yaml` на основе структуры репозитория (с поддержкой `--dir`, `--json` и запретом перезаписи существующего файла без `--force`). Команда `ctx agent arch check` (с флагами `--dir` и `--json`) MUST запускать `openspec.CheckArchitecture` и раздельно сообщать статус валидности манифеста (`manifest_valid`, `architecture_sha256`) и результат проверки границ C3 (`c3_status`: `passed`, `failed`, `skipped_non_go`, `missing`). Для репозиториев со `stack: go` проверка MUST анализировать все пакеты через `go list -json ./...` и фиксировать нарушения правил: `uncovered_package` (пакет не покрыт ни одним C3-компонентом), `overlapping_component` (пакет попадает более чем в один компонент), `forbidden_import` (прямой импорт пакета другого компонента, не указанного в `allowed_imports`) и `stdlib_only` (транзитивная зависимость компонента с `stdlib_only: true` от не-стандартного пакета вне разрешенных импортов, проверяемая через `go list -deps -json`). Для не-Go репозиториев проверка MUST валидировать манифест и завершаться со статусом `skipped_non_go`.

#### Scenario: C3 фитнес-функция выявляет запрещенный импорт и нарушение stdlib_only в Go-репозитории
- **GIVEN** Go-репозиторий с `openspec/architecture.yaml`, где компонент `hookwire` помечен `stdlib_only: true`, а компонент `store` не имеет права импортировать `api`
- **WHEN** в коде появляется импорт из `api` в пакете `store` или внешняя зависимость в `hookwire`, и запускается `ctx agent arch check --json`
- **THEN** команда завершается с ненулевым кодом выхода, `manifest_valid` равно `true`, `c3_status` равно `failed`, а массив `violations` содержит записи с правилами `forbidden_import` и `stdlib_only`.

#### Scenario: Не-Go репозиторий проходит проверку манифеста без ложного отказа C3
- **GIVEN** репозиторий с валидным `openspec/architecture.yaml` со `stack: python`
- **WHEN** разработчик запускает `ctx agent arch check --json`
- **THEN** команда завершается успешно (код выхода `0`), возвращая `manifest_valid: true` и `c3_status: "skipped_non_go"`.

### Requirement: Принудительные C3-гейты в ctx check, финализации и stop-gate демона
При наличии файла `openspec/architecture.yaml` в корне репозитория или worktree проверка `openspec.CheckArchitecture` MUST автоматически исполняться как обязательный архитектурный гейт в `ctx check` (шаг `arch-c3`), при финализации изменения (`checkFinishArchitectureGate` в `ctx finish`) и в stop-gate локального демона `ctx daemon` (`runArchFitnessCheck`, шаг `arch_fitness`). При невалидном манифесте или статусе `c3_status == failed` соответствующий гейт MUST блокировать завершение с отчетом по нарушенным правилам, тогда как отсутствие `openspec/architecture.yaml` SHALL пропускать гейт без ошибки для репозиториев без C4-манифеста. В ограниченном окружении демона без бинарника `go` в `PATH` одиночная ошибка `go_list_error` SHOULD не вызывать бесконечную блокировку stop-gate.

#### Scenario: Нарушение границ C3 блокирует ctx check и stop-gate демона
- **GIVEN** Go-worktree с `openspec/architecture.yaml`, содержащий новый пакет, не описанный ни в одном C3-компоненте
- **WHEN** запускается `ctx check` или срабатывает stop-gate локального демона `ctx daemon`
- **THEN** проверка фиксирует нарушение `uncovered_package` и переводит результат гейта (`arch-c3` / `arch_fitness`) в `passed: false`, блокируя завершение до актуализации манифеста или кода.

### Requirement: Мульти-репозиторный реестр, синхронизация CLI и API графа зависимостей
CLI-команды `ctx repo sync`, `ctx repo list` и `ctx repo graph` (с поддержкой `--json` и `--mermaid`) совместно с Huma v2 API (`POST /api/v1/repos/register`, `GET /api/v1/repos`, `GET /api/v1/architecture/graph`) MUST обеспечивать централизованный учет репозиториев и их контрактных связей. Эндпоинт `POST /api/v1/repos/register` MUST отклонять роль `viewer` статусом `403`, проверять текстовые поля сканером секретов, сохранять снимок `RepositoryRecord` (включая `architecture_json` и `architecture_sha256`), при отсутствии поставщика автоматически создавать placeholder-запись для сохранения целостности внешних ключей и атомарно заменять список зависимостей потребителя (`ReplaceRepoDependencies`). Эндпоинты `GET /api/v1/repos` и `GET /api/v1/architecture/graph` MUST требовать аутентификацию (`401` без валидных учетных данных) и возвращать узлы, отсортированные ребра зависимостей, счетчики дрифта (`drifted_count`) и детерминированный Mermaid-код `flowchart LR`.

#### Scenario: Регистрация репозитория через ctx repo sync и запрет для роли viewer
- **GIVEN** запущенный `ctx-serve`, репозиторий с `openspec/architecture.yaml` и два актора с ролями `member` и `viewer`
- **WHEN** `member` выполняет `ctx repo sync` (вызывая `POST /api/v1/repos/register`), а `viewer` отправляет `POST /api/v1/repos/register`
- **THEN** запрос `member` сохраняет репозиторий и его зависимости (создавая при необходимости placeholder поставщика) и возвращает статус `200`, а запрос `viewer` отклоняется со статусом `403 Forbidden`.

#### Scenario: Получение объединенного графа и Mermaid-диаграммы через GET /api/v1/architecture/graph
- **GIVEN** два зарегистрированных репозитория, связанных зависимостью по контракту `payments-api` с флагом `drifted: true`
- **WHEN** авторизованный клиент вызывает `GET /api/v1/architecture/graph` или `ctx repo graph --mermaid`
- **THEN** ответ содержит оба узла в `nodes`, ребро в `edges`, `drifted_count: 1` и Mermaid-диаграмму `flowchart LR` с пунктирной связью `DRIFT: payments-api`.

### Requirement: Пининг контрактов по SHA-256, детекция CONTRACT DRIFT и анализ Blast Radius
Каждая зависимость в `RepoDependency` SHALL хранить пару `(provider_repo_id, contract_slug)` и опциональный `pinned_sha256`. При регистрации потребителя (`POST /api/v1/repos/register`) и при обновлении утвержденной ревизии контракта поставщика (`MarkContractDrift` в хранилище и воркере синхронизации) система MUST сравнивать `pinned_sha256` с `approved_sha256` контракта поставщика и помечать несовпадающие ребра флагом `drifted = true`. При создании чекпоинта OpenSpec (`ctx agent checkpoint create`), если имя изменения или любая delta-спецификация `specs/<cap>/spec.md` совпадает с публичным контрактом из `exposes` текущего `openspec/architecture.yaml`, клиент MUST запрашивать `GET /api/v1/architecture/graph` и добавлять в тело чекпоинта секцию `## Blast Radius (C2)` с отсортированным списком зависимых репозиториев-потребителей, их `pinned_sha256` и меткой `[DRIFT]`.

#### Scenario: Изменение утвержденного контракта поставщика помечает зависимость потребителя как drifted
- **GIVEN** репозиторий-потребитель `acme/checkout-web`, закрепивший контракт `payments-contract` поставщика `acme/payments-core` на `pinned_sha256 = "sha-v1"`
- **WHEN** у поставщика утверждается новая ревизия контракта с `approved_sha256 = "sha-v2"` и вызывается `MarkContractDrift`
- **THEN** зависимость `acme/checkout-web -> acme/payments-core (payments-contract)` переходит в состояние `drifted = true` и учитывается в `drifted_count`.

#### Scenario: Чекпоинт по изменению публичного контракта автоматически включает секцию Blast Radius (C2)
- **GIVEN** репозиторий поставщика с `exposes: [{slug: payments-contract}]`, зарегистрированный зависимый потребитель `acme/checkout-web` в `GET /api/v1/architecture/graph` и активное изменение, содержащее `specs/payments-contract/spec.md`
- **WHEN** агент формирует чекпоинт для этого изменения
- **THEN** сформированный Markdown-документ чекпоинта содержит раздел `## Blast Radius (C2)` со ссылкой на затронутый контракт `payments-contract` и потребителя `acme/checkout-web` с его `pinned_sha256`.

### Requirement: Интерактивный SSR-портал /architecture с SVG-диаграммами, фильтрами и экспортом Mermaid
Веб-страница `GET /architecture` MUST требовать аутентификации (отдавая `#login-form` неавторизованным запросам), возвращать строгий `Content-Security-Policy` и `Cache-Control: no-store`, не содержать inline-атрибутов `style=""` и поддерживать HTMX-фильтрацию внутри `#architecture-region` по стеку (`?stack=`), наличию дрифта (`?drifted=1`), фокусному репозиторию (`?repo=`) и виду диаграммы (`?view=c2|c3|landscape`). Серверный рендерер `renderArchitectureSVG` MUST генерировать три интерактивные SVG-диаграммы: `C1/C2` (акторы, границы системы, контейнеры с переносом длинных описаний в `<tspan>` до 2 строк с многоточием и сдвигом нижележащих бейджей контрактов, кликабельные контейнеры на `#c3-components` и кликабельные бейджи контрактов на `/specs/{slug}`), `C3` (топологический DAG компонентов слева направо от входного слоя к leaf-модулям с метками `stdlib`) и `landscape` (граф сервисов с кликабельными узлами `/architecture?view=c2&repo=...` и ребрами `/specs/{slug}`, выделяя дрифт классами `is-drift` и `tg-svg-edge-drift` и подписью `DRIFT:`). Все пользовательские тексты и URL в SVG и HTML MUST строго экранироваться (`html.EscapeString`, `url.PathEscape`, `url.QueryEscape`), а страница SHALL включать карточки репозиториев `.tg-arch-card.tg-ucard` и сворачиваемый блок экспорта Mermaid с кнопкой копирования (`data-copy-text`).

#### Scenario: Портал /architecture рендерит C1/C2 с переносом описаний, C3 DAG, landscape и экспорт Mermaid
- **GIVEN** зарегистрированный репозиторий с полным C1/C2/C3 манифестом и длинным описанием контейнера (>60 символов), а также зависимый потребитель с устаревшим контрактом
- **WHEN** авторизованный пользователь открывает `/architecture?view=c2`, `/architecture?view=c3` и `/architecture?view=landscape`
- **THEN** вид `c2` рендерит `<svg class="tg-arch-svg">` с двумя `<tspan>` для длинного описания, кликабельными ссылками `#c3-components` и `/specs/{slug}` и секцией `id="c3-components"`; вид `c3` строит слои компонентов с бейджами `stdlib`; вид `landscape` выделяет дрифт классом `tg-svg-edge-drift` и текстом `DRIFT:`; страница включает блок `Экспорт диаграммы (Mermaid)` с кнопкой `data-copy-text` и не содержит `style=""`.

#### Scenario: XSS-полезная нагрузка в метаданных репозитория безопасно экранируется в SVG и HTML
- **GIVEN** зарегистрированный репозиторий с `display_name`, содержащим `<script>alert(1)</script>`
- **WHEN** авторизованный пользователь открывает `/architecture?view=landscape`
- **THEN** ответ содержит экранированный текст `&lt;script&gt;alert(1)&lt;/script&gt;`, не содержит неэкранированного `<script>alert(1)</script>` и отдает строгий заголовок `Content-Security-Policy`.
