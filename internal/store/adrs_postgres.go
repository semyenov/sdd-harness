package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func parseADRUUID(raw string) (string, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", ErrNotFound
	}
	return parsed.String(), nil
}

func parseADRUUIDOptional(raw string) (string, bool) {
	parsed, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", false
	}
	return parsed.String(), true
}

func marshalJSONOrDefault(v any, def string) ([]byte, error) {
	if v == nil {
		return []byte(def), nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if string(b) == "null" {
		return []byte(def), nil
	}
	return b, nil
}

func scanADRRow(row pgx.Row) (*contracts.ADR, error) {
	var (
		rec          contracts.ADR
		scope        string
		status       string
		adrNum       *int
		ticketKey    *string
		sourceMatID  *string
		validFrom    *time.Time
		validUntil   *time.Time
		supersededBy *string
		affectsRaw   []byte
		evidenceRaw  []byte
		diagramRaw   []byte
		warningsRaw  []byte
	)
	err := row.Scan(
		&rec.ID,
		&rec.ProjectID,
		&scope,
		&rec.RepoName,
		&rec.SourcePath,
		&adrNum,
		&ticketKey,
		&rec.Title,
		&status,
		&rec.BodyMD,
		&affectsRaw,
		&evidenceRaw,
		&diagramRaw,
		&warningsRaw,
		&sourceMatID,
		&rec.CurrentSHA256,
		&rec.ApprovedSHA256,
		&rec.Revision,
		&validFrom,
		&validUntil,
		&supersededBy,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rec.Scope = contracts.ADRScope(scope)
	rec.Status = contracts.ADRStatus(status)
	rec.ADRNumber = adrNum
	rec.ValidFrom = validFrom
	rec.ValidUntil = validUntil
	if supersededBy != nil {
		rec.SupersededBy = *supersededBy
	}
	if ticketKey != nil {
		rec.TicketKey = *ticketKey
	}
	if sourceMatID != nil {
		rec.SourceMaterialID = *sourceMatID
	}
	rec.AffectsC4 = []string{}
	if len(affectsRaw) > 0 {
		_ = json.Unmarshal(affectsRaw, &rec.AffectsC4)
	}
	rec.EvidenceRefs = []contracts.ADREvidenceRef{}
	if len(evidenceRaw) > 0 {
		_ = json.Unmarshal(evidenceRaw, &rec.EvidenceRefs)
	}
	rec.DiagramRefs = []string{}
	if len(diagramRaw) > 0 {
		_ = json.Unmarshal(diagramRaw, &rec.DiagramRefs)
	}
	rec.ParseWarnings = []contracts.ADRParseWarning{}
	if len(warningsRaw) > 0 {
		_ = json.Unmarshal(warningsRaw, &rec.ParseWarnings)
	}
	return &rec, nil
}

const adrSelectCols = `id::text, project_id, scope, repo_name, source_path, adr_number, ticket_key,
	title, status, body_md, affects_c4, evidence_refs, diagram_refs, parse_warnings,
	source_material_id, current_sha256, approved_sha256, revision,
	valid_from, valid_until, superseded_by::text, created_at, updated_at`

func (p *PGStore) UpsertADR(ctx context.Context, in contracts.ADRUpsertInput) (*contracts.ADR, bool, error) {
	if err := in.Validate(); err != nil {
		return nil, false, err
	}
	sha := strings.TrimSpace(in.CurrentSHA256)
	if sha == "" {
		sha = HashBytes([]byte(in.BodyMD))
	}
	affectsJSON, err := marshalJSONOrDefault(in.AffectsC4, "[]")
	if err != nil {
		return nil, false, err
	}
	evidenceJSON, err := marshalJSONOrDefault(in.EvidenceRefs, "[]")
	if err != nil {
		return nil, false, err
	}
	diagramJSON, err := marshalJSONOrDefault(in.DiagramRefs, "[]")
	if err != nil {
		return nil, false, err
	}
	warningsJSON, err := marshalJSONOrDefault(in.ParseWarnings, "[]")
	if err != nil {
		return nil, false, err
	}
	var ticketPtr *string
	if t := strings.TrimSpace(in.TicketKey); t != "" {
		ticketPtr = &t
	}
	var matPtr *string
	if m := strings.TrimSpace(in.SourceMaterialID); m != "" {
		matPtr = &m
	}
	var supersededByPtr *string
	if sb := strings.TrimSpace(in.SupersededBy); sb != "" {
		supersededByPtr = &sb
	}

	const q = `
INSERT INTO adrs (
	project_id, scope, repo_name, source_path, adr_number, ticket_key,
	title, status, body_md, affects_c4, evidence_refs, diagram_refs, parse_warnings,
	source_material_id, current_sha256, valid_from, valid_until, superseded_by
) VALUES (
	$1, $2, $3, $4, $5, $6,
	$7, $8, $9, $10::jsonb, $11::jsonb, $12::jsonb, $13::jsonb,
	$14, $15, COALESCE($16, NOW()), $17, $18::uuid
)
ON CONFLICT (project_id, repo_name, source_path) DO UPDATE SET
	scope = EXCLUDED.scope,
	adr_number = EXCLUDED.adr_number,
	ticket_key = EXCLUDED.ticket_key,
	title = EXCLUDED.title,
	status = EXCLUDED.status,
	body_md = EXCLUDED.body_md,
	affects_c4 = EXCLUDED.affects_c4,
	evidence_refs = EXCLUDED.evidence_refs,
	diagram_refs = EXCLUDED.diagram_refs,
	parse_warnings = EXCLUDED.parse_warnings,
	source_material_id = EXCLUDED.source_material_id,
	revision = CASE WHEN adrs.current_sha256 <> EXCLUDED.current_sha256 THEN adrs.revision + 1 ELSE adrs.revision END,
	current_sha256 = EXCLUDED.current_sha256,
	valid_from = COALESCE($16, adrs.valid_from),
	valid_until = COALESCE($17, adrs.valid_until),
	superseded_by = COALESCE($18::uuid, adrs.superseded_by),
	updated_at = NOW()
RETURNING ` + adrSelectCols + `, (xmax = 0) AS inserted`

	var (
		rec          contracts.ADR
		scope        string
		status       string
		adrNum       *int
		ticketKey    *string
		sourceMatID  *string
		validFrom    *time.Time
		validUntil   *time.Time
		supersededBy *string
		affectsRaw   []byte
		evidenceRaw  []byte
		diagramRaw   []byte
		warningsRaw  []byte
		inserted     bool
	)
	err = p.pool.QueryRow(ctx, q,
		strings.TrimSpace(in.ProjectID),
		string(in.Scope),
		strings.TrimSpace(in.RepoName),
		strings.TrimSpace(in.SourcePath),
		in.ADRNumber,
		ticketPtr,
		strings.TrimSpace(in.Title),
		string(in.Status),
		in.BodyMD,
		affectsJSON,
		evidenceJSON,
		diagramJSON,
		warningsJSON,
		matPtr,
		sha,
		in.ValidFrom,
		in.ValidUntil,
		supersededByPtr,
	).Scan(
		&rec.ID,
		&rec.ProjectID,
		&scope,
		&rec.RepoName,
		&rec.SourcePath,
		&adrNum,
		&ticketKey,
		&rec.Title,
		&status,
		&rec.BodyMD,
		&affectsRaw,
		&evidenceRaw,
		&diagramRaw,
		&warningsRaw,
		&sourceMatID,
		&rec.CurrentSHA256,
		&rec.ApprovedSHA256,
		&rec.Revision,
		&validFrom,
		&validUntil,
		&supersededBy,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&inserted,
	)
	if err != nil {
		return nil, false, err
	}
	rec.Scope = contracts.ADRScope(scope)
	rec.Status = contracts.ADRStatus(status)
	rec.ADRNumber = adrNum
	rec.ValidFrom = validFrom
	rec.ValidUntil = validUntil
	if supersededBy != nil {
		rec.SupersededBy = *supersededBy
	}
	if ticketKey != nil {
		rec.TicketKey = *ticketKey
	}
	if sourceMatID != nil {
		rec.SourceMaterialID = *sourceMatID
	}
	rec.AffectsC4 = []string{}
	_ = json.Unmarshal(affectsRaw, &rec.AffectsC4)
	rec.EvidenceRefs = []contracts.ADREvidenceRef{}
	_ = json.Unmarshal(evidenceRaw, &rec.EvidenceRefs)
	rec.DiagramRefs = []string{}
	_ = json.Unmarshal(diagramRaw, &rec.DiagramRefs)
	rec.ParseWarnings = []contracts.ADRParseWarning{}
	_ = json.Unmarshal(warningsRaw, &rec.ParseWarnings)
	return &rec, inserted, nil
}

func (p *PGStore) GetADR(ctx context.Context, id string) (*contracts.ADR, error) {
	uid, err := parseADRUUID(id)
	if err != nil {
		return nil, err
	}
	const q = `SELECT ` + adrSelectCols + ` FROM adrs WHERE id = $1::uuid`
	rec, err := scanADRRow(p.pool.QueryRow(ctx, q, uid))
	if err != nil {
		return nil, err
	}
	out, in, err := p.ListADRLinks(ctx, rec.ID)
	if err != nil {
		return nil, err
	}
	rec.OutgoingLinks = out
	rec.IncomingLinks = in
	return rec, nil
}

func (p *PGStore) GetADRBySource(ctx context.Context, projectID, repoName, sourcePath string) (*contracts.ADR, error) {
	const q = `SELECT ` + adrSelectCols + ` FROM adrs WHERE project_id = $1 AND repo_name = $2 AND source_path = $3`
	rec, err := scanADRRow(p.pool.QueryRow(ctx, q, projectID, repoName, sourcePath))
	if err != nil {
		return nil, err
	}
	out, in, err := p.ListADRLinks(ctx, rec.ID)
	if err != nil {
		return nil, err
	}
	rec.OutgoingLinks = out
	rec.IncomingLinks = in
	return rec, nil
}

func (p *PGStore) ListADRs(ctx context.Context, filter contracts.ADRFilter) ([]contracts.ADR, error) {
	var (
		clauses []string
		args    []any
	)
	addArg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if filter.ProjectID != "" {
		clauses = append(clauses, "project_id = "+addArg(filter.ProjectID))
	}
	if filter.Scope != "" {
		clauses = append(clauses, "scope = "+addArg(string(filter.Scope)))
	}
	if filter.RepoName != "" {
		clauses = append(clauses, "repo_name = "+addArg(filter.RepoName))
	}
	if filter.Status != "" {
		clauses = append(clauses, "status = "+addArg(string(filter.Status)))
	}
	if filter.TicketKey != "" {
		clauses = append(clauses, "ticket_key = "+addArg(filter.TicketKey))
	}
	if filter.C4Ref != "" {
		b, _ := json.Marshal([]string{filter.C4Ref})
		clauses = append(clauses, "affects_c4 @> "+addArg(string(b))+"::jsonb")
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		pArg := addArg("%" + escapeLikePattern(q) + "%")
		clauses = append(clauses, fmt.Sprintf(
			"(title ILIKE %s ESCAPE '\\' OR body_md ILIKE %s ESCAPE '\\' OR source_path ILIKE %s ESCAPE '\\' OR COALESCE(ticket_key, '') ILIKE %s ESCAPE '\\')",
			pArg, pArg, pArg, pArg,
		))
	}

	query := "SELECT " + adrSelectCols + " FROM adrs"
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY updated_at DESC, id ASC"
	if filter.Limit > 0 {
		query += " LIMIT " + addArg(filter.Limit)
	}

	rows, err := p.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]contracts.ADR, 0)
	for rows.Next() {
		rec, err := scanADRRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *rec)
	}
	return out, rows.Err()
}

func (p *PGStore) ApproveADR(ctx context.Context, id string) (*contracts.ADR, error) {
	uid, err := parseADRUUID(id)
	if err != nil {
		return nil, err
	}
	const q = `UPDATE adrs SET approved_sha256 = current_sha256, updated_at = NOW() WHERE id = $1::uuid RETURNING ` + adrSelectCols
	return scanADRRow(p.pool.QueryRow(ctx, q, uid))
}

// SupersedeADR marks oldID as superseded by newID at supersededAt (valid_until).
func (p *PGStore) SupersedeADR(ctx context.Context, oldID, newID string, supersededAt time.Time) (*contracts.ADR, error) {
	oldTrim := strings.TrimSpace(oldID)
	newTrim := strings.TrimSpace(newID)
	if oldTrim == newTrim {
		return nil, errors.New("cannot supersede an ADR with itself")
	}
	oldUUID, err := parseADRUUID(oldTrim)
	if err != nil {
		return nil, err
	}
	newUUID, err := parseADRUUID(newTrim)
	if err != nil {
		return nil, err
	}
	if oldUUID == newUUID {
		return nil, errors.New("cannot supersede an ADR with itself")
	}
	ts := supersededAt.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	const q = `
UPDATE adrs
SET status = 'superseded',
    valid_until = $2,
    superseded_by = $3::uuid,
    updated_at = NOW()
WHERE id = $1::uuid
  AND EXISTS (SELECT 1 FROM adrs n WHERE n.id = $3::uuid AND n.project_id = adrs.project_id)
RETURNING ` + adrSelectCols
	return scanADRRow(p.pool.QueryRow(ctx, q, oldUUID, ts, newUUID))
}

func (p *PGStore) CreateADRLink(ctx context.Context, fromID, toID string, kind contracts.ADRLinkKind) (*contracts.ADRLink, error) {
	if !contracts.ValidADRLinkKind(kind) {
		return nil, fmt.Errorf("invalid adr link kind %q", kind)
	}
	fromTrim := strings.TrimSpace(fromID)
	toTrim := strings.TrimSpace(toID)
	if fromTrim == toTrim {
		return nil, errors.New("self-link is not allowed")
	}
	fromUUID, err := parseADRUUID(fromTrim)
	if err != nil {
		return nil, err
	}
	toUUID, err := parseADRUUID(toTrim)
	if err != nil {
		return nil, err
	}
	if fromUUID == toUUID {
		return nil, errors.New("self-link is not allowed")
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	firstID, secondID := fromUUID, toUUID
	if firstID > secondID {
		firstID, secondID = secondID, firstID
	}
	var firstProject, secondProject string
	if err := tx.QueryRow(ctx, `SELECT project_id FROM adrs WHERE id = $1::uuid FOR SHARE`, firstID).Scan(&firstProject); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := tx.QueryRow(ctx, `SELECT project_id FROM adrs WHERE id = $1::uuid FOR SHARE`, secondID).Scan(&secondProject); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if firstProject != secondProject {
		return nil, errors.New("cannot link ADRs across different projects")
	}
	const q = `
INSERT INTO adr_links (from_adr_id, to_adr_id, kind)
VALUES ($1::uuid, $2::uuid, $3)
ON CONFLICT (from_adr_id, to_adr_id, kind) DO UPDATE SET kind = EXCLUDED.kind
RETURNING from_adr_id::text, to_adr_id::text, kind, created_at`
	var (
		link    contracts.ADRLink
		kindStr string
	)
	if err := tx.QueryRow(ctx, q, fromUUID, toUUID, string(kind)).Scan(
		&link.FromADRID, &link.ToADRID, &kindStr, &link.CreatedAt,
	); err != nil {
		if isForeignKeyViolation(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	link.Kind = contracts.ADRLinkKind(kindStr)
	return &link, nil
}

func (p *PGStore) DeleteADRLink(ctx context.Context, fromID, toID string, kind contracts.ADRLinkKind) (bool, error) {
	fromUUID, ok := parseADRUUIDOptional(fromID)
	if !ok {
		return false, nil
	}
	toUUID, ok := parseADRUUIDOptional(toID)
	if !ok {
		return false, nil
	}
	tag, err := p.pool.Exec(ctx,
		`DELETE FROM adr_links WHERE from_adr_id = $1::uuid AND to_adr_id = $2::uuid AND kind = $3`,
		fromUUID, toUUID, string(kind),
	)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (p *PGStore) ListADRLinks(ctx context.Context, adrID string) ([]contracts.ADRLink, []contracts.ADRLink, error) {
	uid, err := parseADRUUID(adrID)
	if err != nil {
		return []contracts.ADRLink{}, []contracts.ADRLink{}, nil
	}
	rows, err := p.pool.Query(ctx,
		`SELECT from_adr_id::text, to_adr_id::text, kind, created_at
		 FROM adr_links
		 WHERE from_adr_id = $1::uuid OR to_adr_id = $1::uuid
		 ORDER BY created_at ASC`,
		uid,
	)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	out := make([]contracts.ADRLink, 0)
	in := make([]contracts.ADRLink, 0)
	for rows.Next() {
		var (
			l       contracts.ADRLink
			kindStr string
		)
		if err := rows.Scan(&l.FromADRID, &l.ToADRID, &kindStr, &l.CreatedAt); err != nil {
			return nil, nil, err
		}
		l.Kind = contracts.ADRLinkKind(kindStr)
		if l.FromADRID == uid {
			out = append(out, l)
		}
		if l.ToADRID == uid {
			in = append(in, l)
		}
	}
	return out, in, rows.Err()
}
