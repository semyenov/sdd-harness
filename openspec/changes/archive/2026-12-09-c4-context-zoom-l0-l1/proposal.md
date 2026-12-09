# Proposal: c4-context-zoom-l0-l1

## Why

Agents working in repositories with `openspec/architecture.yaml` need progressive C4 architecture context without blowing up prompt budgets. Today, `ctx agent brief` does not surface a compact C4 L0 system/container summary, and `contextpack.Assemble` does not attach a C4 L1 overview of registered repositories, contract dependencies (with drift flags), and C3 component import boundaries.

## What Changes

- Add pure deterministic C4 summary renderers in `internal/openspec/c4_summary.go`:
  - `RenderC4L0Summary(m *ArchitectureManifest) string` for compact C1 + C2 container summary (~80-120 tokens).
  - `RenderC4L1Overview(m *ArchitectureManifest) string` for C2 contracts (`exposes`/`depends_on`) and C3 component boundaries (`packages`, `allowed_imports`, `stdlib_only`) (~300-500 tokens).
- Embed C4 L0 summary into `ctxclient.BuildBrief` (`internal/ctxclient/brief.go`) as `ArchL0Summary` (JSON and text formatter), skipping silently when `openspec/architecture.yaml` is absent.
- Embed C4 L1 architecture overview into `contextpack.Assemble` (`internal/contextpack/pack.go`) by reading registered repositories and dependencies directly from `store` without importing `internal/openspec`, flagging `DRIFT` dependencies and respecting `MaxBytes`.
- Add hermetic unit tests covering all OpenSpec scenarios across `internal/openspec`, `internal/ctxclient`, and `internal/contextpack`.

## Boundaries & Constraints

- **Always:** Preserve C3 architecture import boundaries (`internal/contextpack` may import only `contracts`, `openviking`, `store`; `internal/openspec` stays a leaf package with stdlib-only rendering). Keep outputs deterministic and tests hermetic.
- **Ask First:** Any changes to `openspec/architecture.yaml`, `internal/store`, `internal/api`, or `internal/harness`.
- **Never:** Import `internal/openspec` from `internal/contextpack`, bypass `MaxBytes` budget limits, or modify files outside the owned change scope.

## Non-Goals

- Modifying `cmd/ctx`, `internal/api`, `internal/store`, `internal/harness`, `internal/jobs`, or `openspec/architecture.yaml`.
- Generating full C4 L2/L3 diagrams or SVG output.
