# Delta Spec: c4-architecture-and-multirepo

## MODIFIED Requirements

### Requirement: Интерактивный SSR-портал /architecture с SVG-диаграммами, фильтрами и экспортом Mermaid
Веб-страница `GET /architecture` MUST требовать аутентификации (отдавая `#login-form` неавторизованным запросам), возвращать строгий `Content-Security-Policy` и `Cache-Control: no-store`, не содержать inline-атрибутов `style=""` и поддерживать HTMX-фильтрацию внутри `#architecture-region` по стеку (`?stack=`), наличию дрифта (`?drifted=1`), фокусному репозиторию (`?repo=`) и виду диаграммы (`?view=c2|c3|landscape`). Для загрузки межсервисных зависимостей обработчик `GET /architecture` MUST выполнять один батч-запрос `ListAllRepoDependencies` вместо цикла `ListRepoDependencies` по каждому репозиторию (исключая N+1 запросов к БД), а при ошибке батч-запроса MUST завершаться fail-closed со статусом `500 Internal Server Error`. Ссылки вкладок фильтров (`Все`, `Устаревшие контракты`, стеки) MUST сохранять активные query-параметры `repo` и `view` (при их наличии) с корректным URL-кодированием, не сбрасывая выбранный scope и режим диаграммы. Счетчики вкладок (`TotalRepos`, `DriftedEdges`, счетчики стеков) и метрики ребер (`TotalEdges`) MUST вычисляться строго в пределах активного `scopedRepoIDs`, когда задан параметр `repo` (включая `project:`-scope), и по всем репозиториям, когда `repo` не задан. Серверный рендерер `renderArchitectureSVG` MUST генерировать три интерактивные SVG-диаграммы (`C1/C2`, `C3`, `landscape`), а все пользовательские тексты и URL в SVG и HTML MUST строго экранироваться (`html.EscapeString`, `url.PathEscape`, `url.QueryEscape`).

#### Scenario: Загрузка зависимостей на /architecture выполняется одним батч-запросом без N+1
- **GIVEN** в хранилище зарегистрировано N >= 3 репозиториев с межсервисными зависимостями и подключен оберточный репозиторий, считающий вызовы `ListAllRepoDependencies` и `ListRepoDependencies`
- **WHEN** авторизованный пользователь запрашивает `GET /architecture`
- **THEN** обработчик возвращает статус `200 OK`, вызывает `ListAllRepoDependencies` ровно 1 раз и не вызывает `ListRepoDependencies` ни одного раза.

#### Scenario: Ошибка батч-загрузки зависимостей возвращает 500 Internal Server Error
- **GIVEN** хранилище возвращает ошибку при вызове `ListAllRepoDependencies`
- **WHEN** авторизованный пользователь запрашивает `GET /architecture`
- **THEN** обработчик завершается fail-closed со статусом `500 Internal Server Error` и не рендерит частично собранную страницу с пустыми зависимостями.

#### Scenario: Ссылки фильтров на /architecture сохраняют активные параметры repo и view
- **GIVEN** в хранилище зарегистрированы репозитории со стеками `go` и `python`, включая зависимости с `drifted = true`
- **WHEN** авторизованный пользователь открывает `GET /architecture?repo=acme%2Fpayments&view=c2`
- **THEN** ссылки вкладок `Все`, `Устаревшие контракты` и стеков содержат параметры `repo=acme%2Fpayments` и `view=c2` (в дополнение к `drifted=1` или `stack=<name>`), не сбрасывая активный scope и режим диаграммы.

#### Scenario: Счетчики вкладок и дрифта на /architecture согласованы с активным scopedRepoIDs
- **GIVEN** в хранилище есть две несвязанные группы репозиториев: группа A (`acme/pay` на `go` с 1 устаревшей зависимостью от `acme/ledger` на `go`) и группа B (`acme/web` на `ts` с 1 устаревшей зависимостью от `acme/cms` на `python`)
- **WHEN** авторизованный пользователь открывает `GET /architecture?repo=acme%2Fpay`
- **THEN** счетчик вкладки `Все` равен `2` (только репозитории внутри `scopedRepoIDs`), счетчик `Устаревшие контракты` равен `1`, а среди вкладок стеков присутствует только `go` со счетчиком `2` (без `ts` и `python` из группы B).
