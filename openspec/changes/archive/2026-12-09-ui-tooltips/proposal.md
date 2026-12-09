# Proposal: ui-tooltips

## Why

CTX Hub currently has a basic `#tg-tooltip` layer used mainly on `.tg-copyable` elements and two header buttons, while many interactive controls, status/gate badges, sidebar links, C4 diagram buttons, and timestamps either have no tooltip or fall back to slow, unstyled native browser `title` tooltips. Adding a cohesive, high-contrast tooltip design (with pointer arrow, keyboard shortcut `<kbd>` badges, subtle hover delay, and viewport auto-flip) and applying it consistently across all pages makes the interface immediately self-documenting.

## What Changes

- Upgrade the global `#tg-tooltip` floating layer in `internal/api/ui/input.css` and `internal/api/templates/ui_enhance.js`:
  - High-contrast warm dark surface in light mode and elevated bordered surface in dark mode, subtle pointer arrow, soft shadow, smooth scale+fade animation, and a 120ms hover delay to prevent accidental flicker while moving the pointer.
  - Support optional keyboard shortcut pills via `data-tooltip-kbd` (e.g., `g i`, `Ctrl+K`) rendered inside the tooltip alongside the label.
  - Automatic viewport boundary clamping and top/bottom flip (`data-tooltip-pos="top|bottom"`).
- Expand `data-tooltip` coverage across all CTX Hub pages:
  - Sidebar navigation links (with `data-tooltip-kbd` shortcuts), sidebar logout button, and header controls (search, theme toggle, refresh, live agents badge).
  - Gate level badges (`L0`, `L1`, `L2`, `L3`) explaining the meaning of each gate, status pills, `/agents` progress bars, `/architecture` C4 zoom/fit controls, filter tabs, and action buttons.
  - Replace remaining native `title="..."` attributes on interactive UI elements with `data-tooltip="..."` (or automatically upgrade `title` in `ui_enhance.js` on hover so native OS tooltips never clash with `#tg-tooltip`).

## Non-Goals

- No Node.js, npm, or third-party tooltip JS bundles (pure CSS + vanilla JS in `ui_enhance.js`, strict CSP compliant).
- No changes to database schema, REST API, or ACL logic.
