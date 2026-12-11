package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

// MemoryStore реализует Repository в памяти для быстрых детерминированных модульных и контрактных тестов.
type MemoryStore struct {
	projectTasks  map[ProjectTaskKey]string
	workflows     map[string][]byte
	pins          map[string]map[string]PinnedMaterial
	mu            sync.RWMutex
	actors        map[string]Actor
	sources       map[string]Source
	materials     map[string]MaterialRecord
	specs         map[string]SpecRecord // ключ -- slug
	specRevisions map[string][]SpecRevisionRecord
	proposals     map[string]ProposalRecord
	admissions    []contracts.Admission
	events        []contracts.Event
	auditEvents   []contracts.AuditEvent
	nextSeq       int64
	subs          map[int]chan int64
	nextSubID     int

	// Состояние надежности (срезы 1-3)
	nowFn            func() time.Time
	ownership        map[string]URIOwnership
	intents          map[string]PublicationIntent
	intentByTransKey map[string]string
	eventByTransKey  map[string]int64
	conflicts        []URIOwnershipConflict
	nextConflictID   int64
	auditProducers   map[string]AuditProducerBinding
	auditByProdEvent map[string]string // "producer::event" -> payload_hash
	streamEpoch      string
	retentionBound   int64
	snapshots        map[string]*memRecoverySnapshot
	activePins       map[string]int64 // pinID -> cursor
	pinRefCount      map[string]int   // snapshotID -> active handoff pin count
	nextPinID        int64

	// Командные задачи и браузерные сессии
	tasks                 map[string]contracts.Task
	nextTicketNum         int64
	webSessions           map[string]memWebSession // ключ -- id сессии
	actionPages           map[string]ActionPage
	actionPageIdem        map[string]string
	taskMessages          map[string]TaskMessage
	taskMessageIdem       map[string]string
	capabilityMaintainers map[string]CapabilityMaintainer
	agentSessions         map[string]AgentSession
	agentLeases           map[string]AgentLease
	taskHandoffs          map[string]TaskHandoff
	taskHandoffIdem       map[string]string
	repositories          map[string]RepositoryRecord
	repoDeps              map[string][]RepoDependency
	taskRepos             map[string][]TaskRepositoryLink
	taskSubscriptions     map[string]map[string]TaskSubscription
	adrs                  map[string]contracts.ADR
	adrBySource           map[string]string
	adrLinks              map[string]contracts.ADRLink
	taskSpecLinks         map[string]TaskSpecLink           // ключ -- taskID + "\x00" + specID
	taskScenarioEvidence  map[string]ScenarioEvidenceRecord // ключ -- taskID + "\x00" + scenarioEvidenceAssignmentKey
}

// NewMemoryStore создает пустой MemoryStore.
//
// Legacy: для новых тестов в internal/store используйте openIsolatedPostgresStore(t)
// поверх PostgreSQL 17. MemoryStore сохраняется временно для внешних пакетов до Wave 2/3.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		pins:                  make(map[string]map[string]PinnedMaterial),
		actors:                make(map[string]Actor),
		sources:               make(map[string]Source),
		materials:             make(map[string]MaterialRecord),
		specs:                 make(map[string]SpecRecord),
		specRevisions:         make(map[string][]SpecRevisionRecord),
		proposals:             make(map[string]ProposalRecord),
		subs:                  make(map[int]chan int64),
		ownership:             make(map[string]URIOwnership),
		intents:               make(map[string]PublicationIntent),
		intentByTransKey:      make(map[string]string),
		eventByTransKey:       make(map[string]int64),
		auditProducers:        make(map[string]AuditProducerBinding),
		auditByProdEvent:      make(map[string]string),
		streamEpoch:           "e1",
		snapshots:             make(map[string]*memRecoverySnapshot),
		activePins:            make(map[string]int64),
		pinRefCount:           make(map[string]int),
		tasks:                 make(map[string]contracts.Task),
		taskSubscriptions:     make(map[string]map[string]TaskSubscription),
		webSessions:           make(map[string]memWebSession),
		actionPages:           make(map[string]ActionPage),
		actionPageIdem:        make(map[string]string),
		taskMessages:          make(map[string]TaskMessage),
		taskMessageIdem:       make(map[string]string),
		capabilityMaintainers: make(map[string]CapabilityMaintainer),
		agentLeases:           make(map[string]AgentLease),
		taskHandoffs:          make(map[string]TaskHandoff),
		taskHandoffIdem:       make(map[string]string),
		adrs:                  make(map[string]contracts.ADR),
		adrBySource:           make(map[string]string),
		adrLinks:              make(map[string]contracts.ADRLink),
		taskSpecLinks:         make(map[string]TaskSpecLink),
		taskScenarioEvidence:  make(map[string]ScenarioEvidenceRecord),
		repositories:          make(map[string]RepositoryRecord),
		repoDeps:              make(map[string][]RepoDependency),
		taskRepos:             make(map[string][]TaskRepositoryLink),
	}
}

func (m *MemoryStore) Ping(context.Context) error { return nil }

func (m *MemoryStore) UpsertActor(_ context.Context, actor Actor) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.actors[actor.ID]; exists {
		return nil
	}
	if actor.CreatedAt.IsZero() {
		actor.CreatedAt = m.nowUTC()
	}
	m.actors[actor.ID] = actor
	return nil
}

func (m *MemoryStore) GetActorByTokenHash(_ context.Context, tokenHash string) (*Actor, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, a := range m.actors {
		if a.Active && a.TokenHash == tokenHash {
			cp := a
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func (m *MemoryStore) UpsertSource(_ context.Context, src Source) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, existing := range m.sources {
		if existing.Name == src.Name {
			src.ID = id
			m.sources[id] = src
			return nil
		}
	}
	if src.ID == "" {
		src.ID = uuid.NewString()
	}
	m.sources[src.ID] = src
	return nil
}

func (m *MemoryStore) GetSourceByName(_ context.Context, name string) (*Source, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, src := range m.sources {
		if src.Name == name {
			cp := src
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func (m *MemoryStore) ListSources(_ context.Context) ([]Source, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Source, 0, len(m.sources))
	for _, src := range m.sources {
		out = append(out, src)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (m *MemoryStore) RecordSourceSyncResult(_ context.Context, sourceID string, syncErr string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	src, ok := m.sources[sourceID]
	if !ok {
		return ErrNotFound
	}
	if syncErr == "" {
		now := time.Now().UTC()
		src.LastSyncedAt = &now
		src.LastError = ""
	} else {
		src.LastError = syncErr
	}
	m.sources[sourceID] = src
	return nil
}

func (m *MemoryStore) UpsertMaterial(_ context.Context, in UpsertMaterialInput) (*MaterialRecord, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sha := HashBytes([]byte(in.BodyText))
	now := time.Now().UTC()
	l0, l1 := strings.TrimSpace(in.AbstractL0), strings.TrimSpace(in.OverviewL1)
	if l0 == "" || l1 == "" {
		detL0, detL1 := ExtractDeterministicTiers(in.Title, in.BodyText, in.TOC)
		if l0 == "" {
			l0 = detL0
		}
		if l1 == "" {
			l1 = detL1
		}
	}

	for id, existing := range m.materials {
		if existing.SourceID == in.SourceID && existing.ExternalKey == in.ExternalKey {
			if existing.BlobSHA256 == sha {
				cp := existing
				return &cp, false, nil
			}
			existing.CurrentVersionID = uuid.NewString()
			existing.BlobSHA256 = sha
			existing.Title = in.Title
			existing.BodyText = in.BodyText
			existing.AbstractL0 = l0
			existing.OverviewL1 = l1
			existing.VikingURI = in.VikingURI
			existing.Zone = in.Zone
			existing.Exposure = contracts.ExposureActive
			existing.Provenance = in.Provenance
			existing.SourceVersion = in.SourceVersion
			existing.TOC = in.TOC
			existing.Revision++
			existing.UpdatedAt = now
			m.materials[id] = existing
			cp := existing
			return &cp, true, nil
		}
	}

	rec := MaterialRecord{
		ID:               uuid.NewString(),
		SourceID:         in.SourceID,
		ExternalKey:      in.ExternalKey,
		Zone:             in.Zone,
		Exposure:         contracts.ExposureActive,
		VikingURI:        in.VikingURI,
		CurrentVersionID: uuid.NewString(),
		Revision:         1,
		BlobSHA256:       sha,
		Title:            in.Title,
		BodyText:         in.BodyText,
		AbstractL0:       l0,
		OverviewL1:       l1,
		Provenance:       in.Provenance,
		SourceVersion:    in.SourceVersion,
		TOC:              in.TOC,
		UpdatedAt:        now,
	}
	m.materials[rec.ID] = rec
	return &rec, true, nil
}

func (m *MemoryStore) GetMaterial(_ context.Context, id string) (*MaterialRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.materials[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := rec
	return &cp, nil
}

func (m *MemoryStore) ListActiveMaterials(_ context.Context, zones []contracts.ContextZone) ([]MaterialRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	allowed := make(map[contracts.ContextZone]bool)
	if len(zones) == 0 {
		allowed[contracts.ZoneConfirmed] = true
		allowed[contracts.ZoneTeam] = true
	} else {
		for _, z := range zones {
			allowed[z] = true
		}
	}
	out := make([]MaterialRecord, 0)
	for _, rec := range m.materials {
		if rec.Exposure == contracts.ExposureActive && allowed[rec.Zone] {
			out = append(out, rec)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

func (m *MemoryStore) RevokeMaterial(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.materials[id]
	if !ok {
		return ErrNotFound
	}
	now := m.now()
	rec.Exposure = contracts.ExposureRevoked
	rec.Revision++
	rec.UpdatedAt = now
	m.materials[id] = rec

	for uri, own := range m.ownership {
		if own.MaterialID != id {
			continue
		}
		own.DesiredGeneration++
		own.PublicationStatus = PublicationPendingDelete
		own.LastError = ""
		own.UpdatedAt = now
		m.ownership[uri] = own

		for intentID, it := range m.intents {
			if it.VikingURI == uri && (it.Status == PublicationPending || it.Status == PublicationDegraded || it.Status == PublicationPendingDelete) {
				it.Status = PublicationSuperseded
				it.UpdatedAt = now
				m.intents[intentID] = it
			}
		}
		intentID := uuid.NewString()
		tKey := fmt.Sprintf("revoke:%s:%d", id, own.DesiredGeneration)
		m.intents[intentID] = PublicationIntent{
			ID:                intentID,
			TransitionKey:     tKey,
			VikingURI:         uri,
			MaterialID:        id,
			MaterialVersionID: rec.CurrentVersionID,
			BlobSHA256:        rec.BlobSHA256,
			Generation:        own.DesiredGeneration,
			Status:            PublicationPendingDelete,
			CreatedAt:         now,
			UpdatedAt:         now,
		}
	}
	return nil
}

func (m *MemoryStore) SearchMaterials(_ context.Context, q SearchQuery) ([]SearchHit, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	needle := strings.ToLower(strings.TrimSpace(q.Query))
	if needle == "" {
		return []SearchHit{}, nil
	}
	terms := strings.Fields(needle)
	hits := make([]SearchHit, 0)
	for _, rec := range m.materials {
		if rec.Exposure != contracts.ExposureActive {
			continue
		}
		if rec.Zone != contracts.ZoneConfirmed && rec.Zone != contracts.ZoneTeam {
			continue
		}
		if q.Zone != "" && rec.Zone != q.Zone {
			continue
		}
		if q.SourceKind != "" {
			src, ok := m.sources[rec.SourceID]
			if !ok || src.Kind != q.SourceKind {
				continue
			}
		}
		extLower := strings.ToLower(rec.ExternalKey)
		titleLower := strings.ToLower(rec.Title)
		bodyLower := strings.ToLower(rec.BodyText)
		var score float64
		if strings.Contains(extLower, needle) || strings.Contains(titleLower, needle) {
			score += 10.0
		}
		for _, t := range terms {
			if strings.Contains(titleLower, t) {
				score += 3.0
			}
			if strings.Contains(bodyLower, t) {
				score += 1.0
			}
		}
		if score == 0 {
			continue
		}
		snippet := rec.BodyText
		if len(snippet) > 400 {
			snippet = snippet[:400]
		}
		hits = append(hits, SearchHit{
			MaterialID:    rec.ID,
			ExternalKey:   rec.ExternalKey,
			Zone:          rec.Zone,
			VikingURI:     rec.VikingURI,
			Title:         rec.Title,
			Snippet:       snippet,
			BlobSHA256:    rec.BlobSHA256,
			SourceVersion: rec.SourceVersion,
			Score:         score,
		})
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	limit := q.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

func (m *MemoryStore) UpsertSpec(ctx context.Context, slug, title, materialID, sha256Hex string) (*SpecRecord, bool, error) {
	return m.UpsertSpecForRepo(ctx, "", slug, title, materialID, sha256Hex, "internal")
}

func (m *MemoryStore) GetSpecBySlug(ctx context.Context, slug string) (*SpecRecord, error) {
	return m.GetSpecByRepoSlug(ctx, "", slug)
}

func (m *MemoryStore) ListSpecs(ctx context.Context) ([]SpecRecord, error) {
	return m.ListSpecsByRepo(ctx, "")
}

func (m *MemoryStore) ApproveSpec(ctx context.Context, slug, expectedSHA256 string, expectedRevision int64, approverID string) (*SpecRecord, error) {
	return m.ApproveSpecForRepo(ctx, "", slug, expectedSHA256, expectedRevision, approverID)
}

func (m *MemoryStore) CreateProposal(ctx context.Context, specID, authorID string, kind contracts.ProposalKind, title, body string, taskUUID ...string) (*ProposalRecord, error) {
	return m.CreateProposalForRepo(ctx, "", specID, authorID, kind, title, body, taskUUID...)
}

func (m *MemoryStore) CreateProposalForRepo(ctx context.Context, repoName, specID, authorID string, kind contracts.ProposalKind, title, body string, taskUUID ...string) (*ProposalRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	authorKind, authorAgent := ProposalExecutorFromContext(ctx)
	rec := ProposalRecord{
		ID:            uuid.NewString(),
		RepoName:      strings.TrimSpace(repoName),
		SpecID:        specID,
		AuthorActorID: authorID,
		AuthorKind:    authorKind,
		AuthorAgent:   authorAgent,
		Kind:          kind,
		Title:         title,
		BlobSHA256:    HashBytes([]byte(body)),
		BodyText:      body,
		Status:        contracts.ProposalPending,
		CreatedAt:     time.Now().UTC(),
	}
	if len(taskUUID) > 0 {
		origin := strings.TrimSpace(taskUUID[0])
		if origin != "" {
			if _, ok := m.tasks[origin]; !ok {
				return nil, ErrNotFound
			}
			rec.TaskUUID = origin
		}
	}
	m.proposals[rec.ID] = rec
	return &rec, nil
}

func (m *MemoryStore) GetProposal(_ context.Context, id string) (*ProposalRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.proposals[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := rec
	return &cp, nil
}

func (m *MemoryStore) ListProposals(ctx context.Context, status contracts.ProposalStatus) ([]ProposalRecord, error) {
	return m.ListProposalsFiltered(ctx, ProposalFilter{Status: status})
}

func (m *MemoryStore) ListProposalsFiltered(_ context.Context, filter ProposalFilter) ([]ProposalRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	repo := strings.TrimSpace(filter.RepoName)
	out := make([]ProposalRecord, 0)
	for _, rec := range m.proposals {
		if filter.Status != "" && rec.Status != filter.Status {
			continue
		}
		if repo != "" && rec.RepoName != repo {
			continue
		}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *MemoryStore) ApproveProposal(_ context.Context, id, expectedSHA256, reviewerID, publishedMaterialID string) (*ProposalRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.proposals[id]
	if !ok {
		return nil, ErrNotFound
	}
	if (rec.Status != contracts.ProposalPending && rec.Status != contracts.ProposalPublishing) || rec.BlobSHA256 != expectedSHA256 {
		return nil, ErrConflict
	}
	now := time.Now().UTC()
	rec.Status = contracts.ProposalApproved
	rec.ReviewedBy = reviewerID
	rec.ReviewedAt = &now
	rec.PublishedMaterialID = publishedMaterialID
	m.proposals[id] = rec
	cp := rec
	return &cp, nil
}

func (m *MemoryStore) RejectProposal(_ context.Context, id, expectedSHA256, reviewerID string, reason ...string) (*ProposalRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.proposals[id]
	if !ok {
		return nil, ErrNotFound
	}
	if rec.Status != contracts.ProposalPending || rec.BlobSHA256 != expectedSHA256 {
		return nil, ErrConflict
	}
	now := time.Now().UTC()
	if len(reason) > 0 {
		rec.Reason = reason[0]
	}
	rec.Status = contracts.ProposalRejected
	rec.ReviewedBy = reviewerID
	rec.ReviewedAt = &now
	m.proposals[id] = rec
	cp := rec
	return &cp, nil
}

func (m *MemoryStore) RecordAdmission(_ context.Context, adm contracts.Admission) (*contracts.Admission, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if adm.ID == "" {
		adm.ID = uuid.NewString()
	}
	if adm.CreatedAt.IsZero() {
		adm.CreatedAt = time.Now().UTC()
	}
	if tid := strings.TrimSpace(adm.TaskID); tid != "" {
		parsed, err := uuid.Parse(tid)
		if err != nil {
			return nil, fmt.Errorf("invalid admission task_id: %w", ErrNotFound)
		}
		if _, ok := m.tasks[parsed.String()]; !ok {
			return nil, fmt.Errorf("task %q: %w", parsed.String(), ErrNotFound)
		}
		adm.TaskID = parsed.String()
	}
	m.admissions = append(m.admissions, adm)
	return &adm, nil
}

func (m *MemoryStore) ListTaskAdmissions(_ context.Context, taskID string, limit int) ([]contracts.Admission, error) {
	parsed, ok := parseTaskUUIDLookup(taskID)
	if !ok {
		return []contracts.Admission{}, nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	tid := parsed.String()
	out := make([]contracts.Admission, 0)
	for _, adm := range m.admissions {
		if adm.TaskID == tid {
			out = append(out, adm)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) hasSpecIDLocked(specID string) bool {
	for _, sp := range m.specs {
		if sp.ID == specID {
			return true
		}
	}
	return false
}

func (m *MemoryStore) UpsertTaskSpecLink(_ context.Context, link TaskSpecLink) (*TaskSpecLink, error) {
	parsedTask, err := uuid.Parse(strings.TrimSpace(link.TaskID))
	if err != nil {
		return nil, fmt.Errorf("invalid task_id: %w", ErrNotFound)
	}
	specID := strings.TrimSpace(link.SpecID)
	if specID == "" {
		return nil, fmt.Errorf("spec_id is required: %w", ErrNotFound)
	}
	role, ok := NormalizeTaskSpecLinkRole(link.LinkRole)
	if !ok {
		return nil, fmt.Errorf("invalid link_role %q", link.LinkRole)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	tid := parsedTask.String()
	if _, exists := m.tasks[tid]; !exists {
		return nil, fmt.Errorf("task %q: %w", tid, ErrNotFound)
	}
	if !m.hasSpecIDLocked(specID) {
		return nil, fmt.Errorf("spec %q: %w", specID, ErrNotFound)
	}
	if m.taskSpecLinks == nil {
		m.taskSpecLinks = make(map[string]TaskSpecLink)
	}
	key := tid + "\x00" + specID
	now := m.nowUTC()
	existing, exists := m.taskSpecLinks[key]
	id := existing.ID
	createdAt := existing.CreatedAt
	if !exists {
		id = uuid.NewString()
		if rawID := strings.TrimSpace(link.ID); rawID != "" {
			parsedID, pErr := uuid.Parse(rawID)
			if pErr != nil {
				return nil, fmt.Errorf("invalid link id: %w", pErr)
			}
			id = parsedID.String()
		}
		createdAt = now
	}
	rec := TaskSpecLink{
		ID:              id,
		TaskID:          tid,
		SpecID:          specID,
		SpecRevision:    link.SpecRevision,
		SpecSHA256:      strings.TrimSpace(link.SpecSHA256),
		RequirementRefs: NormalizeStringSet(link.RequirementRefs),
		ScenarioIDs:     NormalizeStringSet(link.ScenarioIDs),
		LinkRole:        role,
		CreatedAt:       createdAt,
		UpdatedAt:       now,
	}
	m.taskSpecLinks[key] = rec
	cp := cloneTaskSpecLink(rec)
	return &cp, nil
}

func (m *MemoryStore) DeleteTaskSpecLink(_ context.Context, taskID, specID string) (bool, error) {
	parsedTask, ok := parseTaskUUIDLookup(taskID)
	if !ok {
		return false, nil
	}
	specID = strings.TrimSpace(specID)
	if specID == "" {
		return false, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := parsedTask.String() + "\x00" + specID
	if _, ok := m.taskSpecLinks[key]; !ok {
		return false, nil
	}
	delete(m.taskSpecLinks, key)
	return true, nil
}

func (m *MemoryStore) ListTaskSpecLinks(_ context.Context, taskID string) ([]TaskSpecLink, error) {
	parsedTask, ok := parseTaskUUIDLookup(taskID)
	if !ok {
		return []TaskSpecLink{}, nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	tid := parsedTask.String()
	out := make([]TaskSpecLink, 0)
	for _, rec := range m.taskSpecLinks {
		if rec.TaskID == tid {
			out = append(out, cloneTaskSpecLink(rec))
		}
	}
	slices.SortFunc(out, func(a, b TaskSpecLink) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.SpecID, b.SpecID)
	})
	return out, nil
}

func (m *MemoryStore) ListSpecTaskLinks(_ context.Context, specID string) ([]TaskSpecLink, error) {
	specID = strings.TrimSpace(specID)
	if specID == "" {
		return []TaskSpecLink{}, nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]TaskSpecLink, 0)
	for _, rec := range m.taskSpecLinks {
		if rec.SpecID == specID {
			out = append(out, cloneTaskSpecLink(rec))
		}
	}
	slices.SortFunc(out, func(a, b TaskSpecLink) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.TaskID, b.TaskID)
	})
	return out, nil
}

func (m *MemoryStore) RecordTaskScenarioEvidence(_ context.Context, taskID string, entry ScenarioEvidenceEntry) (*ScenarioEvidenceRecord, error) {
	parsedTask, err := uuid.Parse(strings.TrimSpace(taskID))
	if err != nil {
		return nil, fmt.Errorf("invalid task_id: %w", ErrNotFound)
	}
	specID := strings.TrimSpace(entry.SpecID)
	scenarioID := strings.TrimSpace(entry.ScenarioID)
	if specID == "" || scenarioID == "" {
		return nil, errors.New("spec_id and scenario_id are required")
	}
	status, ok := NormalizeScenarioEvidenceStatus(entry.Status)
	if !ok {
		return nil, fmt.Errorf("invalid scenario evidence status %q", entry.Status)
	}
	entry.SpecID = specID
	entry.ScenarioID = scenarioID
	entry.Status = status

	m.mu.Lock()
	defer m.mu.Unlock()
	tid := parsedTask.String()
	if _, exists := m.tasks[tid]; !exists {
		return nil, fmt.Errorf("task %q: %w", tid, ErrNotFound)
	}
	if !m.hasSpecIDLocked(specID) {
		return nil, fmt.Errorf("spec %q: %w", specID, ErrNotFound)
	}
	if m.taskScenarioEvidence == nil {
		m.taskScenarioEvidence = make(map[string]ScenarioEvidenceRecord)
	}
	key := tid + "\x00" + scenarioEvidenceAssignmentKey(specID, scenarioID)
	var existingPtr *ScenarioEvidenceRecord
	if existing, exists := m.taskScenarioEvidence[key]; exists {
		cp := cloneScenarioEvidenceRecord(existing)
		existingPtr = &cp
	}
	now := m.nowUTC()
	rec, _, err := mergeScenarioEvidenceRecord(tid, existingPtr, entry, now)
	if err != nil {
		return nil, err
	}
	m.taskScenarioEvidence[key] = rec
	cp := cloneScenarioEvidenceRecord(rec)
	return &cp, nil
}

func (m *MemoryStore) ListTaskScenarioEvidence(_ context.Context, taskID string) ([]ScenarioEvidenceRecord, error) {
	parsedTask, ok := parseTaskUUIDLookup(taskID)
	if !ok {
		return []ScenarioEvidenceRecord{}, nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	tid := parsedTask.String()
	out := make([]ScenarioEvidenceRecord, 0)
	for _, rec := range m.taskScenarioEvidence {
		if rec.TaskID == tid {
			out = append(out, cloneScenarioEvidenceRecord(rec))
		}
	}
	slices.SortFunc(out, func(a, b ScenarioEvidenceRecord) int {
		if c := strings.Compare(a.SpecID, b.SpecID); c != 0 {
			return c
		}
		return strings.Compare(a.ScenarioID, b.ScenarioID)
	})
	return out, nil
}

func (m *MemoryStore) ListSpecScenarioEvidence(_ context.Context, specID string) ([]ScenarioEvidenceRecord, error) {
	specID = strings.TrimSpace(specID)
	if specID == "" {
		return []ScenarioEvidenceRecord{}, nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]ScenarioEvidenceRecord, 0)
	for _, rec := range m.taskScenarioEvidence {
		if rec.SpecID == specID {
			out = append(out, cloneScenarioEvidenceRecord(rec))
		}
	}
	slices.SortFunc(out, func(a, b ScenarioEvidenceRecord) int {
		if c := strings.Compare(a.TaskID, b.TaskID); c != 0 {
			return c
		}
		return strings.Compare(a.ScenarioID, b.ScenarioID)
	})
	return out, nil
}

func (m *MemoryStore) ListAdmissions(_ context.Context, specID string, limit int) ([]contracts.Admission, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	out := make([]contracts.Admission, 0)
	for _, adm := range m.admissions {
		if specID != "" && adm.SpecID != specID {
			continue
		}
		out = append(out, adm)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) ListAdmissionsBySpec(ctx context.Context, specID string, limit int) ([]contracts.Admission, error) {
	return m.ListAdmissions(ctx, specID, limit)
}

func (m *MemoryStore) AppendEvent(_ context.Context, ev contracts.Event) (contracts.Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.appendEventLocked(ev), nil
}

func (m *MemoryStore) appendEventLocked(ev contracts.Event) contracts.Event {
	m.nextSeq++
	ev.Seq = m.nextSeq
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	m.events = append(m.events, ev)
	for _, ch := range m.subs {
		select {
		case ch <- ev.Seq:
		default:
		}
	}
	return ev
}

func (m *MemoryStore) ListEventsSince(_ context.Context, sinceSeq int64, limit int) ([]contracts.Event, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	out := make([]contracts.Event, 0)
	for _, ev := range m.events {
		if ev.Seq > sinceSeq {
			out = append(out, ev)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (m *MemoryStore) ListEventsBefore(_ context.Context, beforeSeq int64, limit int) ([]contracts.Event, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	out := make([]contracts.Event, 0)
	for _, ev := range slices.Backward(m.events) {

		if beforeSeq > 0 && ev.Seq >= beforeSeq {
			continue
		}
		out = append(out, ev)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *MemoryStore) SubscribeEvents(_ context.Context) (<-chan int64, func(), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextSubID++
	id := m.nextSubID
	ch := make(chan int64, 64)
	m.subs[id] = ch
	cancel := func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if existing, ok := m.subs[id]; ok {
			delete(m.subs, id)
			close(existing)
		}
	}
	return ch, cancel, nil
}

func (m *MemoryStore) InsertAuditEvents(_ context.Context, events []contracts.AuditEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, ev := range events {
		if ev.OccurredAt.IsZero() {
			ev.OccurredAt = time.Now().UTC()
		}
		ev.Audience = normalizeAuditAudience(ev.Audience)
		m.auditEvents = append(m.auditEvents, ev)
	}
	return nil
}

func (m *MemoryStore) ListAuditEvents(_ context.Context, filter AuditFilter) ([]contracts.AuditEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	viewerID := strings.TrimSpace(filter.ViewerActorID)
	enforceACL := filter.EnforceACL || viewerID != ""
	out := make([]contracts.AuditEvent, 0)
	for _, ev := range slices.Backward(m.auditEvents) {

		ev.Audience = normalizeAuditAudience(ev.Audience)
		if filter.SessionID != "" && ev.SessionID != filter.SessionID {
			continue
		}
		if filter.Decision != "" && !strings.EqualFold(ev.Decision, filter.Decision) {
			continue
		}
		if enforceACL && !filter.ViewerIsAdmin && ev.Audience == AudienceRestricted {
			if viewerID == "" || ev.ActorID != viewerID {
				continue
			}
		}
		out = append(out, ev)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].OccurredAt.After(out[j].OccurredAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) ListAuditEventsPage(ctx context.Context, filter AuditExportFilter) ([]AuditEventPageItem, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	limit := filter.Limit
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	items := make([]AuditEventPageItem, 0, len(m.auditEvents))
	for i, ev := range m.auditEvents {
		ev.Audience = normalizeAuditAudience(ev.Audience)
		id := int64(i + 1)
		if filter.SessionID != "" && ev.SessionID != filter.SessionID {
			continue
		}
		if filter.Decision != "" && !strings.EqualFold(ev.Decision, filter.Decision) {
			continue
		}
		if filter.From != nil && ev.OccurredAt.Before(filter.From.UTC()) {
			continue
		}
		if filter.To != nil && ev.OccurredAt.After(filter.To.UTC()) {
			continue
		}
		if filter.CursorOccurredAt != nil {
			curTS := filter.CursorOccurredAt.UTC()
			evTS := ev.OccurredAt.UTC()
			if evTS.After(curTS) || (evTS.Equal(curTS) && id >= filter.CursorID) {
				continue
			}
		}
		items = append(items, AuditEventPageItem{
			ID:    id,
			Event: ev,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		ti := items[i].Event.OccurredAt.UTC()
		tj := items[j].Event.OccurredAt.UTC()
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return items[i].ID > items[j].ID
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

// AuditEvents возвращает снимок записанных событий аудита (для тестов).
func (m *MemoryStore) AuditEvents() []contracts.AuditEvent {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cp := make([]contracts.AuditEvent, len(m.auditEvents))
	copy(cp, m.auditEvents)
	return cp
}

func (m *MemoryStore) BeginPublication(ctx context.Context, id, sha, reviewer string) (*ProposalRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.proposals[id]
	if !ok {
		return nil, ErrNotFound
	}
	if p.BlobSHA256 != sha || (p.Status != contracts.ProposalPending && p.Status != contracts.ProposalPublishing) {
		return nil, ErrConflict
	}
	if p.Status == contracts.ProposalPending {
		p.Status = contracts.ProposalPublishing
		p.ReviewedBy = reviewer
		m.proposals[id] = p
	}
	return &p, nil
}
