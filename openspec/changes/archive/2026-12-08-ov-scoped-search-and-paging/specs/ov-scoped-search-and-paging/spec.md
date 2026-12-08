# Capability: ov-scoped-search-and-paging

## ADDED Requirements

### Requirement: Прицельный семантический поиск `FindScoped` с валидацией URI и явными boolean-полями
When `internal/openviking.Client` выполняет `FindScoped(ctx, query, opts)`, он SHALL валидировать каждый URI в `opts.TargetURIs` строго под `viking://resources`, передавать `target_uri` как строку (для 0 или 1 URI) или массив строк (для `>= 2` URI), всегда сериализовать `"include_provenance": false` и `"read_content": false` как JSON boolean (не `null`), передавать `score_threshold`/`tags`/`level` при их задании и защищать вызов circuit breaker и `readTimeout`.

#### Scenario: `FindScoped` отправляет массив `target_uri`, `score_threshold` и явные boolean-поля
- **GIVEN** настроенный клиент `openviking.Client`
- **WHEN** вызывается `FindScoped(ctx, "auth", FindOptions{TargetURIs: []string{"viking://resources/specs", "viking://resources/team"}, ScoreThreshold: 0.4, Tags: []string{"zone=confirmed"}})`
- **THEN** тело запроса `POST /api/v1/search/find` содержит массив `target_uri` из 2 элементов, `"score_threshold": 0.4`, `"tags": ["zone=confirmed"]`, `"include_provenance": false` и `"read_content": false`, а при передаче URI вне `viking://resources` возвращается `ErrInvalidURI` до HTTP-вызова

### Requirement: Пагинированный просмотр (`LsPage`/`TreePage`) и мульти-поиск (`GrepMulti`/`GlobMulti`)
When вызывающий код обращается к `PagedBrowser` (`LsPage`, `TreePage`, `GrepMulti`, `GlobMulti`), адаптер SHALL валидировать все URI строго под `viking://resources`, отклонять пустой список URI в `GrepMulti`/`GlobMulti` с `ErrInvalidURI` и возвращать флаг `HasMore` из ответа OpenViking для `LsPage` и `TreePage`.

#### Scenario: `LsPage`/`TreePage` возвращают `HasMore`, а `GrepMulti`/`GlobMulti` ищут по нескольким корням
- **GIVEN** сервер OpenViking, возвращающий `has_more=true` на `ls`/`tree` и совпадения на `grep`/`glob`
- **WHEN** вызываются `LsPage`, `TreePage`, `GrepMulti` и `GlobMulti` с валидными URI под `viking://resources`
- **THEN** `LsPage` и `TreePage` возвращают `Entries` и `HasMore=true`, `GrepMulti` и `GlobMulti` передают массив `uri` в OpenViking, а невалидные или пустые URI отклоняются до отправки HTTP-запроса
