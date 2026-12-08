# Tasks: extract-gitops-package

- [x] 1. Создать пакет `internal/gitops` (`git.go`, `merge_lock.go`, `diff_report.go`, `git_test.go`) без внутренних зависимостей
- [x] 2. Перевести `internal/ctxclient/git.go`, `merge_lock.go` и `diff_report.go` на тонкие алиасы и делегаты в `internal/gitops`
- [x] 3. Проверить граф импортов (`internal/gitops` — листовой пакет), прогнать `go build ./...`, `go vet ./...`, `go test -race ./internal/gitops/... ./internal/ctxclient/...` и `ctx agent spec validate`
