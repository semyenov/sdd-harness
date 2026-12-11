package store

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

type memRecoverySnapshot struct {
	SnapshotID     string
	ActorID        string
	Scope          string
	Epoch          string
	Cursor         int64
	Boundary       int64
	LeaseTokenHash string
	PageSecretHash string
	ExpiresAt      time.Time
	MaxExpiresAt   time.Time
	Released       bool
	HandoffPinned  bool
	Items          []RecoveryItem
}

// SetClock переопределяет часы, используемые MemoryStore (для детерминированных тестов истечения срока).
func (m *MemoryStore) SetClock(fn func() time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nowFn = fn
}

func (m *MemoryStore) now() time.Time {
	if m.nowFn != nil {
		return m.nowFn().UTC()
	}
	return time.Now().UTC()
}

func randomSecretHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func makePageToken(snapshotID, leaseToken, pageSecretHash string, offset int) string {
	mac := HashBytes([]byte(snapshotID + "|" + leaseToken + "|" + pageSecretHash + "|" + strconv.Itoa(offset)))
	return fmt.Sprintf("p%d.%s", offset, mac[:32])
}

func parsePageToken(snapshotID, leaseToken, pageSecretHash, token string) (int, bool) {
	if !strings.HasPrefix(token, "p") {
		return 0, false
	}
	dot := strings.IndexByte(token, '.')
	if dot <= 1 {
		return 0, false
	}
	offset, err := strconv.Atoi(token[1:dot])
	if err != nil || offset < 0 {
		return 0, false
	}
	expected := makePageToken(snapshotID, leaseToken, pageSecretHash, offset)
	if subtle.ConstantTimeCompare([]byte(expected), []byte(token)) != 1 {
		return 0, false
	}
	return offset, true
}

func (m *MemoryStore) CommitSourceVersion(_ context.Context, in AtomicIngestInput) (*AtomicIngestResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	specRepoName := strings.TrimSpace(in.SpecRepoName)
	specSlug := strings.TrimSpace(in.SpecSlug)
	specLookupKey := specKey(specRepoName, specSlug)
	if in.TransitionKey != "" {
		if existingID, ok := m.intentByTransKey[in.TransitionKey]; ok {
			intent := m.intents[existingID]
			own := m.ownership[intent.VikingURI]
			var mat *MaterialRecord
			if rec, ok := m.materials[intent.MaterialID]; ok {
				cp := rec
				mat = &cp
			}
			var sp *SpecRecord
			if specSlug != "" {
				if rec, ok := m.specs[specLookupKey]; ok {
					cp := rec
					sp = &cp
				}
			}
			var ev *contracts.Event
			if seq, ok := m.eventByTransKey[in.TransitionKey]; ok {
				for _, e := range m.events {
					if e.Seq == seq {
						cp := e
						ev = &cp
						break
					}
				}
			}
			return &AtomicIngestResult{
				Material:     mat,
				Spec:         sp,
				Event:        ev,
				Intent:       &intent,
				Ownership:    &own,
				Deduplicated: true,
			}, nil
		}
	}

	// Детерминированная проверка владения каноническим URI.
	uri := strings.TrimSpace(in.Material.VikingURI)
	if uri == "" {
		return nil, errors.New("viking_uri is required")
	}
	if existing, ok := m.ownership[uri]; ok {
		if existing.SourceID != in.Material.SourceID || existing.ExternalKey != in.Material.ExternalKey {
			m.nextConflictID++
			m.conflicts = append(m.conflicts, URIOwnershipConflict{
				ID:                  m.nextConflictID,
				VikingURI:           uri,
				OwnerSourceID:       existing.SourceID,
				OwnerExternalKey:    existing.ExternalKey,
				ClaimantSourceID:    in.Material.SourceID,
				ClaimantExternalKey: in.Material.ExternalKey,
				Reason:              "canonical URI already owned by another source/document",
				CreatedAt:           now,
			})
			return nil, ErrOwnershipConflict
		}
	}

	// Вставка или обновление материала.
	sha := HashBytes([]byte(in.Material.BodyText))
	var mat MaterialRecord
	var found bool
	for id, existing := range m.materials {
		if existing.SourceID == in.Material.SourceID && existing.ExternalKey == in.Material.ExternalKey {
			mat = existing
			mat.ID = id
			found = true
			break
		}
	}
	if !found {
		mat = MaterialRecord{
			ID:               uuid.NewString(),
			SourceID:         in.Material.SourceID,
			ExternalKey:      in.Material.ExternalKey,
			Zone:             in.Material.Zone,
			Exposure:         contracts.ExposureActive,
			VikingURI:        uri,
			CurrentVersionID: uuid.NewString(),
			Revision:         1,
			BlobSHA256:       sha,
			Title:            in.Material.Title,
			BodyText:         in.Material.BodyText,
			Provenance:       in.Material.Provenance,
			SourceVersion:    in.Material.SourceVersion,
			TOC:              in.Material.TOC,
			UpdatedAt:        now,
		}
	} else {
		mat.VikingURI = uri
		mat.Title = in.Material.Title
		mat.BodyText = in.Material.BodyText
		mat.Provenance = in.Material.Provenance
		mat.SourceVersion = in.Material.SourceVersion
		mat.TOC = in.Material.TOC
		mat.Exposure = contracts.ExposureActive
		if mat.BlobSHA256 != sha {
			mat.CurrentVersionID = uuid.NewString()
			mat.BlobSHA256 = sha
			mat.Revision++
		}
		mat.UpdatedAt = now
	}
	m.materials[mat.ID] = mat

	// Опциональное обновление ревизии спецификации под той же атомарной блокировкой.
	var specPtr *SpecRecord
	if specSlug != "" {
		registeredProjectID := ""
		if specRepoName != "" {
			if repoRec, ok := m.repositories[strings.ToLower(specRepoName)]; ok {
				registeredProjectID = repoRec.ProjectID
			}
		}
		specProjectID := deriveSpecProjectID(specRepoName, registeredProjectID)
		sp, exists := m.specs[specLookupKey]
		recordRevision := false
		if !exists {
			sp = SpecRecord{
				ID:               uuid.NewString(),
				ProjectID:        specProjectID,
				RepoID:           specRepoName,
				RepoName:         specRepoName,
				Slug:             specSlug,
				SpecKind:         normalizeSpecKind(""),
				Title:            in.SpecTitle,
				SourceMaterialID: mat.ID,
				CurrentSHA256:    sha,
				Status:           contracts.SpecDraft,
				Revision:         1,
				UpdatedAt:        now,
				BodyText:         in.Material.BodyText,
			}
			recordRevision = true
		} else {
			sp.ProjectID = specProjectID
			sp.RepoID = specRepoName
			sp.Title = in.SpecTitle
			sp.SourceMaterialID = mat.ID
			sp.BodyText = in.Material.BodyText
			if sp.CurrentSHA256 != sha {
				sp.CurrentSHA256 = sha
				sp.Revision++
				if sp.Status == contracts.SpecApproved && sp.ApprovedSHA256 != sha {
					sp.Status = contracts.SpecDraft
				}
				recordRevision = true
			}
			sp.UpdatedAt = now
		}
		m.specs[specLookupKey] = sp
		if recordRevision {
			m.appendSpecRevisionLocked(sp, now)
		}
		cp := sp
		specPtr = &cp
	}

	// Владение, целевое поколение и намерение публикации.
	own, hasOwn := m.ownership[uri]
	gen := int64(1)
	if hasOwn {
		gen = own.DesiredGeneration + 1
	}
	own = URIOwnership{
		VikingURI:           uri,
		SourceID:            in.Material.SourceID,
		ExternalKey:         in.Material.ExternalKey,
		MaterialID:          mat.ID,
		DesiredGeneration:   gen,
		ConfirmedGeneration: own.ConfirmedGeneration,
		ConfirmedVersionID:  own.ConfirmedVersionID,
		ConfirmedSHA256:     own.ConfirmedSHA256,
		PublicationStatus:   PublicationPending,
		LastError:           "",
		UpdatedAt:           now,
	}
	m.ownership[uri] = own

	// Пометить более ранние ожидающие намерения для этого URI как замещенные (superseded).
	for id, it := range m.intents {
		if it.VikingURI == uri && (it.Status == PublicationPending || it.Status == PublicationDegraded || it.Status == PublicationPendingDelete) {
			it.Status = PublicationSuperseded
			it.UpdatedAt = now
			m.intents[id] = it
		}
	}

	tKey := in.TransitionKey
	if tKey == "" {
		tKey = fmt.Sprintf("ingest:%s:%s:%s:%d", in.Material.SourceID, in.Material.ExternalKey, sha, gen)
	}
	intent := PublicationIntent{
		ID:                uuid.NewString(),
		TransitionKey:     tKey,
		VikingURI:         uri,
		MaterialID:        mat.ID,
		MaterialVersionID: mat.CurrentVersionID,
		BlobSHA256:        sha,
		Generation:        gen,
		Status:            PublicationPending,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	m.intents[intent.ID] = intent
	m.intentByTransKey[tKey] = intent.ID

	// Ровно одно логическое событие.
	evKind := in.EventKind
	if evKind == "" {
		if specPtr != nil {
			evKind = contracts.EventSpecUpdated
		} else {
			evKind = contracts.EventContextUpdated
		}
	}
	evPayload := make(map[string]any, len(in.EventPayload)+1)
	maps.Copy(evPayload, in.EventPayload)
	if _, exists := evPayload["material_id"]; !exists {
		evPayload["material_id"] = mat.ID
	}
	m.nextSeq++
	ev := contracts.Event{
		Seq:       m.nextSeq,
		Kind:      evKind,
		EntityID:  mat.ID,
		SpecID:    in.EventSpecID,
		Revision:  mat.Revision,
		Summary:   in.EventSummary,
		Payload:   evPayload,
		CreatedAt: now,
	}
	if specPtr != nil {
		ev.SpecID = specPtr.ID
		ev.Revision = specPtr.Revision
	}
	m.events = append(m.events, ev)
	m.eventByTransKey[tKey] = ev.Seq
	for _, ch := range m.subs {
		select {
		case ch <- ev.Seq:
		default:
		}
	}

	matCP := mat
	return &AtomicIngestResult{
		Material:  &matCP,
		Spec:      specPtr,
		Event:     &ev,
		Intent:    &intent,
		Ownership: &own,
	}, nil
}

func (m *MemoryStore) TransferURIOwnership(_ context.Context, in OwnershipTransferInput) (*URIOwnership, *PublicationIntent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	uri := strings.TrimSpace(in.VikingURI)
	mat, ok := m.materials[in.NewMaterialID]
	if !ok {
		return nil, nil, ErrNotFound
	}
	now := m.now()
	own := m.ownership[uri]
	gen := own.DesiredGeneration + 1
	own.VikingURI = uri
	own.SourceID = in.NewSourceID
	own.ExternalKey = in.NewExternalKey
	own.MaterialID = mat.ID
	own.DesiredGeneration = gen
	own.PublicationStatus = PublicationPending
	own.LastError = ""
	own.UpdatedAt = now
	m.ownership[uri] = own

	for id, it := range m.intents {
		if it.VikingURI == uri && (it.Status == PublicationPending || it.Status == PublicationDegraded || it.Status == PublicationPendingDelete) {
			it.Status = PublicationSuperseded
			it.UpdatedAt = now
			m.intents[id] = it
		}
	}

	tKey := in.TransitionKey
	if tKey == "" {
		tKey = fmt.Sprintf("transfer:%s:%s:%d", uri, mat.CurrentVersionID, gen)
	}
	intent := PublicationIntent{
		ID:                uuid.NewString(),
		TransitionKey:     tKey,
		VikingURI:         uri,
		MaterialID:        mat.ID,
		MaterialVersionID: mat.CurrentVersionID,
		BlobSHA256:        mat.BlobSHA256,
		Generation:        gen,
		Status:            PublicationPending,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	m.intents[intent.ID] = intent
	m.intentByTransKey[tKey] = intent.ID

	return &own, &intent, nil
}

func (m *MemoryStore) GetURIOwnership(_ context.Context, vikingURI string) (*URIOwnership, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	own, ok := m.ownership[vikingURI]
	if !ok {
		return nil, ErrNotFound
	}
	cp := own
	return &cp, nil
}

func (m *MemoryStore) ListURIOwnership(_ context.Context) ([]URIOwnership, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]URIOwnership, 0, len(m.ownership))
	for _, o := range m.ownership {
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].VikingURI < out[j].VikingURI })
	return out, nil
}

func (m *MemoryStore) ListURIOwnershipConflicts(_ context.Context, vikingURI string, limit int) ([]URIOwnershipConflict, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 {
		limit = 50
	}
	var out []URIOwnershipConflict
	for i := len(m.conflicts) - 1; i >= 0 && len(out) < limit; i-- {
		c := m.conflicts[i]
		if vikingURI != "" && c.VikingURI != vikingURI {
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

func (m *MemoryStore) ListPendingPublicationIntents(_ context.Context, limit int) ([]PublicationIntent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 {
		limit = 100
	}
	var out []PublicationIntent
	for _, it := range m.intents {
		if it.Status == PublicationPending || it.Status == PublicationDegraded || it.Status == PublicationPendingDelete {
			out = append(out, it)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.Before(out[j].UpdatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) MarkPublicationIntentResult(_ context.Context, intentID string, status PublicationStatus, sanitizedErr string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.intents[intentID]
	if !ok {
		return ErrNotFound
	}
	now := m.now()
	it.Attempts++
	it.Status = status
	it.LastError = sanitizedErr
	it.UpdatedAt = now
	m.intents[intentID] = it

	if own, ok := m.ownership[it.VikingURI]; ok && it.Generation >= own.DesiredGeneration {
		switch status {
		case PublicationConfirmed:
			own.ConfirmedGeneration = it.Generation
			own.ConfirmedVersionID = it.MaterialVersionID
			own.ConfirmedSHA256 = it.BlobSHA256
			own.PublicationStatus = PublicationConfirmed
			own.LastError = ""
		case PublicationDeleted:
			own.ConfirmedGeneration = it.Generation
			own.PublicationStatus = PublicationDeleted
			own.LastError = ""
		case PublicationDegraded:
			own.PublicationStatus = PublicationDegraded
			own.LastError = sanitizedErr
		case PublicationPending, PublicationPendingDelete:
			own.PublicationStatus = status
			own.LastError = sanitizedErr
		}
		own.UpdatedAt = now
		m.ownership[it.VikingURI] = own
	}
	return nil
}

// Срез 2: audit.v1

func (m *MemoryStore) ProvisionAuditProducer(_ context.Context, producerID, actorID string, active bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	actor, ok := m.actors[actorID]
	if !ok || !actor.Active || actor.Role == contracts.RoleViewer {
		return ErrProducerForbidden
	}
	now := m.now()
	if existing, exists := m.auditProducers[producerID]; exists {
		if existing.ActorID != actorID {
			return ErrConflict // идентификаторы producer никогда не переназначаются другому актору
		}
		existing.Active = active
		existing.UpdatedAt = now
		m.auditProducers[producerID] = existing
		return nil
	}
	m.auditProducers[producerID] = AuditProducerBinding{
		ProducerID: producerID,
		ActorID:    actorID,
		Active:     active,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	return nil
}

func (m *MemoryStore) GetAuditProducer(_ context.Context, producerID string) (*AuditProducerBinding, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.auditProducers[producerID]
	if !ok {
		return nil, ErrNotFound
	}
	cp := p
	return &cp, nil
}

func (m *MemoryStore) InsertAuditV1Batch(_ context.Context, producerID, actorID string, items []AuditV1EventItem) ([]AuditV1AckItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	actor, ok := m.actors[actorID]
	if !ok || !actor.Active || actor.Role == contracts.RoleViewer {
		return nil, ErrProducerForbidden
	}
	binding, ok := m.auditProducers[producerID]
	if !ok || !binding.Active || binding.ActorID != actorID {
		return nil, ErrProducerForbidden
	}

	// Проверить все элементы до записи каких-либо данных (атомарный пакет).
	seenInBatch := make(map[string]string, len(items))
	for _, it := range items {
		if _, dup := seenInBatch[it.EventID]; dup {
			return nil, ErrAuditCollision
		}
		seenInBatch[it.EventID] = it.PayloadHash
		key := producerID + "::" + it.EventID
		if existingHash, exists := m.auditByProdEvent[key]; exists && existingHash != it.PayloadHash {
			return nil, ErrAuditCollision
		}
	}

	acks := make([]AuditV1AckItem, 0, len(items))
	for _, it := range items {
		key := producerID + "::" + it.EventID
		if _, exists := m.auditByProdEvent[key]; !exists {
			m.auditByProdEvent[key] = it.PayloadHash
			ev := it.Event
			ev.Audience = AudienceTeam
			m.auditEvents = append(m.auditEvents, ev)
		}
		acks = append(acks, AuditV1AckItem{EventID: it.EventID, PayloadHash: it.PayloadHash})
	}
	return acks, nil
}

// Срез 3: состояние потока, обрезка по сроку хранения и снимки/аренды recovery.v1

func (m *MemoryStore) GetStreamState(_ context.Context) (StreamState, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return StreamState{
		Epoch:             m.streamEpoch,
		RetentionBoundary: m.retentionBound,
		HighWatermark:     m.nextSeq,
		UpdatedAt:         m.now(),
	}, nil
}

func (m *MemoryStore) ValidateStreamCursor(_ context.Context, epoch string, cursor int64) (StreamState, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := StreamState{
		Epoch:             m.streamEpoch,
		RetentionBoundary: m.retentionBound,
		HighWatermark:     m.nextSeq,
		UpdatedAt:         m.now(),
	}
	if epoch != m.streamEpoch {
		return st, ErrStreamReset
	}
	if cursor < 0 || cursor > m.nextSeq {
		return st, ErrInvalidCursor
	}
	if cursor < m.retentionBound {
		return st, ErrReplayGap
	}
	return st, nil
}

func (m *MemoryStore) minProtectedCursorLocked(now time.Time) (int64, bool) {
	var minCur int64
	var has bool
	for _, snap := range m.snapshots {
		if snap.Epoch != m.streamEpoch {
			continue
		}
		activeLease := !snap.Released && now.Before(snap.ExpiresAt)
		if activeLease || (snap.HandoffPinned && now.Before(snap.MaxExpiresAt)) {
			if !has || snap.Cursor < minCur {
				minCur = snap.Cursor
				has = true
			}
		}
	}
	for _, cur := range m.activePins {
		if !has || cur < minCur {
			minCur = cur
			has = true
		}
	}
	return minCur, has
}

func (m *MemoryStore) PruneEvents(_ context.Context, upToCursor int64) (StreamState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	target := min(upToCursor, m.nextSeq)
	if minPin, ok := m.minProtectedCursorLocked(now); ok && target > minPin {
		target = minPin
	}
	if target > m.retentionBound {
		m.retentionBound = target
		kept := make([]contracts.Event, 0, len(m.events))
		for _, ev := range m.events {
			if ev.Seq > m.retentionBound {
				kept = append(kept, ev)
			}
		}
		m.events = kept
	}
	return StreamState{
		Epoch:             m.streamEpoch,
		RetentionBoundary: m.retentionBound,
		HighWatermark:     m.nextSeq,
		UpdatedAt:         now,
	}, nil
}

func (m *MemoryStore) ResetStreamEpoch(_ context.Context, newEpoch string) (StreamState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.TrimSpace(newEpoch) == "" {
		return StreamState{}, errors.New("newEpoch is required")
	}
	m.streamEpoch = strings.TrimSpace(newEpoch)
	m.retentionBound = m.nextSeq
	return StreamState{
		Epoch:             m.streamEpoch,
		RetentionBoundary: m.retentionBound,
		HighWatermark:     m.nextSeq,
		UpdatedAt:         m.now(),
	}, nil
}

func (m *MemoryStore) CreateRecoverySnapshot(_ context.Context, actorID, scope string, pageSize int, leaseTTL, maxLeaseTTL time.Duration) (*RecoverySnapshotMeta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if scope != "all" {
		return nil, ErrInvalidRecovery
	}
	actor, ok := m.actors[actorID]
	if !ok || !actor.Active {
		return nil, ErrForbiddenScope
	}

	now := m.now()
	if leaseTTL <= 0 {
		leaseTTL = 5 * time.Minute
	}
	if maxLeaseTTL < leaseTTL {
		maxLeaseTTL = 30 * time.Minute
	}
	snapID := "s-" + uuid.NewString()
	leaseToken := randomSecretHex(24)
	pageSecretHash := HashToken(randomSecretHex(24))

	var items []RecoveryItem
	matKeys := make([]string, 0, len(m.materials))
	for id := range m.materials {
		matKeys = append(matKeys, id)
	}
	sort.Strings(matKeys)
	seenURI := make(map[string]bool)
	for _, id := range matKeys {
		mat := m.materials[id]
		if mat.Zone == contracts.ZonePrivate || seenURI[mat.VikingURI] {
			continue
		}
		seenURI[mat.VikingURI] = true
		if mat.Exposure == contracts.ExposureRevoked {
			items = append(items, RecoveryItem{
				Kind:  "context",
				URI:   mat.VikingURI,
				State: "deleted",
			})
		} else {
			items = append(items, RecoveryItem{
				Kind:  "context",
				URI:   mat.VikingURI,
				State: "present",
				Value: map[string]any{
					"material_id":    mat.ID,
					"title":          mat.Title,
					"zone":           string(mat.Zone),
					"revision":       mat.Revision,
					"blob_sha256":    mat.BlobSHA256,
					"source_version": mat.SourceVersion,
					"body_text":      mat.BodyText,
				},
			})
		}
	}

	specSlugs := make([]string, 0, len(m.specs))
	for slug := range m.specs {
		specSlugs = append(specSlugs, slug)
	}
	sort.Strings(specSlugs)
	for _, slug := range specSlugs {
		sp := m.specs[slug]
		items = append(items, RecoveryItem{
			Kind:  "spec",
			URI:   recoverySpecURI(sp.RepoName, sp.Slug),
			State: "present",
			Value: map[string]any{
				"id":              sp.ID,
				"repo_name":       sp.RepoName,
				"slug":            sp.Slug,
				"title":           sp.Title,
				"status":          string(sp.Status),
				"revision":        sp.Revision,
				"current_sha256":  sp.CurrentSHA256,
				"approved_sha256": sp.ApprovedSHA256,
			},
		})
	}

	snap := &memRecoverySnapshot{
		SnapshotID:     snapID,
		ActorID:        actorID,
		Scope:          scope,
		Epoch:          m.streamEpoch,
		Cursor:         m.nextSeq,
		Boundary:       m.retentionBound,
		LeaseTokenHash: HashToken(leaseToken),
		PageSecretHash: pageSecretHash,
		ExpiresAt:      now.Add(leaseTTL),
		MaxExpiresAt:   now.Add(maxLeaseTTL),
		Items:          items,
	}
	m.snapshots[snapID] = snap

	return &RecoverySnapshotMeta{
		SnapshotID:   snapID,
		LeaseToken:   leaseToken,
		Epoch:        snap.Epoch,
		Cursor:       snap.Cursor,
		Boundary:     snap.Boundary,
		ExpiresAt:    snap.ExpiresAt,
		MaxExpiresAt: snap.MaxExpiresAt,
		PageToken:    makePageToken(snapID, leaseToken, pageSecretHash, 0),
	}, nil
}

func (m *MemoryStore) validateLeaseLocked(actorID, snapshotID, leaseToken string, now time.Time) (*memRecoverySnapshot, error) {
	actor, ok := m.actors[actorID]
	if !ok || !actor.Active {
		return nil, ErrForbiddenScope
	}
	snap, ok := m.snapshots[snapshotID]
	if !ok || snap.ActorID != actorID || subtle.ConstantTimeCompare([]byte(snap.LeaseTokenHash), []byte(HashToken(leaseToken))) != 1 {
		return nil, ErrInvalidRecovery
	}
	if snap.Epoch != m.streamEpoch {
		return nil, ErrStreamReset
	}
	if snap.Released || !now.Before(snap.ExpiresAt) {
		return nil, ErrRecoveryExpired
	}
	return snap, nil
}

func (m *MemoryStore) GetRecoveryPage(_ context.Context, actorID, snapshotID, leaseToken, pageToken string, pageSize int) (*RecoveryPage, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	now := m.now()
	snap, err := m.validateLeaseLocked(actorID, snapshotID, leaseToken, now)
	if err != nil {
		return nil, err
	}
	if pageSize <= 0 {
		pageSize = 50
	}
	offset, ok := parsePageToken(snap.SnapshotID, leaseToken, snap.PageSecretHash, pageToken)
	if !ok || (offset > 0 && offset >= len(snap.Items)) {
		return nil, ErrInvalidRecovery
	}
	end := min(len(snap.Items), offset+pageSize)
	pageItems := make([]RecoveryItem, end-offset)
	copy(pageItems, snap.Items[offset:end])
	var nextTok *string
	if end < len(snap.Items) {
		tok := makePageToken(snap.SnapshotID, leaseToken, snap.PageSecretHash, end)
		nextTok = &tok
	}
	return &RecoveryPage{
		SnapshotID:    snap.SnapshotID,
		Epoch:         snap.Epoch,
		Cursor:        snap.Cursor,
		Items:         pageItems,
		NextPageToken: nextTok,
	}, nil
}

func (m *MemoryStore) RenewRecoveryLease(_ context.Context, actorID, snapshotID, leaseToken string, extendTTL time.Duration) (*RecoveryLeaseInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	snap, err := m.validateLeaseLocked(actorID, snapshotID, leaseToken, now)
	if err != nil {
		return nil, err
	}
	if extendTTL <= 0 {
		extendTTL = 5 * time.Minute
	}
	nextExp := now.Add(extendTTL)
	if nextExp.After(snap.MaxExpiresAt) {
		nextExp = snap.MaxExpiresAt
	}
	if nextExp.After(snap.ExpiresAt) {
		snap.ExpiresAt = nextExp
	}
	return &RecoveryLeaseInfo{
		SnapshotID:   snap.SnapshotID,
		Epoch:        snap.Epoch,
		Cursor:       snap.Cursor,
		ExpiresAt:    snap.ExpiresAt,
		MaxExpiresAt: snap.MaxExpiresAt,
	}, nil
}

func (m *MemoryStore) ReleaseRecoveryLease(_ context.Context, actorID, snapshotID, leaseToken string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	actor, ok := m.actors[actorID]
	if !ok || !actor.Active {
		return ErrForbiddenScope
	}
	snap, ok := m.snapshots[snapshotID]
	if !ok || snap.ActorID != actorID || snap.LeaseTokenHash != HashToken(leaseToken) {
		return ErrInvalidRecovery
	}
	snap.Released = true
	return nil
}

func (m *MemoryStore) ValidateRecoveryHandoff(_ context.Context, actorID, snapshotID, leaseToken, epoch string, cursor int64) (StreamState, func(), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	st := StreamState{
		Epoch:             m.streamEpoch,
		RetentionBoundary: m.retentionBound,
		HighWatermark:     m.nextSeq,
		UpdatedAt:         now,
	}
	snap, err := m.validateLeaseLocked(actorID, snapshotID, leaseToken, now)
	if err != nil {
		return st, nil, err
	}
	if epoch != snap.Epoch || cursor != snap.Cursor {
		return st, nil, ErrInvalidRecovery
	}
	if cursor < m.retentionBound {
		return st, nil, ErrReplayGap
	}
	// Атомарно перенести защиту хранения с аренды на независимое активное закрепление воспроизведения.
	m.nextPinID++
	pinID := fmt.Sprintf("pin-%d", m.nextPinID)
	m.activePins[pinID] = cursor
	snap.HandoffPinned = true
	if m.pinRefCount == nil {
		m.pinRefCount = make(map[string]int)
	}
	m.pinRefCount[snapshotID]++
	released := false
	releasePin := func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if released {
			return
		}
		released = true
		delete(m.activePins, pinID)
		if m.pinRefCount[snapshotID] > 1 {
			m.pinRefCount[snapshotID]--
		} else {
			delete(m.pinRefCount, snapshotID)
			if s, ok := m.snapshots[snapshotID]; ok {
				s.HandoffPinned = false
			}
		}
	}
	return st, releasePin, nil
}
