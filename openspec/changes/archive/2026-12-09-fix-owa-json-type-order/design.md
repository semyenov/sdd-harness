# Design: Типизированные структуры JSON с первым полем __type для Exchange OWA

- Все JSON-объекты запросов Exchange OWA (`owaEnvelope`, `owaHeader`, `owaTimeZoneContext`, `owaTimeZoneDef`, `owaFindItemBody`, `owaGetItemBody`, `owaItemShape`, `owaPropURI`, `owaDistinguishedFolderID`, `owaItemID`, `owaPageView`, `owaSortResult`) описываются Go-структурами с `Type string \`json:"__type"\`` в качестве первого поля.
- `encoding/json` гарантированно сериализует поля структуры в порядке их объявления, поэтому `"__type"` всегда будет первым ключом каждого JSON-объекта.
- В `client_test.go` добавляется проверка порядка `"__type"` в теле запроса `FindItem`.
