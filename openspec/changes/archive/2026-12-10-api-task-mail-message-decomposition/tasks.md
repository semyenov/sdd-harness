# Tasks: Decompose PostTaskMessage Handler (internal/api/task_mail_messages.go)

- [x] 1. Extract `validatePostTaskMessageInput` and `resolveParentTaskMessageContext` from `makePostTaskMessageHandler` in `internal/api/task_mail_messages.go`.
- [x] 2. Run `go vet ./...`, `go test -race ./internal/api -run TaskMail`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
