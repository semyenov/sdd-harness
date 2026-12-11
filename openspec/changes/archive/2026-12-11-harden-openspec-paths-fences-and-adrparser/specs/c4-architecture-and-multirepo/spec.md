# Capability: c4-architecture-and-multirepo

## ADDED Requirements

### Requirement: Hardened ADR Parser Frontmatter, Fence Tracking, Number Drift, Evidence Filtering, and Memoized Globs
`internal/adrparser/parser.go` MUST harden brownfield ADR parsing with the following deterministic guarantees:
- YAML frontmatter parsing MUST scan line-by-line requiring an exact `---` closing delimiter line, MUST treat empty frontmatter (`---\n---`) as a valid empty metadata block without swallowing Markdown prose, and MUST NOT close frontmatter on non-delimiter lines such as `---foo` or `----`.
- `parseKeyValueMetadata` and `extractLinks` MUST track CommonMark fenced code blocks (backtick and tilde fences, including nested longer fences) and ignore lines inside fences.
- `parseKeyValueMetadata` MUST preserve the first-seen Tier 2 metadata value for `Status`, `Scope`, and `TicketKey` so later tables or bullet lists in the document body cannot overwrite header metadata.
- `reH1Num` MUST match only a leading ADR number (`^(?:adr[-_\s#]*)?0*([0-9]+)\b`) or an explicit `ADR` token (`\badr[-_\s#]+0*([0-9]+)\b`) so incidental numbers in H1 headings (such as `# Use PostgreSQL 17`) do not trigger false `number_drift` warnings.
- `classifyEvidenceURL` MUST require an explicit external URL scheme (`http://`, `https://`, or `mailto:`) so relative documentation links (such as `./docs/email-notifications.md` or `./teams/core.md`) are never classified as external `evidence_refs`.
- `matchSegments` MUST memoize recursion with a `[2]int` DP cache keyed by `(patIdx, nameIdx)` so multi-`**` discovery globs run in polynomial time.

#### Scenario: Line-by-line YAML frontmatter handles empty blocks and ignores non-delimiter lines
- **GIVEN** an ADR starting with empty frontmatter `---\n---\n# ADR-0001: Empty FM\n` and another ADR containing a YAML value line `---foo` before the true closing `---` line
- **WHEN** `ParseBytes` parses both documents
- **THEN** the empty frontmatter document succeeds with no `malformed_frontmatter` warning and preserves `# ADR-0001: Empty FM` as the H1 title
- **AND** the second document does not prematurely terminate frontmatter at `---foo` and parses all frontmatter fields up to the exact `---` closing line

#### Scenario: Fenced code blocks are skipped for Tier 2 metadata and link extraction
- **GIVEN** an ADR without frontmatter containing a fenced code block with `- Status: rejected`, `[Fake Jira](https://jira.example.local/browse/FAKE-1)`, and `[Fake Diagram](./fake.mmd)` alongside real header metadata `| Status | Accepted |`
- **WHEN** `ParseBytes` parses the document
- **THEN** `Status` is `accepted`, `EvidenceRefs` does not contain `FAKE-1`, and `DiagramRefs` does not contain `./fake.mmd`

#### Scenario: Body tables and bullets do not overwrite first-seen Tier 2 metadata
- **GIVEN** an ADR without frontmatter whose header metadata table sets `Status: Accepted`, `Scope: platform`, and `Ticket: CORE-10`, followed later in the body by a comparison table containing `| Status | Rejected |`, `| Scope | service |`, and `| Ticket | OTHER-99 |`
- **WHEN** `ParseBytes` parses the document
- **THEN** `Status` remains `accepted`, `Scope` remains `platform`, and `TicketKey` remains `"CORE-10"`

#### Scenario: Incidental numbers in H1 headings do not trigger false number_drift warnings
- **GIVEN** a file named `docs/adr/0001-use-pg17.md` with H1 heading `# Use PostgreSQL 17` and another file named `docs/adr/0005-cache.md` with H1 heading `# ADR-0007: Redis Cache`
- **WHEN** `ParseBytes` parses both files
- **THEN** `0001-use-pg17.md` produces zero `number_drift` warnings and sets `ADRNumber` to `1`
- **AND** `0005-cache.md` continues to emit a `number_drift` warning (`5` vs `7`)

#### Scenario: Relative documentation links are excluded from external evidence_refs
- **GIVEN** an ADR body referencing relative links `[Email Guide](./docs/email-notifications.md)`, `[Core Team](./teams/core.md)`, and `[Confluence Setup](../confluence/guide.md)` alongside external links `[Mail](mailto:adr-notice)` and `[Ticket](https://jira.example.local/browse/ARCH-7)`
- **WHEN** `ParseBytes` parses the document
- **THEN** `EvidenceRefs` contains only the `mailto:` (`email`) and `https://` (`jira`) links and excludes all relative documentation links

#### Scenario: Multi-double-star ADR discovery globs run in polynomial time via DP memoization
- **GIVEN** a discovery pattern `"**/**/**/**/**/**/**/**/adr/**/*.md"` and a deep non-matching path of 30 segments
- **WHEN** `matchGlob` evaluates the pattern against the path
- **THEN** it returns `false` in polynomial time without exponential backtracking
