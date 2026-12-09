# Tasks: achat-web-tab-discovery

- [x] 1. Добавить `URLFilter` (`ACHAT_URL_FILTER`, default `achat24.ru`) и приоритетный выбор вкладки по URL с fallback в `internal/sources/achat/client.go`.
- [x] 2. Добавить unit-тест выбора вкладки `https://achat24.ru/#/` в `internal/sources/achat/client_test.go` и прогнать `go test ./internal/sources/achat/...`, `go vet ./...`, `ctx agent arch check`.
