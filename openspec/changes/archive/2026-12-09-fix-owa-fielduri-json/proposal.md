---
wave: 1
depends_on: []
owned_paths:
  - internal/sources/owa/client.go
  - internal/sources/owa/client_test.go
---
# Proposal: Исправление формата FieldURI и заголовков OWA JSON API (fix-owa-fielduri-json)

## Why

При живом обращении к Exchange 2019 OWA (`/owa/service.svc?action=FindItem`) сервер вернул `HTTP 500`, потому что `propURI()` добавлял XML-префиксы `item:` / `message:` к `FieldURI`, тогда как OWA JSON API ожидает короткие имена (`Subject`, `DateTimeReceived`, `From`, `Body`, `Attachments`), заголовок `X-Requested-With: XMLHttpRequest` и сброс протухшего cookie при HTTP 302/401/440/449.

## What Changes

- В `internal/sources/owa/client.go`:
  - `propURI(name)` передает `"FieldURI": name` без XML-префиксов `item:`/`message:`.
  - В `callService` добавляется заголовок `X-Requested-With: XMLHttpRequest`, проверка `ResponseClass == "Success"` и перелогин со сбросом cookie при 302/401/440/449.
- Обновить тест `internal/sources/owa/client_test.go` для проверки `FieldURI: "Subject"` и заголовка `X-Requested-With: XMLHttpRequest`.

## Impact

- Исправляет `HTTP 500` в `ctx source sync owa`.
