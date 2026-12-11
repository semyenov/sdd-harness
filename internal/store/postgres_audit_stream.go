package store

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

// Срез 2: audit.v1

func (s *PGStore) ProvisionAuditProducer(ctx context.Context, producerID, actorID string, active bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var role string
	var actorActive bool
	if err := tx.QueryRow(ctx, `SELECT role, active FROM actors WHERE id = $1`, actorID).Scan(&role, &actorActive); err != nil {
		return ErrProducerForbidden
	}
	if !actorActive || role == string(contracts.RoleViewer) {
		return ErrProducerForbidden
	}

	var existingActor string
	err = tx.QueryRow(ctx, `SELECT actor_id FROM audit_producers WHERE producer_id = $1 FOR UPDATE`, producerID).Scan(&existingActor)
	if err == nil {
		if existingActor != actorID {
			return ErrConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE audit_producers SET active = $1, updated_at = NOW() WHERE producer_id = $2`, active, producerID); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_producers (producer_id, actor_id, active)
		VALUES ($1, $2, $3)
	`, producerID, actorID, active); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PGStore) GetAuditProducer(ctx context.Context, producerID string) (*AuditProducerBinding, error) {
	var b AuditProducerBinding
	err := s.pool.QueryRow(ctx, `
		SELECT producer_id, actor_id, active, created_at, updated_at
		FROM audit_producers WHERE producer_id = $1
	`, producerID).Scan(&b.ProducerID, &b.ActorID, &b.Active, &b.CreatedAt, &b.UpdatedAt)
	if err != nil {
		return nil, missing(err)
	}
	return &b, nil
}

func (s *PGStore) InsertAuditV1Batch(ctx context.Context, producerID, actorID string, items []AuditV1EventItem) ([]AuditV1AckItem, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var role string
	var actorActive bool
	if err := tx.QueryRow(ctx, `SELECT role, active FROM actors WHERE id = $1`, actorID).Scan(&role, &actorActive); err != nil {
		return nil, ErrProducerForbidden
	}
	if !actorActive || role == string(contracts.RoleViewer) {
		return nil, ErrProducerForbidden
	}
	var boundActor string
	var prodActive bool
	if err := tx.QueryRow(ctx, `SELECT actor_id, active FROM audit_producers WHERE producer_id = $1`, producerID).Scan(&boundActor, &prodActive); err != nil {
		return nil, ErrProducerForbidden
	}
	if !prodActive || boundActor != actorID {
		return nil, ErrProducerForbidden
	}

	acks := make([]AuditV1AckItem, 0, len(items))
	for _, it := range items {
		ev := it.Event
		if ev.ActorID != actorID {
			return nil, ErrProducerForbidden
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO audit_events (
				occurred_at, actor_id, agent_kind, session_id, phase, hook_event,
				tool_name, decision, audience, reason, file_path, file_sha256, command_sha256, duration_ms,
				producer_id, event_id, payload_hash
			)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
			ON CONFLICT (producer_id, event_id) WHERE producer_id <> '' AND event_id <> '' DO NOTHING
		`, ev.OccurredAt, ev.ActorID, ev.AgentKind, ev.SessionID, string(ev.Phase), ev.HookEvent,
			ev.ToolName, ev.Decision, AudienceTeam, ev.Reason, ev.FilePath, ev.FileSHA256, ev.CommandSHA256, ev.DurationMS,
			producerID, it.EventID, it.PayloadHash)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 0 {
			var existingHash string
			if err := tx.QueryRow(ctx, `
				SELECT payload_hash FROM audit_events WHERE producer_id = $1 AND event_id = $2
			`, producerID, it.EventID).Scan(&existingHash); err != nil {
				return nil, err
			}
			if existingHash != it.PayloadHash {
				return nil, ErrAuditCollision
			}
		}
		acks = append(acks, AuditV1AckItem{EventID: it.EventID, PayloadHash: it.PayloadHash})
	}

	if s.beforeCommitFn != nil {
		if err := s.beforeCommitFn(ctx); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return acks, nil
}

// Срез 3: состояние потока и обрезка по сроку хранения

func (s *PGStore) GetStreamState(ctx context.Context) (StreamState, error) {
	var st StreamState
	err := s.pool.QueryRow(ctx, `
		SELECT epoch, retention_boundary, high_watermark, updated_at
		FROM stream_state WHERE id = 1
	`).Scan(&st.Epoch, &st.RetentionBoundary, &st.HighWatermark, &st.UpdatedAt)
	return st, err
}

func (s *PGStore) ValidateStreamCursor(ctx context.Context, epoch string, cursor int64) (StreamState, error) {
	st, err := s.GetStreamState(ctx)
	if err != nil {
		return st, err
	}
	if epoch != st.Epoch {
		return st, ErrStreamReset
	}
	if cursor < 0 || cursor > st.HighWatermark {
		return st, ErrInvalidCursor
	}
	if cursor < st.RetentionBoundary {
		return st, ErrReplayGap
	}
	return st, nil
}

func (s *PGStore) PruneEvents(ctx context.Context, upToCursor int64) (StreamState, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return StreamState{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	st, err := s.lockStreamStateTx(ctx, tx)
	if err != nil {
		return st, err
	}
	target := min(upToCursor, st.HighWatermark)

	now := s.now()
	var minLeaseCursor *int64
	if err := tx.QueryRow(ctx, `
		SELECT MIN(cursor) FROM recovery_leases
		WHERE epoch = $1 AND ((NOT released AND expires_at > $2) OR (handoff_pinned AND max_expires_at > $2))
	`, st.Epoch, now).Scan(&minLeaseCursor); err != nil {
		return st, err
	}
	if minLeaseCursor != nil && target > *minLeaseCursor {
		target = *minLeaseCursor
	}

	s.pinMu.Lock()
	for _, cur := range s.activePins {
		if target > cur {
			target = cur
		}
	}
	s.pinMu.Unlock()

	if target > st.RetentionBoundary {
		st.RetentionBoundary = target
		if _, err := tx.Exec(ctx, `DELETE FROM events WHERE seq <= $1`, st.RetentionBoundary); err != nil {
			return st, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE stream_state SET retention_boundary = $1, updated_at = NOW() WHERE id = 1
		`, st.RetentionBoundary); err != nil {
			return st, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return st, err
	}
	st.UpdatedAt = now
	return st, nil
}

func (s *PGStore) ResetStreamEpoch(ctx context.Context, newEpoch string) (StreamState, error) {
	if strings.TrimSpace(newEpoch) == "" {
		return StreamState{}, errors.New("newEpoch is required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return StreamState{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	st, err := s.lockStreamStateTx(ctx, tx)
	if err != nil {
		return st, err
	}
	st.Epoch = strings.TrimSpace(newEpoch)
	st.RetentionBoundary = st.HighWatermark
	if _, err := tx.Exec(ctx, `
		UPDATE stream_state SET epoch = $1, retention_boundary = $2, updated_at = NOW() WHERE id = 1
	`, st.Epoch, st.RetentionBoundary); err != nil {
		return st, err
	}
	if err := tx.Commit(ctx); err != nil {
		return st, err
	}
	return st, nil
}
