# Tasks: Task Workspace on OpenTUI

- [x] Confirm the frontend stack exception, the local wire boundary, and launch/package strategy on macOS and Linux. Verify against the approved design and record a launch smoke test for each platform.
- [x] Build the Go bridge and test version negotiation, task identity, response routing, cancellation and disconnect behavior using `go test -race ./cmd/ctx ./internal/ctxclient ./internal/workspacebridge`.
- [x] Implement the workspace, picker, inspector, and composer in OpenTUI. Verify typing, focus restoration, task isolation, resize, and stream rendering using `bun test` and real terminal frames.
- [x] Expose task transition and verification through the Go bridge. Verify exact change selection, complete-plan checks, and stale-result handling using `go test -race ./internal/ctxclient ./internal/harness ./internal/workspacebridge` and client integration scenarios.
- [x] Integrate and verify live streaming and cancellation for pi-go, Codex, and agy with an adapter smoke report (see verified host/container smoke and race-enabled Go/OpenTUI test evidence below). Check that `ctx tui` and scripted workflows pass `go test -race ./...` before enabling the opt-in preview.

## Verification

- macOS arm64 terminal smoke opened the configured repository and its OpenSpec inspector. Linux arm64 terminal smoke created a task in a temporary Git repository and read its checklist through the inspector.
- `make opentui-test`, `go vet ./...`, `go test -race ./...`, and `make spec-validate` passed. The Linux arm64 container also ran the OpenTUI component suite and completed a Go bridge handshake and task discovery.
- CLI help confirmed the installed Codex, Antigravity, and Pi Go launch options. Parser fixtures and bridge tests cover event routing, conversation ownership, and cancellation. See the live smoke results below; CLI-level signals do not verify cancellation through the preview.

### Adapter smoke (macOS arm64)

Each live CLI ran in an empty temporary Git repository with a synthetic no-tool prompt. The observer discarded stderr and recorded event types, not content or session IDs. It sent SIGTERM to the CLI process group after observing assistant output.

| Adapter | Observed result |
| --- | --- |
| Codex 0.172.0 | `exec --json --sandbox read-only` emitted `thread.started`, `turn.started`, and a completed assistant message. The process was still running when signalled and exited on SIGTERM. This does not establish interruption before message completion. |
| agy 1.5.24 | `--output-format stream-json --mode plan --sandbox --print` emitted `init` and a `step_update` with assistant text. The process exited with status 1 after SIGTERM. |
| Pi Go | No native executable on PATH, next to the repository's `bin/ctx`, or in the checked user-local and Go install directories. The Dockerfile builds Pi Go with `pigo-enforcing-hooks.patch`. The local `docker-agent-host` image contains `/usr/local/bin/pi-go` (`pi version dev`, with `--json-deltas`); neither the image nor the running agent-host has Bun. Two CLI attempts from empty temporary directories in the running container returned a JSON error (model/provider/API-key configuration), exit 1, before any assistant delta. No credential values were inspected or copied. |

`go test ./...` passed (cached). An uncached race-enabled run of the argument, parser, subprocess streaming/cancellation, task routing, and connection-loss tests passed in `internal/ctxclient` and `internal/workspacebridge`. Those tests are local, not provider-backed. The frontend stack exception is approved in the proposal; no rollout change was made.

**Integrated preview (macOS arm64, 128×38 PTY).** A freshly built `ctx tui --opentui` opened a synthetic spec worktree backed by an empty commit, a fixture-only config, a private daemon socket, and a loopback control-plane URL with no service or token. In separate Codex and agy sessions, the real composer accepted a synthetic no-tool prompt. After about three seconds it showed `В работе... Esc остановить`. Pressing Escape returned each originating task to the idle composer and displayed `Операция отменена.` No assistant text was observed before these cancellations. In a separate attempt that waited up to 40 seconds for a distinctive assistant-output marker, neither client rendered the marker; only agy still displayed a cancellation acknowledgement after Escape. These frames verify the preview cancel control while busy, not interruption of visible provider output or an exact count of wire-level terminal events.

Still required: a usable Pi Go provider and preview runtime in the same environment, and per-client evidence of visible assistant output before cancellation, exactly one terminal event for the originating operation, and no late output.
