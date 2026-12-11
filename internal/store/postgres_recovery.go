package store

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

// Срез 3: recovery.v1 снимки, страницы и аренды

func marshalRecoveryItemValue(it RecoveryItem) ([]byte, error) {
	if it.State != "present" {
		return nil, nil
	}
	b, err := json.Marshal(it.Value)
	if err != nil {
		return nil, fmt.Errorf("marshal recovery item %s: %w", it.URI, err)
	}
	return b, nil
}

func recoverySpecURI(repoName, slug string) string {
	repo := strings.TrimSpace(repoName)
	if repo != "" {
		return "spec://" + repo + "/" + slug
	}
	return "spec://" + slug
}

func (s *PGStore) CreateRecoverySnapshot(ctx context.Context, actorID, scope string, pageSize int, leaseTTL, maxLeaseTTL time.Duration) (*RecoverySnapshotMeta, error) {
	if scope != "all" {
		return nil, ErrInvalidRecovery
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var actorActive bool
	if err := tx.QueryRow(ctx, `SELECT active FROM actors WHERE id = $1`, actorID).Scan(&actorActive); err != nil || !actorActive {
		return nil, ErrForbiddenScope
	}

	// Захватить блокировку упорядочивания stream_state, чтобы состояние снимка и курсор соответствовали одному и тому же видимому после коммита префиксу.
	st, err := s.lockStreamStateTx(ctx, tx)
	if err != nil {
		return nil, err
	}

	now := s.now()
	if leaseTTL <= 0 {
		leaseTTL = 5 * time.Minute
	}
	if maxLeaseTTL < leaseTTL {
		maxLeaseTTL = 30 * time.Minute
	}
	snapID := "s-" + uuid.NewString()
	leaseToken := randomSecretHex(24)
	pageSecretHash := HashToken(randomSecretHex(24))
	expAt := now.Add(leaseTTL)
	maxExpAt := now.Add(maxLeaseTTL)

	if _, err := tx.Exec(ctx, `
		INSERT INTO recovery_snapshots (snapshot_id, actor_id, scope, epoch, cursor, boundary)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, snapID, actorID, scope, st.Epoch, st.HighWatermark, st.RetentionBoundary); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO recovery_leases (snapshot_id, actor_id, scope, lease_token_hash, page_secret_hash, cursor, epoch, expires_at, max_expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`, snapID, actorID, scope, HashToken(leaseToken), pageSecretHash, st.HighWatermark, st.Epoch, expAt, maxExpAt); err != nil {
		return nil, err
	}

	// Зафиксировать неизменяемые элементы снимка внутри той же заблокированной транзакции.
	var items []RecoveryItem
	mRows, err := tx.Query(ctx, `
		SELECT m.id, m.viking_uri, m.zone, m.exposure, m.revision,
		       COALESCE(mv.blob_sha256, ''), COALESCE(mv.title, ''), COALESCE(mv.source_version, ''), COALESCE(b.body_text, '')
		FROM materials m
		LEFT JOIN material_versions mv ON mv.id = m.current_version_id
		LEFT JOIN blobs b ON b.sha256 = mv.blob_sha256
		WHERE m.zone <> 'private'
		ORDER BY m.viking_uri ASC, m.id ASC
	`)
	if err != nil {
		return nil, err
	}
	seenURI := make(map[string]bool)
	for mRows.Next() {
		var id, uri, zone, exposure, sha, title, srcVer, body string
		var rev int64
		if err := mRows.Scan(&id, &uri, &zone, &exposure, &rev, &sha, &title, &srcVer, &body); err != nil {
			mRows.Close()
			return nil, err
		}
		if seenURI[uri] {
			continue
		}
		seenURI[uri] = true
		if exposure == string(contracts.ExposureRevoked) {
			items = append(items, RecoveryItem{Kind: "context", URI: uri, State: "deleted"})
		} else {
			items = append(items, RecoveryItem{
				Kind: "context", URI: uri, State: "present",
				Value: map[string]any{
					"material_id": id, "title": title, "zone": zone,
					"revision": rev, "blob_sha256": sha, "source_version": srcVer, "body_text": body,
				},
			})
		}
	}
	if err := mRows.Err(); err != nil {
		mRows.Close()
		return nil, err
	}
	mRows.Close()

	sRows, err := tx.Query(ctx, `
		SELECT id, repo_name, slug, title, status, revision, current_sha256, COALESCE(approved_sha256, '')
		FROM specs ORDER BY repo_name ASC, slug ASC
	`)
	if err != nil {
		return nil, err
	}
	for sRows.Next() {
		var id, repoName, slug, title, status, curSHA, appSHA string
		var rev int64
		if err := sRows.Scan(&id, &repoName, &slug, &title, &status, &rev, &curSHA, &appSHA); err != nil {
			sRows.Close()
			return nil, err
		}
		items = append(items, RecoveryItem{
			Kind: "spec", URI: recoverySpecURI(repoName, slug), State: "present",
			Value: map[string]any{
				"id": id, "repo_name": repoName, "slug": slug, "title": title, "status": status,
				"revision": rev, "current_sha256": curSHA, "approved_sha256": appSHA,
			},
		})
	}
	if err := sRows.Err(); err != nil {
		sRows.Close()
		return nil, err
	}
	sRows.Close()

	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Kind != items[j].Kind {
			return items[i].Kind < items[j].Kind
		}
		return items[i].URI < items[j].URI
	})

	for idx, it := range items {
		valBytes, err := marshalRecoveryItemValue(it)
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO recovery_snapshot_items (snapshot_id, seq, kind, uri, state, value_json)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, snapID, idx, it.Kind, it.URI, it.State, valBytes); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &RecoverySnapshotMeta{
		SnapshotID:   snapID,
		LeaseToken:   leaseToken,
		Epoch:        st.Epoch,
		Cursor:       st.HighWatermark,
		Boundary:     st.RetentionBoundary,
		ExpiresAt:    expAt,
		MaxExpiresAt: maxExpAt,
		PageToken:    makePageToken(snapID, leaseToken, pageSecretHash, 0),
	}, nil
}

type pgLeaseRow struct {
	ActorID        string
	Scope          string
	TokenHash      string
	PageSecretHash string
	Cursor         int64
	Epoch          string
	ExpiresAt      time.Time
	MaxExpiresAt   time.Time
	Released       bool
}

func (s *PGStore) loadValidLease(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, actorID, snapshotID, leaseToken, currentEpoch string, now time.Time) (*pgLeaseRow, error) {
	var actorActive bool
	if err := q.QueryRow(ctx, `SELECT active FROM actors WHERE id = $1`, actorID).Scan(&actorActive); err != nil || !actorActive {
		return nil, ErrForbiddenScope
	}
	var row pgLeaseRow
	err := q.QueryRow(ctx, `
		SELECT actor_id, scope, lease_token_hash, page_secret_hash, cursor, epoch, expires_at, max_expires_at, released
		FROM recovery_leases WHERE snapshot_id = $1
	`, snapshotID).Scan(&row.ActorID, &row.Scope, &row.TokenHash, &row.PageSecretHash, &row.Cursor, &row.Epoch, &row.ExpiresAt, &row.MaxExpiresAt, &row.Released)
	if err != nil || row.ActorID != actorID || subtle.ConstantTimeCompare([]byte(row.TokenHash), []byte(HashToken(leaseToken))) != 1 {
		return nil, ErrInvalidRecovery
	}
	if row.Epoch != currentEpoch {
		return nil, ErrStreamReset
	}
	if row.Released || !now.Before(row.ExpiresAt) {
		return nil, ErrRecoveryExpired
	}
	return &row, nil
}

func (s *PGStore) GetRecoveryPage(ctx context.Context, actorID, snapshotID, leaseToken, pageToken string, pageSize int) (*RecoveryPage, error) {
	st, err := s.GetStreamState(ctx)
	if err != nil {
		return nil, err
	}
	lease, err := s.loadValidLease(ctx, s.pool, actorID, snapshotID, leaseToken, st.Epoch, s.now())
	if err != nil {
		return nil, err
	}
	if pageSize <= 0 {
		pageSize = 50
	}
	offset, ok := parsePageToken(snapshotID, leaseToken, lease.PageSecretHash, pageToken)
	if !ok {
		return nil, ErrInvalidRecovery
	}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM recovery_snapshot_items WHERE snapshot_id = $1`, snapshotID).Scan(&total); err != nil {
		return nil, err
	}
	if offset > 0 && offset >= total {
		return nil, ErrInvalidRecovery
	}

	rows, err := s.pool.Query(ctx, `
		SELECT kind, uri, state, value_json
		FROM recovery_snapshot_items
		WHERE snapshot_id = $1 AND seq >= $2
		ORDER BY seq ASC
		LIMIT $3
	`, snapshotID, offset, pageSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]RecoveryItem, 0)
	for rows.Next() {
		var it RecoveryItem
		var rawVal []byte
		if err := rows.Scan(&it.Kind, &it.URI, &it.State, &rawVal); err != nil {
			return nil, err
		}
		if len(rawVal) > 0 && it.State == "present" {
			_ = json.Unmarshal(rawVal, &it.Value)
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var nextTok *string
	if offset+len(items) < total {
		tok := makePageToken(snapshotID, leaseToken, lease.PageSecretHash, offset+len(items))
		nextTok = &tok
	}
	return &RecoveryPage{
		SnapshotID:    snapshotID,
		Epoch:         lease.Epoch,
		Cursor:        lease.Cursor,
		Items:         items,
		NextPageToken: nextTok,
	}, nil
}

func (s *PGStore) RenewRecoveryLease(ctx context.Context, actorID, snapshotID, leaseToken string, extendTTL time.Duration) (*RecoveryLeaseInfo, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	st, err := s.lockStreamStateTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	lease, err := s.loadValidLease(ctx, tx, actorID, snapshotID, leaseToken, st.Epoch, now)
	if err != nil {
		return nil, err
	}
	if extendTTL <= 0 {
		extendTTL = 5 * time.Minute
	}
	nextExp := now.Add(extendTTL)
	if nextExp.After(lease.MaxExpiresAt) {
		nextExp = lease.MaxExpiresAt
	}
	if nextExp.After(lease.ExpiresAt) {
		lease.ExpiresAt = nextExp
		if _, err := tx.Exec(ctx, `UPDATE recovery_leases SET expires_at = $1 WHERE snapshot_id = $2`, lease.ExpiresAt, snapshotID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &RecoveryLeaseInfo{
		SnapshotID:   snapshotID,
		Epoch:        lease.Epoch,
		Cursor:       lease.Cursor,
		ExpiresAt:    lease.ExpiresAt,
		MaxExpiresAt: lease.MaxExpiresAt,
	}, nil
}

func (s *PGStore) ReleaseRecoveryLease(ctx context.Context, actorID, snapshotID, leaseToken string) error {
	var actorActive bool
	if err := s.pool.QueryRow(ctx, `SELECT active FROM actors WHERE id = $1`, actorID).Scan(&actorActive); err != nil || !actorActive {
		return ErrForbiddenScope
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE recovery_leases SET released = TRUE
		WHERE snapshot_id = $1 AND actor_id = $2 AND lease_token_hash = $3
	`, snapshotID, actorID, HashToken(leaseToken))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrInvalidRecovery
	}
	return nil
}

func (s *PGStore) ValidateRecoveryHandoff(ctx context.Context, actorID, snapshotID, leaseToken, epoch string, cursor int64) (StreamState, func(), error) {
	s.handoffMu.Lock()
	defer s.handoffMu.Unlock()

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return StreamState{}, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Заблокировать stream_state, чтобы параллельная обрезка не пересекла курсор до установки закрепления воспроизведения.
	st, err := s.lockStreamStateTx(ctx, tx)
	if err != nil {
		return st, nil, err
	}
	lease, err := s.loadValidLease(ctx, tx, actorID, snapshotID, leaseToken, st.Epoch, s.now())
	if err != nil {
		return st, nil, err
	}
	if epoch != lease.Epoch || cursor != lease.Cursor {
		return st, nil, ErrInvalidRecovery
	}
	if cursor < st.RetentionBoundary {
		return st, nil, ErrReplayGap
	}

	if _, err := tx.Exec(ctx, `UPDATE recovery_leases SET handoff_pinned = TRUE WHERE snapshot_id = $1`, snapshotID); err != nil {
		return st, nil, err
	}

	s.pinMu.Lock()
	s.nextPinID++
	pinID := fmt.Sprintf("pin-%d", s.nextPinID)
	s.activePins[pinID] = cursor
	if s.pinRefCount == nil {
		s.pinRefCount = make(map[string]int)
	}
	s.pinRefCount[snapshotID]++
	s.pinMu.Unlock()

	if err := tx.Commit(ctx); err != nil {
		s.pinMu.Lock()
		delete(s.activePins, pinID)
		if s.pinRefCount[snapshotID] > 1 {
			s.pinRefCount[snapshotID]--
		} else {
			delete(s.pinRefCount, snapshotID)
		}
		s.pinMu.Unlock()
		return st, nil, err
	}

	var releaseOnce sync.Once
	releasePin := func() {
		releaseOnce.Do(func() {
			s.handoffMu.Lock()
			defer s.handoffMu.Unlock()
			s.pinMu.Lock()
			delete(s.activePins, pinID)
			clearDB := false
			if s.pinRefCount[snapshotID] > 1 {
				s.pinRefCount[snapshotID]--
			} else {
				delete(s.pinRefCount, snapshotID)
				clearDB = true
			}
			s.pinMu.Unlock()
			if clearDB {
				unpinCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_, _ = s.pool.Exec(unpinCtx, `UPDATE recovery_leases SET handoff_pinned = FALSE WHERE snapshot_id = $1`, snapshotID)
			}
		})
	}
	return st, releasePin, nil
}
