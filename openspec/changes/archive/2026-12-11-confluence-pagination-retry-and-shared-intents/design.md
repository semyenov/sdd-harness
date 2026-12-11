# Design: Пагинация и retry/backoff в Confluence DC sync + общий PublishPendingIntents

## Architecture

Изменение целиком укладывается в существующий C3-компонент `sources` (`internal/sources/...`) и проверяется на интеграции с компонентом `jobs` (`internal/jobs`) без правки `openspec/architecture.yaml`, без новых SQL-миграций и без изменений HTTP/MCP-контрактов `ctx-serve`.

Граница OpenViking AGPL-3.0 сохраняется неизменной: OpenViking остается немодифицированным внешним контейнером, доступным только по HTTP/MCP, а запись в `viking://resources/` выполняется исключительно из governance-слоя `control-plane` (`sources.PublishPendingIntents` вызывается только после fail-closed проверки секретов, маскирования PII и атомарной фиксации `repo.CommitSourceVersion`).

### Проверка C3-границ (`openspec/architecture.yaml`)

- Компонент `sources` объявляет `packages: [internal/sources/...]` и `allowed_imports: [adrparser, contracts, ctxpaths, openspec, openviking, security, store]`.
- В `internal/openspec/arch_fitness.go` (`componentMatchesPkg`) паттерн `internal/sources/...` покрывает как корневой пакет `internal/sources`, так и все подпакеты `internal/sources/<subpkg>`.
- Новый файл `internal/sources/publish_intents.go` (пакет `sources`) импортирует только стандартную библиотеку, `internal/openviking` и `internal/store`.
- Пакеты `internal/sources/confluence` и `internal/sources/git` импортируют `internal/sources` (внутрикомпонентный импорт разрешен), циклы импортов отсутствуют.
- Компонент `jobs` (`internal/jobs`) уже имеет `sources` в `allowed_imports` и продолжает вызывать `confluence.Sync` и `gitsource.Sync` через `RunSourceSyncByName`.

### 1. Пагинация `confluence.Client.FetchSpacePages` (`internal/sources/confluence/client.go`)

#### Контракт JSON и конфигурация

Расширяется структура ответа списка страниц:
```go
type dcListResponse struct {
    Results []dcPageResponse `json:"results"`
    Start   int              `json:"start"`
    Limit   int              `json:"limit"`
    Size    int              `json:"size"`
    Links   struct {
        Next string `json:"next"`
    } `json:"_links"`
}
```

В `confluence.Config` сохраняются все существующие поля и добавляются опциональные обратно совместимые поля (нулевые значения используют безопасные дефолты):
- `PageSize int` (`json:"page_size,omitempty"`): размер одной HTTP-страницы, по умолчанию `50`, ограничивается диапазоном `[1, 200]`.
- `MaxRetries int` (`json:"max_retries,omitempty"`): число повторов при `429`/`503`; при `0` используется дефолт `3` (всего до 4 попыток), отрицательное значение отключает повторы (0 повторов).
- `RetryBaseBackoffMS int` (`json:"retry_base_backoff_ms,omitempty"`): базовая задержка экспоненциального backoff в миллисекундах, по умолчанию `200` ms.
- `RetryMaxBackoffMS int` (`json:"retry_max_backoff_ms,omitempty"`): верхняя граница задержки backoff и `Retry-After` в миллисекундах, по умолчанию `5000` ms.

В `Client` также предусматриваются неэкспортируемые тестовые хуки (или конфигурация задержек через `Config`), позволяющие прогонять unit-тесты retry/backoff за единицы миллисекунд без ожидания секундных таймеров.

#### Алгоритм обхода страниц `FetchSpacePages(ctx, spaceKey, maxPages)`

1. Вычисляется `pageSize` (из `c.cfg.PageSize`, дефолт `50`, верхний предел `200`). Если `maxPages > 0 && maxPages < pageSize`, стартовый `limit = maxPages`.
2. Стартовый URL:
   `<BaseURL>/rest/api/content?spaceKey=<escaped>&type=page&start=0&limit=<limit>&expand=body.view,body.storage,version,space`.
3. В цикле ведутся:
   - `seenURLs map[string]struct{}` для обнаружения циклического `_links.next`;
   - `seenPageIDs map[string]struct{}` для дедупликации страниц при сдвиге курсора во время параллельных правок в Confluence;
   - счетчик запросов `pageRequests` с жестким предохранителем `maxPaginationRequests = 1000` от бесконечной выдачи синтетических курсоров.
4. На каждой итерации выполняется `c.doGet(ctx, nextURL)` (с полным retry/backoff) и декодирование `dcListResponse`.
5. Каждый элемент `list.Results` преобразуется через `c.toPage(item)`; если `page.ID != ""` уже встречался в `seenPageIDs`, дубль пропускается. При `maxPages > 0` сбор прекращается сразу по достижении `len(pages) == maxPages`.
6. Условия штатного завершения цикла:
   - `len(list.Results) == 0`;
   - `strings.TrimSpace(list.Links.Next) == ""`;
   - `maxPages > 0 && len(pages) >= maxPages`.
7. Разрешение `_links.next` (`resolveNextURL(baseURL, nextLink)`):
   - Если `nextLink` абсолютный (имеет scheme или host), схема и host (с учетом порта) MUST регистронезависимо совпадать с `BaseURL`; иначе возвращается ошибка `"confluence pagination next link points to untrusted host"` (fail-closed до отправки HTTP-запроса).
   - Если `nextLink` начинается с `/` и `BaseURL` имеет непустой context-path (например `/confluence`), а `nextLink` еще не имеет префикса `<basePath>/`, к пути добавляется `strings.TrimRight(basePath, "/")` (предотвращается потеря context-path и его удвоение `/confluence/confluence/...`).
   - Если в результирующем query отсутствует `expand`, добавляется `expand=body.view,body.storage,version,space`.
   - Если разрешенный URL уже присутствует в `seenURLs`, возвращается ошибка `"confluence pagination loop detected"`.
   - Если число запросов превышает предохранитель `maxPaginationRequests`, возвращается ошибка `"confluence pagination limit exceeded"`.
8. В `confluence.Sync` выполняется дополнительная дедупликация по `Page.ID` между `cfg.PageIDs` и `cfg.SpaceKeys`, чтобы явно указанная страница, также попавшая в пространство, не обрабатывалась дважды за один проход.

### 2. Retry/Backoff в `confluence.Client.doGet` (`internal/sources/confluence/client.go`)

1. `doGet` выполняет до `1 + maxRetries` попыток (по умолчанию `1 + 3 = 4`).
2. Перед каждой попыткой проверяется `ctx.Err()`.
3. На каждой попытке создается новый `*http.Request` через `http.NewRequestWithContext`, выставляются `Accept: application/json` и заголовок аутентификации (`Authorization: Bearer ...` или Basic Auth).
4. После `c.http.Do(req)` тело ответа всегда читается с лимитом `16<<20` байт и закрывается до перехода к следующей попытке (исключается утечка соединений `http.Transport`).
5. Классификация ответа:
   - `2xx`/`3xx` (`StatusCode < 400`): возвращается `body, nil`.
   - `StatusCode == 429 || StatusCode == 503`:
     - Если попытки исчерпаны (`attempt == maxRetries`), возвращается `fmt.Errorf("confluence DC HTTP %d", resp.StatusCode)`.
     - Иначе вычисляется задержка:
       1. Пробуется `parseRetryAfter(resp.Header.Get("Retry-After"), now)`: поддерживаются неотрицательные целые секунды и HTTP-date (`http.ParseTime`). Отрицательная или прошедшая дата трактуется как `0`. Результат ограничивается сверху `maxBackoff`.
       2. Если заголовок `Retry-After` отсутствует или некорректен, используется экспоненциальный backoff с детерминированно-ограниченным джиттером: `base * 2^attempt` (ограниченный `maxBackoff`) с коэффициентом джиттера в `[0.5, 1.0]`.
     - Ожидание выполняется через `time.NewTimer(delay)` в `select` с `ctx.Done()`; при отмене контекста таймер останавливается (`timer.Stop()`) и немедленно возвращается `ctx.Err()`.
   - Все остальные `StatusCode >= 400` (включая `400`, `401`, `403`, `404`, `500`): немедленный возврат `fmt.Errorf("confluence DC HTTP %d", resp.StatusCode)` без повторов.
   - Ошибки `c.http.Do(req)`: при `errors.Is(err, context.Canceled)` или `errors.Is(err, context.DeadlineExceeded)` -- немедленный возврат без повторов; транспортные ошибки не содержат учетных данных.
6. Инвариант безопасности: в ошибки и `RecordSourceSyncResult` никогда не попадают PAT, логин, пароль или сырое тело ответа Confluence. При исчерпании попыток в `confluence.Sync` ранее сохраненные в PostgreSQL материалы остаются нетронутыми.

### 3. Общий `sources.PublishPendingIntents` (`internal/sources/publish_intents.go`)

#### Контракт

```go
package sources

type PendingPublication struct {
    IntentID string
    Resource openviking.BatchResource
}

type PublishResult struct {
    PublishedCount int
    UsedBatch      bool
}

const DefaultPublicationRootURI = "viking://resources"

func PublishPendingIntents(
    ctx context.Context,
    repo store.Repository,
    ov openviking.Publisher,
    pending []PendingPublication,
) (PublishResult, error)
```

#### Поведение и семантика отказов

- Если `ov == nil` или `len(pending) == 0`: возвращается `PublishResult{}, nil` без вызовов `ov` и `repo`.
- **Пакетный путь** (`batchPub, ok := ov.(openviking.BatchPublisher)`):
  - Формируется срез `items := make([]openviking.BatchResource, 0, len(pending))` в исходном порядке.
  - Вызывается `batchPub.BatchPutResources(ctx, DefaultPublicationRootURI, items)`.
  - При ошибке: для каждого элемента `pending` вызывается `repo.MarkPublicationIntentResult(ctx, item.IntentID, store.PublicationDegraded, "remote publication failed (outcome unknown)")` (если `repo != nil && item.IntentID != ""`), после чего возвращается `PublishResult{PublishedCount: 0, UsedBatch: true}, err`.
  - При успехе: для каждого элемента `pending` вызывается `repo.MarkPublicationIntentResult(ctx, item.IntentID, store.PublicationConfirmed, "")`, возвращается `PublishResult{PublishedCount: len(pending), UsedBatch: true}, nil`.
- **Последовательный fallback** (`ov` реализует только `openviking.Publisher`):
  - В цикле для каждого элемента вызывается `ov.PutResource(ctx, item.Resource.URI, item.Resource.Title, item.Resource.Markdown, item.Resource.Meta)`.
  - При ошибке на элементе `i`:
    - Элемент `i` помечается `store.PublicationDegraded` с `"remote publication failed (outcome unknown)"`.
    - Уже подтвержденные элементы `0..i-1` сохраняют статус `store.PublicationConfirmed`.
    - Незапущенные элементы `i+1..n-1` остаются в статусе `store.PublicationPending`, чтобы `jobs.ReconcilePendingPublications` повторно опубликовал их в следующем проходе.
    - Возвращается `PublishResult{PublishedCount: i, UsedBatch: false}, err`.
  - При успехе элемента `i`: элемент помечается `store.PublicationConfirmed`, увеличивается `PublishedCount`.
- **Интеграция в `confluence.Sync` и `gitsource.Sync`:**
  - `confluence.Sync` заменяет локальный тип `pendingPub` и блок `client.go:366-394` на вызов `pubRes, err := sources.PublishPendingIntents(ctx, repo, ov, pendingPubs)`. При ошибке записывает `repo.RecordSourceSyncResult(ctx, sourceID, "remote publication failed")` и возвращает `fmt.Errorf("publish confluence page to openviking: %w", err)`. Признак `publishedAny` заменяется на `pubRes.PublishedCount > 0`.
  - `gitsource.Sync` заменяет локальный тип `pendingPub` и блок `sync.go:323-349` на вызов `_, err := sources.PublishPendingIntents(ctx, repo, ov, pendingPubs)`. При ошибке записывает `repo.RecordSourceSyncResult(ctx, sourceID, err.Error())` и возвращает `fmt.Errorf("publish to openviking: %w", err)` (сохраняя контракт `TestSyncPublisherOutage`).
- **Взаимодействие с `internal/jobs/`:**
  - `jobs.RunSourceSyncByName` (`internal/jobs/sync_worker.go`) десериализует `src.Config` JSON в `confluence.Config`; новые опциональные поля с `omitempty` полностью совместимы со старыми записями в БД.
  - При ошибке публикации из `PublishPendingIntents` воркер `SyncSourceWorker` возвращает обернутую санитизированную ошибку в River, а `ReconcilePublicationsWorker` (`jobs.ReconcilePendingPublications`) подбирает оставшиеся `degraded` и `pending` намерения в PostgreSQL и доводит проекцию OpenViking до согласованного состояния.

## Code Map

| Files | Responsibility |
| --- | --- |
| `internal/sources/publish_intents.go` | Общий механизм `sources.PublishPendingIntents`, типы `PendingPublication` / `PublishResult` (batch + sequential fallback + маркировка статусов намерений в `store.Repository`) |
| `internal/sources/publish_intents_test.go` | Герметичные unit-тесты `PublishPendingIntents` (batch success/error, sequential success/partial failure, `ov == nil`, пустой список) |
| `internal/sources/confluence/client.go` | Пагинация `FetchSpacePages` по `_links.next` с context-path, проверкой origin, защитой от циклов, лимитом `MaxPages` и дедупликацией `Page.ID`; retry/backoff в `doGet` на HTTP `429`/`503` с `Retry-After` и отменой контекста; переход `Sync` на `sources.PublishPendingIntents` |
| `internal/sources/confluence/client_test.go` | Герметичные `httptest` тесты пагинации, `MaxPages`, context-path, cross-origin/loop защиты, retry/backoff на `429`/`503` с `Retry-After`, отказа без ретраев на `401`/`404`, отмены контекста и публикации через `PublishPendingIntents` |
| `internal/sources/git/sync.go` | Замена дублирующего блока публикации `pendingPubs` на `sources.PublishPendingIntents` без изменения поведения реконсиляции удаленных материалов и обзоров каталогов |
| `internal/sources/git/sync_test.go` | Проверка `gitsource.Sync` через общий `PublishPendingIntents` для `BatchPublisher` (успех и сбой с `degraded` намерениями) и `PutResource` fallback |
| `internal/jobs/sync_worker_test.go` | Проверка интеграции `RunSourceSyncByName` с пагинированным Confluence-источником и санитизированной обработкой исчерпанных ретраев |

## Verification Strategy

1. **Unit-тесты общего публикатора (`internal/sources`):**
   - `go test -race -v ./internal/sources` -- проверка `PublishPendingIntents` для `BatchPublisher` (успех, отказ всего батча -> все намерения `degraded`), `PutResource` fallback (успех, частичный отказ -> предыдущие `confirmed`, упавшее `degraded`, последующие `pending`), `ov == nil` и пустого списка.
2. **Unit-тесты Confluence DC (`internal/sources/confluence`):**
   - `go test -race -v ./internal/sources/confluence` -- многостраничный `FetchSpacePages` (3 страницы через `_links.next`, `MaxPages == 0`, дедупликация сдвинувшегося `Page.ID`, `BaseURL` с context-path `/confluence`), ограничение `MaxPages > 0`, fail-closed отклонение междоменного `_links.next` без отправки `Authorization`, обнаружение цикла `_links.next`, retry/backoff при `429` с `Retry-After` и `503` (успешное восстановление), исчерпание попыток на постоянном `503` с сохранением снимков и записью `HTTP 503`, немедленный отказ без ретраев на `401`/`404`, немедленное прерывание backoff по `ctx.Done()`, и проверка отсутствия регрессий в `TestSyncPagesRedactsBlocksAndPreservesSnapshotOnOutage` и `TestSyncSanitizesTitlePIIAndBlocksTitleSecret`.
3. **Unit-тесты Git sync и River jobs (`internal/sources/git`, `internal/jobs`):**
   - `go test -race -v ./internal/sources/git ./internal/jobs` -- проверка делегирования `gitsource.Sync` в `PublishPendingIntents` (batch + fallback + сбой OpenViking с переводом намерений в `degraded` и восстановлением через `ReconcilePendingPublications`), а также интеграция `RunSourceSyncByName` с конфигом Confluence DC.
4. **Полная проверка репозитория:**
   - `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`).
   - `ctx agent arch check --dir .` (подтверждение нулевых нарушений C3-границ для `internal/sources`).

## Spec Change Log

## Review Triage Log
