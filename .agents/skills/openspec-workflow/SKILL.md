---
name: openspec-workflow
description: Use when creating, updating, reconciling, implementing, or archiving an OpenSpec change in sdd-harness under openspec/changes/ or openspec/specs/.
---

# OpenSpec lifecycle in sdd-harness

Follow this workflow for every capability change in `sdd-harness`.

## 1. Author or inspect the change

- Every capability change begins under `openspec/changes/<change-name>/` with:
  - `proposal.md` (why, scope, precedence/overlap, approval status)
  - `design.md` (architecture, boundaries, failure modes, rollout/rollback)
  - `tasks.md` (ordered implementation and verification checklist)
  - `specs/<capability>/spec.md` (delta requirements using `## ADDED Requirements`, `## MODIFIED Requirements`, or `## REMOVED Requirements`, each with `### Requirement:` and `#### Scenario:`)
- Use `go run ./cmd/ctx spec validate --dir .` after creating or editing any OpenSpec document.

## 2. Check approval and resolve conflicts before coding

- Do not write or modify production code in `cmd/` or `internal/` without an approved specification covering the capability.
- Before editing code or archiving, inspect sibling directories in `openspec/changes/` for overlapping capability specs (for example, two changes touching `operator-tui` or `tui-cli`).
- When two active changes conflict, do not implement both strategies or silently archive a conflict: clarify precedence, record owner approval and archive order in `proposal.md` / `review-evidence.md` / `tasks.md`, and mark any superseded change explicitly.
- When observed code or test behavior diverges from an approved specification, resolve the specification first rather than silently adapting code or tests.

## 3. Implement against the spec

- Keep every task in `tasks.md` traceable to concrete verification commands.
- Never claim a manual or live-client check passed unless it was actually executed and observed; keep unverified cutover or migration gates open and explicitly documented.
- Respect any staged migration or rollback boundary defined in `design.md` (for example, retaining a migration release until its export window completes).

## 4. Verify and archive

Before archiving `<change-name>`:
1. Confirm every `Scenario:` in `openspec/changes/<change-name>/specs/*/spec.md` has automated test coverage.
2. Confirm every affected hook adapter (`pi-go`, `codex`, `agy`) has automated tests.
3. Confirm all tasks in `openspec/changes/<change-name>/tasks.md` are checked `[x]` (do not archive changes with open delivery or migration gates).
4. Run `make check` (`go vet ./...`, `go test -race ./...`, `make spec-validate`, `make opentui-test`).
5. Archive in agreed dependency order with:
   ```sh
   go run ./cmd/ctx spec archive <change-name> --dir .
   go run ./cmd/ctx spec validate --dir .
   ```

## Style and hygiene

- Use ordinary keyboard punctuation in specs, code, docs, and commits. Do not add decorative symbols or attribution trailers.
- Never include raw credentials, tokens, PII, or raw session IDs in specs, review evidence, or test fixtures.
