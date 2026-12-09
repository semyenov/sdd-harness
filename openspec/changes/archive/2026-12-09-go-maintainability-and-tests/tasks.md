## Implementation

- [x] В `internal/contextpack/{pack,search}.go` применить `WaitGroup.Go`; проверить частичные результаты в тестах пакета.
- [x] В тестах `internal/openviking` вынести cooldown в сценарий с `testing/synctest` и сохранить покрытие HTTP-поведения.
- [x] Подключить Testcontainers в `go.mod` и `internal/store/audit_pg_test.go`, добавить явную цель Make и проверить оба способа запуска.
- [x] Добавить `go-cmp` и использовать структурированный diff в тесте `internal/contextpack`.
- [x] Выполнить целевые проверки, `make check` и `ctx agent arch check`.
