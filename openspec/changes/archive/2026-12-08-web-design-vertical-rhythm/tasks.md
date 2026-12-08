# Tasks: web-design-vertical-rhythm

## Phase 1: CSS Design Tokens, Grid Alignment, and Rhythm Calibration

- [x] **1.1 Add 4px/8px spacing tokens and align grid/reading rhythm in `styles.css`**
  - Add `--space-1` (`4px`) through `--space-8` (`32px`) tokens in `:root`.
  - Align `main.tg-shell` (`max-width: 1240px; padding: var(--space-5) var(--space-5) 80px;`) with `.tg-topnav` (`1240px`, `20px` inline padding), keep `.tg-split` reading columns (`minmax(0, 1fr) minmax(268px, 300px)`) and `max-width: 72ch` for prose/subtitles.
  - Apply `--space-*` tokens across `.tg-page-head`, `.tg-filters-stack`, `.tg-mail-list`, `.tg-agents-cards`, `.tg-inbox-zone + .tg-inbox-zone`, `.tg-body` (`h2`, `h3`, `p`, `.tg-codeblock`), and `.tg-kv`.
  - Calibrate compact list page heading `.tg-page-head h1.tg-title`, toolbar controls (`36px` for `.tg-tabs`, `.tg-search-bar input.tg-input`, `.tg-btn.tg-btn-search`; `28px` for `.tg-chip`), calm editorial hover on `.tg-mail-item:hover` (`var(--shadow-sm)`), remove duplicate `.tg-agent-actions` rule, add `.tg-event-target-link`, and sync `.tg-aside { top: 68px; }`, `html { scroll-padding-top: 72px; }`, and `main.tg-shell:has(.tg-action-dock) { padding-bottom: 96px; }`.

## Phase 2: List Page Templates Cleanup

- [x] **2.1 Deduplicate user identity in `.tg-kicker` and remove inline styles**
  - Remove duplicate `ActorName (<code>ActorID</code>)` and `.tg-sep` from `.tg-kicker` in `inbox.html`, `tasks.html`, `agents.html`, `proposals.html`, `specs.html`, `events.html`, and `team.html`.
  - Preserve `<span id="inbox-selection-kicker">` and all `hx-select-oob` anchors in `inbox.html`.
  - Replace all remaining inline `style="..."` attributes in `events.html` with pure CSS classes (`.tg-btn-search`, `.tg-mt-4`, `.tg-mt-10`, `.tg-event-target-link`).

## Phase 3: Automated Tests and Verification

- [x] **3.1 Add automated tests covering all OpenSpec scenarios**
  - Add tests in `internal/api/editorial_ui_test.go` verifying `:root` spacing tokens, `main.tg-shell` / `.tg-topnav` `1240px` alignment, `.tg-split` and `72ch` reading width, `36px`/`28px` toolbar control heights, calm `.tg-mail-item:hover`, single `.tg-agent-actions` rule, reading-page sticky/dock calibration (`top: 68px`, `scroll-padding-top: 72px`, `padding-bottom: 96px`), deduplicated `.tg-kicker` across all 7 list pages with preserved `#inbox-selection-kicker`, and absence of inline `style="..."`, external URLs, and `data:image/`.
- [x] **3.2 Run full verification suite**
  - Run `go test -race ./...` and `go vet ./...` and confirm zero failures.
