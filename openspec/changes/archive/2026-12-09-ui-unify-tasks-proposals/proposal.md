# Proposal: ui-unify-tasks-proposals

## Why

A side-by-side audit of `/tasks` vs `/proposals` and `/t/{id}` vs `/proposals/{id}` revealed 5 remaining visual/structural inconsistencies:
- `/tasks` tabs still use `py-1.5` instead of `h-8` and lack `data-tooltip`.
- `/proposals` still uses the old `border-dashed` empty state instead of the clean centered zero-state.
- `/proposals/{id}` renders a duplicate `← Все предложения` breadcrumb inside `<header>` even though the fixed top `ContentHeader` already provides breadcrumbs.
- `/t/{id}` sidebar passport ("Сводка задачи") lacks the `Скопировать ссылку` button and uses `mb-3` vs `mb-2.5` on `/proposals/{id}`.

## What Changes

- Unify `/tasks` (`tasks.templ`) filter tabs and clear-search button to `h-8` with `data-tooltip` attributes.
- Replace `/proposals` (`proposals.html`) `border-dashed` empty state with the unified centered zero-state.
- Remove the duplicate `← Все предложения` breadcrumb row from `proposal_detail.html` `<header>`.
- Unify `thread.html` sidebar passport spacing (`pb-2.5 mb-2.5 border-b border-border`) and add the `Скопировать ссылку` button matching `proposal_detail.html` and `spec_detail.html`.

## Non-Goals

- No backend route, API, or database changes.
