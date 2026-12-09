# Proposal: ui-detail-polish

## Why

1. `/proposals` currently expands proposal bodies inline instead of having a dedicated 2-column detail page (`/proposals/{id}`) matching `/t/{id}` and `/s/{slug}`.
2. `#decision-receipt` ("Итог решения") on `/p/{id}` (`action_page.html`) still looks like a stiff form box rather than a conversational chat entry matching `/t/{id}`.
3. Markdown rendering (`.tg-body`) uses bright terracotta inline `<code>` chips and mismatched heading scales, and expanded document bodies on `/t/{id}` duplicate the card title via `h1:first-child`.
4. The "Активные агенты" sidebar card on `/t/{id}` (`thread.html`) uses loud orange pills (`0/6`) and stacked duplicate branch/worktree chips that clash with "Сводка задачи".

## What Changes

- Add a dedicated SSR detail route `GET /proposals/{id}` (`internal/api/templates/proposal_detail.html`) with the unified 2-column layout (full Markdown body + TOC on left, Passport sidebar with status, kind, author, SHA-256, Approve/Reject actions, and related task/action page links on right), and link proposal titles on `/proposals` to `/proposals/{id}`.
- Restyle `#decision-receipt` in `action_page.html` as a chat-style message entry (avatar + responder name + status pill + timestamp + clean message bubble + bottom navigation action).
- Refine `.tg-body` in `internal/api/ui/input.css` (neutral `bg-surface text-text-strong border-border/70` inline `<code>` chips, balanced `h1`/`h2`/`h3` scale) and hide redundant first `h1` inside expanded thread documents (`thread.html`).
- Unify the "Активные агенты" sidebar card in `thread.html` to match the calm key-value layout of "Сводка задачи".

## Non-Goals

- No database schema changes, no Node.js tooling, no breaking API changes.
