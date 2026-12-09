# Delta Specification: harnessd-merge-audit-and-spec-ergonomics (harness-main-presence-leases)

## ADDED Requirements

### Requirement: Presence-leases и peer-consult доставка для активных IDE-агентов на `main`
`Engine` and `Daemon.syncLeasesOnce` SHALL track active IDE agent sessions (`codex`, `agy`, `pi-go`) by real hook `session_id` in an in-memory presence registry (TTL 10 minutes) and SHALL publish non-exclusive presence leases with logical key `<repo>/<branch>@<agent_kind>` (e.g., `sdd-harness/main@codex`) for active sessions on `main` (`phase=spec`, empty `SpecSlug`) that are not already covered by a feature-worktree lease. Multiple agents sharing `main` in `phase=spec` SHALL NOT trigger worktree lease conflicts against each other, and `DeliverPeerConsultNotice` SHALL route session-targeted or presence-worktree-targeted `peer_consult` notices and `WakeTarget` signals directly to the matched session without cross-delivering to sibling sessions on the same root.

#### Scenario: `agy` и `codex` на `main` одновременно публикуют отдельные presence-leases и не блокируют друг друга
- **GIVEN** в корне репозитория `sdd-harness` (`main`, `phase=spec`, пустой `SpecSlug`) выполняют хуки две разные сессии: `agy` (`sess-agy-1`) и `codex` (`sess-codex-1`)
- **WHEN** выполняется `Daemon.syncLeasesOnce` и обе сессии вызывают `CheckAndClaimWorktreeLease`
- **THEN** в CTX Hub публикуются два отдельных presence-lease (`sdd-harness/main@agy` с `sess-agy-1` и `sdd-harness/main@codex` с `sess-codex-1`), и ни одна из сессий не получает конфликт блокировки worktree.

#### Scenario: `peer_consult` доставляется конкретной сессии `codex` на `main` и не утекает в `agy`
- **GIVEN** на `main` зарегистрированы активные presence-сессии `agy` (`sess-agy-1`, `IsBusy=true`) и `codex` (`sess-codex-1`, `IsBusy=false`)
- **WHEN** `DeliverPeerConsultNotice` получает событие для `recipient_session_id="sess-codex-1"` (или `recipient_worktree_key="sdd-harness/main@codex"`) от `author_session="sess-agy-1"`
- **THEN** `WakeTarget` формируется для `codex` (`sess-codex-1`), L0-подсказка сохраняется строго для `sess-codex-1` и инжектится при следующем `BeforeTurn` сессии `codex`, а `BeforeTurn` сессии `agy` ее не получает.
