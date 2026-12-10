# Proposal: Data Model Wave 3 -- Remove Cyclic FKs and pinned_uris_json

## Problem

1. `proposals` and `tasks` have a cyclic foreign key: `proposals.task_uuid -> tasks(id)` and `tasks.source_proposal_id -> proposals(id)`. Maintaining both sides duplicates the 1:1 link and complicates migrations and writes.
2. `task_messages` and `action_pages` have a cyclic foreign key: `action_pages.parent_message_id -> task_messages(id)` and `task_messages.action_page_id -> action_pages(id)`. Keeping both sides duplicates the link.
3. `tasks.pinned_uris_json` duplicates the normalized `task_material_pins` table, creating two sources of truth for pinned materials.

## Proposed Solution

Implement Wave 3 (final cleanup) of data model simplification:

1. **Break `proposals <-> tasks` cycle:** keep `proposals.task_uuid` (with `idx_proposals_task_uuid`), backfill any missing `proposals.task_uuid` from `tasks.source_proposal_id`, and drop `tasks.source_proposal_id` and `uq_tasks_source_proposal_id`. Read and write the link through `proposals.task_uuid` in `internal/store/` (preserving `Task.SourceProposalID` in Go structs via `LEFT JOIN proposals` / `proposals.task_uuid` for API compatibility).
2. **Break `task_messages <-> action_pages` cycle:** keep `action_pages.parent_message_id` (indexed by `idx_action_pages_parent_msg` from Wave 1), backfill any missing `action_pages.parent_message_id` from `task_messages.action_page_id`, and drop `task_messages.action_page_id`. Read and write `ActionPageID` via `action_pages.parent_message_id`.
3. **Deduplicate task pins:** backfill any `tasks.pinned_uris_json` entries missing from `task_material_pins`, and drop `tasks.pinned_uris_json`. Read and write pins exclusively through `task_material_pins`.

## Non-Goals

- Breaking HTTP API JSON contracts (`Task.SourceProposalID`, `Task.PinnedURIs`, `TaskMessage.ActionPageID` remain populated in Go/JSON responses from the canonical tables).
- Changing `MemoryStore` external behavior.
