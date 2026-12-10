## MODIFIED Requirements

### Requirement: Modular PostTaskMessage Validation and Parent Resolution

`internal/api/task_mail_messages.go` SHALL separate input/security validation (`validatePostTaskMessageInput`) and parent message ACL/inheritance resolution (`resolveParentTaskMessageContext`) while preserving identical fail-closed and HTTP status semantics.

#### Scenario: Existing TaskMail tests pass unchanged
- **GIVEN** the decomposed helpers in `internal/api/task_mail_messages.go`
- **WHEN** `go test -race ./internal/api -run TaskMail` is executed
- **THEN** all task mail, ACL, secret-scan, and parent-reply tests pass with zero regressions.
