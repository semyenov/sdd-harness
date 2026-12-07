package store

import (
	"context"
	"errors"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store/dbgen"
)

type PinnedMaterial struct {
	LatestSHA string `json:"latest_sha256"`
	ID        string `json:"id"`
	Title     string `json:"title"`
	SHA       string `json:"sha256"`
	Source    string `json:"source"`
	Version   string `json:"version"`
	Body      string `json:"body"`
}

func (m *MemoryStore) TaskPins(ctx context.Context, task string) ([]PinnedMaterial, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []PinnedMaterial{}
	for _, pin := range m.pins[task] {
		if shareable(m.materials[pin.ID]) {
			pin.LatestSHA = m.materials[pin.ID].BlobSHA256
			out = append(out, pin)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *MemoryStore) SetTaskPin(ctx context.Context, task, id, expected, next string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.pins[task]
	if p == nil {
		p = map[string]PinnedMaterial{}
		m.pins[task] = p
	}
	if p[id].SHA == next {
		return nil
	}
	if p[id].SHA != expected {
		return ErrConflict
	}
	if next == "" {
		delete(p, id)
		return nil
	}
	if _, ok := m.tasks[task]; !ok {
		return ErrNotFound
	}
	r, ok := m.materials[id]
	if !ok || !shareable(r) {
		return ErrNotFound
	}
	if r.BlobSHA256 != next {
		return ErrConflict
	}
	p[id] = PinnedMaterial{ID: r.ID, Title: r.Title, SHA: r.BlobSHA256, Source: r.ExternalKey, Version: r.SourceVersion, Body: r.BodyText}
	return nil
}

func (s *PGStore) TaskPins(ctx context.Context, task string) ([]PinnedMaterial, error) {
	taskID, err := uuid.Parse(task)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListTaskPins(ctx, taskID)
	if err != nil {
		return nil, err
	}
	out := make([]PinnedMaterial, 0, len(rows))
	for _, row := range rows {
		out = append(out, PinnedMaterial{
			LatestSHA: row.LatestSha,
			ID:        row.ID,
			Title:     row.Title,
			SHA:       row.Sha,
			Source:    row.Source,
			Version:   row.Version,
			Body:      row.Body,
		})
	}
	return out, nil
}

func (s *PGStore) SetTaskPin(ctx context.Context, task, id, expected, next string) error {
	taskID, err := uuid.Parse(task)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	locked, err := q.LockShareableMaterial(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if locked.CurrentVersionID == nil {
		return ErrNotFound
	}
	old, err := q.GetTaskPinSHA(ctx, dbgen.GetTaskPinSHAParams{TaskID: taskID, MaterialID: id})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err != nil {
		old = ""
	}
	if old == next {
		return nil
	}
	if old != expected {
		return ErrConflict
	}
	switch next {
	case "":
		err = q.DeleteTaskPin(ctx, dbgen.DeleteTaskPinParams{TaskID: taskID, MaterialID: id})
	case locked.BlobSha256:
		err = q.UpsertTaskPin(ctx, dbgen.UpsertTaskPinParams{TaskID: taskID, MaterialID: id, VersionID: *locked.CurrentVersionID})
	default:
		return ErrConflict
	}
	if err != nil {
		if isForeignKeyViolation(err) {
			return ErrNotFound
		}
		return err
	}
	return tx.Commit(ctx)
}

func shareable(r MaterialRecord) bool {
	return r.Exposure == contracts.ExposureActive && (r.Zone == contracts.ZoneConfirmed || r.Zone == contracts.ZoneTeam)
}
