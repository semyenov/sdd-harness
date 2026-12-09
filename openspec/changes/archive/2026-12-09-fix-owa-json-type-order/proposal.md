---
wave: 1
depends_on: []
owned_paths:
  - internal/sources/owa/client.go
  - internal/sources/owa/client_test.go
---
# Proposal: Гарантия первого ключа __type в JSON-запросах Exchange OWA (fix-owa-json-type-order)

## Why

Exchange 2019 OWA (`/owa/service.svc`) использует .NET WCF `DataContractJsonSerializer`, который требует, чтобы ключ `"__type"` шел **первым** в каждом JSON-объекте.
В Go `json.Marshal(map[string]any{...})` сортирует ключи по алфавиту, и символ `'_'` (ASCII 95) всегда оказывается после заглавных букв `'A'-'Z'` (`"Body"`, `"Header"`, `"FieldURI"`), из-за чего Exchange падает с `HTTP 500`.

## What Changes

- Заменить `map[string]any` в запросах `callService`, `Recent` (`FindItem`) и `Show` (`GetItem`) в `internal/sources/owa/client.go` на типизированные Go-структуры, где поле `Type string \`json:"__type"\`` всегда идет **первым**.
- Добавить проверку в `internal/sources/owa/client_test.go`, что сериализованный JSON начинается с `{"__type":"FindItemJsonRequest:#Exchange"` и каждый вложенный объект (`Header`, `Body`, `ItemShape`, `PropertyUri`) начинается с `"__type"`.

## Impact

- Полностью устраняет `HTTP 500` от WCF `DataContractJsonSerializer` в Exchange OWA.
