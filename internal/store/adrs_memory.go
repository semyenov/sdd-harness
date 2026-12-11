package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func normalizeMemoryADRID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if parsed, err := uuid.Parse(trimmed); err == nil {
		return parsed.String()
	}
	return trimmed
}

func adrSourceKey(projectID, repoName, sourcePath string) string {
	return projectID + "\x00" + repoName + "\x00" + sourcePath
}

func adrLinkKey(fromID, toID string, kind contracts.ADRLinkKind) string {
	return fromID + "\x00" + toID + "\x00" + string(kind)
}

func cloneADR(a contracts.ADR) contracts.ADR {
	out := a
	if a.ADRNumber != nil {
		v := *a.ADRNumber
		out.ADRNumber = &v
	}
	if a.ValidFrom != nil {
		v := *a.ValidFrom
		out.ValidFrom = &v
	}
	if a.ValidUntil != nil {
		v := *a.ValidUntil
		out.ValidUntil = &v
	}
	out.AffectsC4 = slices.Clone(a.AffectsC4)
	if out.AffectsC4 == nil {
		out.AffectsC4 = []string{}
	}
	out.EvidenceRefs = slices.Clone(a.EvidenceRefs)
	if out.EvidenceRefs == nil {
		out.EvidenceRefs = []contracts.ADREvidenceRef{}
	}
	out.DiagramRefs = slices.Clone(a.DiagramRefs)
	if out.DiagramRefs == nil {
		out.DiagramRefs = []string{}
	}
	out.ParseWarnings = slices.Clone(a.ParseWarnings)
	if out.ParseWarnings == nil {
		out.ParseWarnings = []contracts.ADRParseWarning{}
	}
	return out
}

func (m *MemoryStore) UpsertADR(_ context.Context, in contracts.ADRUpsertInput) (*contracts.ADR, bool, error) {
	if err := in.Validate(); err != nil {
		return nil, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.adrs == nil {
		m.adrs = make(map[string]contracts.ADR)
	}
	if m.adrBySource == nil {
		m.adrBySource = make(map[string]string)
	}
	now := time.Now().UTC()
	sha := strings.TrimSpace(in.CurrentSHA256)
	if sha == "" {
		sha = HashBytes([]byte(in.BodyMD))
	}
	key := adrSourceKey(strings.TrimSpace(in.ProjectID), strings.TrimSpace(in.RepoName), strings.TrimSpace(in.SourcePath))
	if existingID, ok := m.adrBySource[key]; ok {
		cur := m.adrs[existingID]
		changed := cur.CurrentSHA256 != sha || cur.Title != in.Title || cur.Status != in.Status || cur.Scope != in.Scope
		cur.Scope = in.Scope
		cur.ADRNumber = in.ADRNumber
		cur.TicketKey = strings.TrimSpace(in.TicketKey)
		cur.Title = strings.TrimSpace(in.Title)
		cur.Status = in.Status
		cur.BodyMD = in.BodyMD
		cur.AffectsC4 = slices.Clone(in.AffectsC4)
		cur.EvidenceRefs = slices.Clone(in.EvidenceRefs)
		cur.DiagramRefs = slices.Clone(in.DiagramRefs)
		cur.ParseWarnings = slices.Clone(in.ParseWarnings)
		cur.SourceMaterialID = strings.TrimSpace(in.SourceMaterialID)
		if in.ValidFrom != nil {
			v := in.ValidFrom.UTC()
			cur.ValidFrom = &v
		}
		if in.ValidUntil != nil {
			v := in.ValidUntil.UTC()
			cur.ValidUntil = &v
		}
		if sb := strings.TrimSpace(in.SupersededBy); sb != "" {
			cur.SupersededBy = sb
		}
		if cur.CurrentSHA256 != sha {
			cur.CurrentSHA256 = sha
			cur.Revision++
		}
		if changed {
			cur.UpdatedAt = now
		}
		m.adrs[existingID] = cloneADR(cur)
		res := cloneADR(m.adrs[existingID])
		return &res, false, nil
	}

	validFrom := now
	if in.ValidFrom != nil {
		validFrom = in.ValidFrom.UTC()
	}
	var validUntil *time.Time
	if in.ValidUntil != nil {
		v := in.ValidUntil.UTC()
		validUntil = &v
	}
	id := uuid.NewString()
	rec := cloneADR(contracts.ADR{
		ID:               id,
		ProjectID:        strings.TrimSpace(in.ProjectID),
		Scope:            in.Scope,
		RepoName:         strings.TrimSpace(in.RepoName),
		SourcePath:       strings.TrimSpace(in.SourcePath),
		ADRNumber:        in.ADRNumber,
		TicketKey:        strings.TrimSpace(in.TicketKey),
		Title:            strings.TrimSpace(in.Title),
		Status:           in.Status,
		BodyMD:           in.BodyMD,
		AffectsC4:        in.AffectsC4,
		EvidenceRefs:     in.EvidenceRefs,
		DiagramRefs:      in.DiagramRefs,
		ParseWarnings:    in.ParseWarnings,
		SourceMaterialID: strings.TrimSpace(in.SourceMaterialID),
		CurrentSHA256:    sha,
		ApprovedSHA256:   "",
		Revision:         1,
		ValidFrom:        &validFrom,
		ValidUntil:       validUntil,
		SupersededBy:     strings.TrimSpace(in.SupersededBy),
		CreatedAt:        now,
		UpdatedAt:        now,
	})
	m.adrs[id] = rec
	m.adrBySource[key] = id
	res := cloneADR(rec)
	return &res, true, nil
}

func (m *MemoryStore) GetADR(_ context.Context, id string) (*contracts.ADR, error) {
	id = normalizeMemoryADRID(id)
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.adrs[id]
	if !ok {
		return nil, ErrNotFound
	}
	res := cloneADR(rec)
	out, in := m.listADRLinksLocked(id)
	res.OutgoingLinks = out
	res.IncomingLinks = in
	return &res, nil
}

func (m *MemoryStore) GetADRBySource(_ context.Context, projectID, repoName, sourcePath string) (*contracts.ADR, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.adrBySource[adrSourceKey(projectID, repoName, sourcePath)]
	if !ok {
		return nil, ErrNotFound
	}
	rec := cloneADR(m.adrs[id])
	out, in := m.listADRLinksLocked(id)
	rec.OutgoingLinks = out
	rec.IncomingLinks = in
	return &rec, nil
}

func (m *MemoryStore) ListADRs(_ context.Context, filter contracts.ADRFilter) ([]contracts.ADR, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	q := strings.ToLower(strings.TrimSpace(filter.Query))
	out := make([]contracts.ADR, 0, len(m.adrs))
	for _, rec := range m.adrs {
		if filter.ProjectID != "" && rec.ProjectID != filter.ProjectID {
			continue
		}
		if filter.Scope != "" && rec.Scope != filter.Scope {
			continue
		}
		if filter.RepoName != "" && rec.RepoName != filter.RepoName {
			continue
		}
		if filter.Status != "" && rec.Status != filter.Status {
			continue
		}
		if filter.TicketKey != "" && rec.TicketKey != filter.TicketKey {
			continue
		}
		if filter.C4Ref != "" && !slices.Contains(rec.AffectsC4, filter.C4Ref) {
			continue
		}
		if q != "" {
			hay := strings.ToLower(rec.Title + " " + rec.BodyMD + " " + rec.SourcePath + " " + rec.TicketKey)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, cloneADR(rec))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return out[i].ID < out[j].ID
	})
	if filter.Limit > 0 && len(out) > filter.Limit {
		out = out[:filter.Limit]
	}
	return out, nil
}

func (m *MemoryStore) ApproveADR(_ context.Context, id string) (*contracts.ADR, error) {
	id = normalizeMemoryADRID(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.adrs[id]
	if !ok {
		return nil, ErrNotFound
	}
	rec.ApprovedSHA256 = rec.CurrentSHA256
	rec.UpdatedAt = time.Now().UTC()
	m.adrs[id] = rec
	res := cloneADR(rec)
	return &res, nil
}

// SupersedeADR marks oldID as superseded by newID at supersededAt (valid_until).
func (m *MemoryStore) SupersedeADR(_ context.Context, oldID, newID string, supersededAt time.Time) (*contracts.ADR, error) {
	oldID = normalizeMemoryADRID(oldID)
	newID = normalizeMemoryADRID(newID)
	if oldID == newID {
		return nil, errors.New("cannot supersede an ADR with itself")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	oldRec, ok := m.adrs[oldID]
	if !ok {
		return nil, ErrNotFound
	}
	newRec, ok := m.adrs[newID]
	if !ok {
		return nil, ErrNotFound
	}
	if oldRec.ProjectID != newRec.ProjectID {
		return nil, errors.New("cannot supersede ADR across different projects")
	}
	ts := supersededAt.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	oldRec.Status = contracts.ADRStatusSuperseded
	oldRec.ValidUntil = &ts
	oldRec.SupersededBy = newID
	oldRec.UpdatedAt = time.Now().UTC()
	m.adrs[oldID] = cloneADR(oldRec)
	res := cloneADR(m.adrs[oldID])
	return &res, nil
}

func (m *MemoryStore) CreateADRLink(_ context.Context, fromID, toID string, kind contracts.ADRLinkKind) (*contracts.ADRLink, error) {
	if !contracts.ValidADRLinkKind(kind) {
		return nil, fmt.Errorf("invalid adr link kind %q", kind)
	}
	fromID = normalizeMemoryADRID(fromID)
	toID = normalizeMemoryADRID(toID)
	if fromID == toID {
		return nil, errors.New("self-link is not allowed")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	fromRec, ok := m.adrs[fromID]
	if !ok {
		return nil, ErrNotFound
	}
	toRec, ok := m.adrs[toID]
	if !ok {
		return nil, ErrNotFound
	}
	if fromRec.ProjectID != toRec.ProjectID {
		return nil, errors.New("cannot link ADRs across different projects")
	}
	if m.adrLinks == nil {
		m.adrLinks = make(map[string]contracts.ADRLink)
	}
	link := contracts.ADRLink{
		FromADRID: fromID,
		ToADRID:   toID,
		Kind:      kind,
		CreatedAt: time.Now().UTC(),
	}
	m.adrLinks[adrLinkKey(fromID, toID, kind)] = link
	return &link, nil
}

func (m *MemoryStore) DeleteADRLink(_ context.Context, fromID, toID string, kind contracts.ADRLinkKind) (bool, error) {
	fromID = normalizeMemoryADRID(fromID)
	toID = normalizeMemoryADRID(toID)
	m.mu.Lock()
	defer m.mu.Unlock()
	k := adrLinkKey(fromID, toID, kind)
	if _, ok := m.adrLinks[k]; !ok {
		return false, nil
	}
	delete(m.adrLinks, k)
	return true, nil
}

func (m *MemoryStore) ListADRLinks(_ context.Context, adrID string) ([]contracts.ADRLink, []contracts.ADRLink, error) {
	adrID = normalizeMemoryADRID(adrID)
	m.mu.RLock()
	defer m.mu.RUnlock()
	out, in := m.listADRLinksLocked(adrID)
	return out, in, nil
}

func (m *MemoryStore) listADRLinksLocked(adrID string) ([]contracts.ADRLink, []contracts.ADRLink) {
	out := make([]contracts.ADRLink, 0)
	in := make([]contracts.ADRLink, 0)
	for _, l := range m.adrLinks {
		if l.FromADRID == adrID {
			out = append(out, l)
		}
		if l.ToADRID == adrID {
			in = append(in, l)
		}
	}
	return out, in
}
