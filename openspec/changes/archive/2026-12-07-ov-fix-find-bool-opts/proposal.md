# Proposal: Явная передача boolean-флагов в OpenViking Find (`ov-fix-find-bool-opts`)

## Why

В официальном Go SDK `github.com/volcengine/OpenViking/sdk/go` (`v0.0.7`) метод `Client.Find` передает `opts.IncludeProvenance` (`*bool`) и `opts.ReadContent` (`*bool`) в хелпер `setAny(m, key, value any)`. В Go типизированный `nil`-указатель, упакованный в `any`, не равен `nil`, поэтому SDK всегда сериализует `"include_provenance": null` и `"read_content": null` в теле `POST /api/v1/search/find`. Сервер OpenViking (FastAPI/Pydantic) отклоняет такие запросы за ~1 ms с `HTTP 400 INVALID_ARGUMENT` (`Input should be a valid boolean`), из-за чего семантический поиск (`semantic_used`) в `control-plane` всегда деградирует до `false`.

## What Changes

- В `internal/openviking/client.go` метод `Client.Find` явно задает `IncludeProvenance` и `ReadContent` как не-`nil` указатели на `false` в `ovsdk.FindOptions`.
- В `internal/openviking/client_test.go` тест `TestClientFindUsesNormalizedTargetURI` проверяет, что в JSON-теле `POST /api/v1/search/find` поля `include_provenance` и `read_content` передаются как валидные `bool` (`false`), а не `null`.

## Non-Goals

- Изменение таймаутов `ReadTimeout` / `semanticTimeout` или версий Go SDK.
- Изменение логики гибридного ранжирования RRF в `internal/contextpack`.
