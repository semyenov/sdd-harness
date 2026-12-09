# Tasks: ui-tooltips

- [x] 1. Upgrade `#tg-tooltip` CSS and JS in `internal/api/ui/input.css` and `internal/api/templates/ui_enhance.js` (inverted high-contrast theme, pointer arrow, `data-tooltip-kbd` chips, 120ms hover delay with instant group-switch, viewport clamping/flip, and automatic `title` -> `data-tooltip` promotion)
- [x] 2. Add `data-tooltip` and `data-tooltip-kbd` across `internal/api/views/` (`nav.templ`, `card.templ`, `agents.templ`, `tasks.templ`, `layout.templ`)
- [x] 3. Add `data-tooltip` across all HTML templates (`architecture.html`, `inbox.html`, `proposals.html`, `specs.html`, `events.html`, `team.html`, `action_page.html`, `review_page.html`, `spec_detail.html`, `thread.html`)
- [x] 4. Add/update automated tests in `internal/api/` and verify `make check` + `ctx agent arch check --dir .`
