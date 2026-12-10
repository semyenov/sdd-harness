# Design: Harness Policy Engine Decomposition

## Architecture

Pure intra-package decomposition inside `package harness` (`internal/harness/`):
- `internal/harness/policy.go`: core types (`PolicyRule`, `compiledRule`, `PolicyEngine`, `ToolCheckInput`), `EvaluateProductionWriteGuard`, `DefaultCELRules`, `NewPolicyEngine`, `(*PolicyEngine).Evaluate`.
- `internal/harness/policy_shell.go`: shell command parsing and read-only classification (`isPureCtxAgentCommand`, `isReadOnlyShellCommand`, `stripSafeShellRedirects`, `splitReadOnlyShellSegments`, `isTokenBoundaryBefore`, `isTokenBoundaryAfter`, `tokenizeReadOnlySegment`, `isReadOnlySegmentTokens`, `isReadOnlyGitArgs`, `isReadOnlyDockerArgs`, `isReadOnlyGoArgs`).
- `internal/harness/policy_paths.go`: path resolution and tool/sensitivity classification (`resolveInsideWorktree`, `resolvePathWithMissingLeaf`, `isWriteTool`, `isMutatingToolCall`, `isShellTool`, `isOrchestrationTool`, `isReadOnlyTool`, `isReadOnlyAuditExemptCall`, `extractCommand`, `extractPath`, `isAllowedAgentMetadataRead`, `isSensitiveFile`).

C3 boundaries in `openspec/architecture.yaml` are unaffected (all files remain in `internal/harness`).

## Code Map

- `internal/harness/policy.go`: trimmed to core policy engine (~350 LOC).
- `internal/harness/policy_shell.go`: new file with shell allowlist & tokenizer (~470 LOC).
- `internal/harness/policy_paths.go`: new file with path & tool helpers (~150 LOC).

## Verification Strategy

- Run `go vet ./...`.
- Run `go test -race ./internal/harness/...`.
- Run `ctx agent arch check --dir .` and `ctx agent spec validate`.

## Spec Change Log

## Review Triage Log
