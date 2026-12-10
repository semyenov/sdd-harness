# harness-daemon-and-hooks Delta Specification

## ADDED Requirements

### Requirement: Daemon-Driven Wakeup for ActionPage Decisions

The harness daemon MUST persist unread human `ActionPage` verdicts in session state when received via `action_page.responded` events or registered via `RecordPageDecision`, inject them into the next hook response's `InjectContext` (`additionalContext`), and mark them delivered so they are not repeated on subsequent hook calls.

#### Scenario: Unread ActionPage decision is delivered once on next hook call

- **GIVEN** an active session registered in the harness engine
- **WHEN** a human verdict is registered via `RecordPageDecision` (or an `action_page.responded` event is applied)
- **AND** the agent invokes the next hook (such as `PreTool`, `PostTool`, or `BeforeTurn`)
- **THEN** the hook response includes the sanitized `ActionPage` verdict in `InjectContext`
- **AND** a subsequent hook call does not include the already-delivered verdict

### Requirement: First-Class Local Mode for Harness Daemon

The harness daemon MUST support an explicit local mode (`DaemonConfig.LocalMode == true` or `DaemonConfig.Mode == "local"`) in which it serves local policy gates over its Unix socket without attempting to connect to CTX Hub SSE or remote Hub APIs and without emitting Hub-unavailability warnings.

#### Scenario: Local mode serves policy gates without connecting to CTX Hub

- **GIVEN** a `Daemon` configured with `LocalMode: true` (or `Mode: "local"`), even if `ControlPlaneURL` is set to an unreachable address
- **WHEN** the daemon starts and handles hook requests over its Unix socket
- **THEN** the daemon makes no outbound HTTP/SSE connections to CTX Hub
- **AND** no Hub-unavailability warnings are logged
- **AND** local policy gates (`PreTool`, `Health`) are evaluated normally
