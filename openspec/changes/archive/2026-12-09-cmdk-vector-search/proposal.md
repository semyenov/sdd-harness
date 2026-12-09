# Proposal: cmdk-vector-search

## Problem
The global command palette (`Cmd+K` / `/api/v1/ui/search`) currently performs only exact substring matching against PostgreSQL records (tasks, proposals, specs, runs). When team members search by concept, symptom, or architectural topic rather than an exact title or slug, relevant knowledge stored in OpenViking (`viking://`) is missed.

## Proposed Change
Extend `/api/v1/ui/search` and the `Cmd+K` command palette to run semantic/vector search against OpenViking (`viking://`) alongside existing exact substring matching:
- Execute PostgreSQL substring search and OpenViking semantic search concurrently with a tight per-request timeout (e.g., 300ms) so `Cmd+K` stays responsive.
- Merge, deduplicate, and group results in the palette (e.g., Exact Matches vs. Semantic Context from `viking://`).
- Degrade gracefully to exact substring results if OpenViking is unavailable or times out.
- Enforce existing project/tenant visibility and PII/governance boundaries on returned snippets.

## Non-Goals
- Replacing exact substring search or changing PostgreSQL full-text indexing.
- Allowing `Cmd+K` to write or mutate `viking://` resources.
