# Tasks: ui-detail-polish

- [x] 1. Add `GET /proposals/{id}` handler, `internal/api/templates/proposal_detail.html`, and links from `/proposals` (`proposals.html`)
- [x] 2. Restyle `#decision-receipt` in `action_page.html` as a chat-style message entry
- [x] 3. Refine `.tg-body` Markdown heading hierarchy & neutral inline `<code>` chips in `input.css`, hide duplicate `h1:first-child` in `thread.html`, and unify the "Активные агенты" sidebar card in `thread.html`
- [x] 4. Add/update unit tests in `internal/api/` and pass `make check` + `ctx agent arch check --dir .`
