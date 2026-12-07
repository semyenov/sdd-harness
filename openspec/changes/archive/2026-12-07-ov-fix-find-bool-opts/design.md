# Design: Явная передача boolean-флагов в OpenViking Find (`ov-fix-find-bool-opts`)

## Техническое решение

1. В `internal/openviking/client.go` в методе `(*Client).Find`:
   - объявить `includeProvenance := false` и `readContent := false`;
   - передать `IncludeProvenance: &includeProvenance` и `ReadContent: &readContent` в `&ovsdk.FindOptions{...}` вместе с `Limit` и `TargetURI: "viking://resources"`.
   - Это гарантирует, что `ovsdk.Client.Find` сериализует валидные JSON-булевы значения `false`, совместимые с Pydantic-схемой OpenViking `POST /api/v1/search/find`.

2. В `internal/openviking/client_test.go` в `TestClientFindUsesNormalizedTargetURI`:
   - декодировать JSON-тело запроса `POST /api/v1/search/find` и проверить, что `payload["include_provenance"]` и `payload["read_content"]` имеют тип `bool` со значением `false` (а не `nil`).

## Риски и совместимость

- Значения `false` совпадают со значениями по умолчанию OpenViking (`include_provenance: bool = False`, `read_content: bool = False`), поэтому поведение ответа полностью эквивалентно отсутствующим полям.
- Изменение локально ограничено `internal/openviking` и не затрагивает `cmd/harness-hook` или схему БД.
