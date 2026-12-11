# Capability: daemon-self-heal-and-doctor-fix

## ADDED Requirements

### Requirement: Single-instance socket lock in `harness.Daemon.Start`
`harness.Daemon.Start` SHALL acquire an exclusive non-blocking advisory lock (`flock` on `<SocketPath>.lock` with mode `0600` on Unix) before removing `SocketPath`, binding the Unix socket, or starting background loops (`auditLoop`, `sseLoop`, `leaseLoop`). If another live daemon holds the lock, `Start` MUST fail immediately with an error wrapping `ErrDaemonAlreadyRunning` without removing or disrupting the existing socket.

#### Scenario: Second daemon instance fails fast without disrupting active socket
- **GIVEN** a running `harness.Daemon` listening on `<tmp>/daemon.sock`
- **WHEN** a second `harness.Daemon` calls `Start` with the same `SocketPath`
- **THEN** the second `Start` returns an error matching `errors.Is(err, harness.ErrDaemonAlreadyRunning)`
- **AND** the first daemon's Unix socket remains reachable and functional

#### Scenario: Lock is released on clean shutdown allowing restart
- **GIVEN** a running `harness.Daemon` listening on `<tmp>/daemon.sock`
- **WHEN** the first daemon's context is canceled and `Start` returns
- **THEN** a subsequent `harness.Daemon.Start` on the same `SocketPath` acquires the lock and starts cleanly
