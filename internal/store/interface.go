// Package store определяет контракты персистентности для control-plane поверх PostgreSQL 17.
package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("revision or hash conflict")
)

// Actor представляет аутентифицированного участника команды или сервисного принципала.
type Actor struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Role      contracts.Role `json:"role"`
	TokenHash string         `json:"-"`
	Active    bool           `json:"active"`
	CreatedAt time.Time      `json:"created_at"`
}

// Source представляет зарегистрированный источник Git или Confluence Data Center.
type Source struct {
	ID           string         `json:"id"`
	Kind         string         `json:"kind"` // "git" | "confluence_dc"
	Name         string         `json:"name"`
	Config       map[string]any `json:"config"`
	LastSyncedAt *time.Time     `json:"last_synced_at,omitempty"`
	LastError    string         `json:"last_error,omitempty"`
	Enabled      bool           `json:"enabled"`
}

// MaterialRecord объединяет заголовок материала с его текущей версией и содержимым.
type MaterialRecord struct {
	ID               string                  `json:"id"`
	SourceID         string                  `json:"source_id,omitempty"`
	ExternalKey      string                  `json:"external_key"`
	Zone             contracts.ContextZone   `json:"zone"`
	Exposure         contracts.ExposureState `json:"exposure"`
	VikingURI        string                  `json:"viking_uri"`
	CurrentVersionID string                  `json:"current_version_id"`
	Revision         int64                   `json:"revision"`
	BlobSHA256       string                  `json:"blob_sha256"`
	Title            string                  `json:"title"`
	BodyText         string                  `json:"body_text"`
	AbstractL0       string                  `json:"abstract_l0,omitempty"`
	OverviewL1       string                  `json:"overview_l1,omitempty"`
	TierSyncedAt     *time.Time              `json:"tier_synced_at,omitempty"`
	Provenance       map[string]any          `json:"provenance"`
	SourceVersion    string                  `json:"source_version"`
	TOC              []contracts.TOCEntry    `json:"toc,omitempty"`
	UpdatedAt        time.Time               `json:"updated_at"`
}

// UpsertMaterialInput описывает синхронизированную или опубликованную версию документа.
type UpsertMaterialInput struct {
	SourceID      string
	ExternalKey   string
	Zone          contracts.ContextZone
	VikingURI     string
	Title         string
	BodyText      string
	AbstractL0    string
	OverviewL1    string
	ContentType   string
	Provenance    map[string]any
	SourceVersion string
	TOC           []contracts.TOCEntry
}

// SpecRecord отслеживает спецификацию OpenSpec и ее утвержденный хеш.
type SpecRecord struct {
	ID               string               `json:"id"`
	ProjectID        string               `json:"project_id,omitempty"`
	RepoID           string               `json:"repo_id,omitempty"`
	RepoName         string               `json:"repo_name,omitempty"`
	SpecKind         string               `json:"spec_kind,omitempty"`
	Slug             string               `json:"slug"`
	Title            string               `json:"title"`
	SourceMaterialID string               `json:"source_material_id,omitempty"`
	CurrentSHA256    string               `json:"current_sha256"`
	Status           contracts.SpecStatus `json:"status"`
	ApprovedSHA256   string               `json:"approved_sha256,omitempty"`
	ApprovedBy       string               `json:"approved_by,omitempty"`
	ApprovedAt       *time.Time           `json:"approved_at,omitempty"`
	Revision         int64                `json:"revision"`
	UpdatedAt        time.Time            `json:"updated_at"`
	BodyText         string               `json:"body_text,omitempty"`
	AbstractL0       string               `json:"abstract_l0,omitempty"`
	OverviewL1       string               `json:"overview_l1,omitempty"`
	WebURL           string               `json:"web_url,omitempty"`
}

// SpecRevisionRecord представляет неизменяемый снимок конкретной ревизии спецификации.
type SpecRevisionRecord struct {
	ID                string               `json:"id"`
	SpecID            string               `json:"spec_id"`
	Revision          int64                `json:"revision"`
	Status            contracts.SpecStatus `json:"status"`
	ContentSHA256     string               `json:"content_sha256"`
	MaterialVersionID string               `json:"material_version_id,omitempty"`
	BodyMarkdown      string               `json:"body_markdown"`
	ApprovedAt        *time.Time           `json:"approved_at,omitempty"`
	ApprovedBy        string               `json:"approved_by,omitempty"`
	CreatedAt         time.Time            `json:"created_at"`
}

// ProposalRecord отслеживает предложение агента или разработчика, ожидающее утверждения по SHA-256.
type ProposalRecord struct {
	Reason              string                   `json:"reason,omitempty"`
	TaskUUID            string                   `json:"task_uuid,omitempty"`
	RepoName            string                   `json:"repo_name,omitempty"`
	ProjectID           string                   `json:"project_id,omitempty"`
	ID                  string                   `json:"id"`
	SpecID              string                   `json:"spec_id,omitempty"`
	AuthorActorID       string                   `json:"author_actor_id"`
	AuthorKind          string                   `json:"author_kind,omitempty"`
	AuthorAgent         string                   `json:"author_agent,omitempty"`
	Kind                contracts.ProposalKind   `json:"kind"`
	Title               string                   `json:"title"`
	BlobSHA256          string                   `json:"blob_sha256"`
	BodyText            string                   `json:"body_text"`
	Status              contracts.ProposalStatus `json:"status"`
	ReviewedBy          string                   `json:"reviewed_by,omitempty"`
	ReviewedAt          *time.Time               `json:"reviewed_at,omitempty"`
	PublishedMaterialID string                   `json:"published_material_id,omitempty"`
	CreatedAt           time.Time                `json:"created_at"`
	WebURL              string                   `json:"web_url,omitempty"`
}

type proposalExecutorCtxKey struct{}

// WithProposalExecutor прикрепляет вид, имя и сессию агента-исполнителя к контексту создания предложения.
func WithProposalExecutor(ctx context.Context, kind, agent string, sessionID ...string) context.Context {
	sess := ""
	if len(sessionID) > 0 {
		sess = sessionID[0]
	}
	return context.WithValue(ctx, proposalExecutorCtxKey{}, contracts.ExecutorIdentity{
		Kind:      contracts.NormalizeExecutorKind(kind),
		AgentKind: agent,
		SessionID: sess,
	})
}

// ProposalExecutorFromContext извлекает вид и имя агента-исполнителя из контекста (по умолчанию human).
func ProposalExecutorFromContext(ctx context.Context) (string, string) {
	if ctx != nil {
		if id, ok := ctx.Value(proposalExecutorCtxKey{}).(contracts.ExecutorIdentity); ok {
			return contracts.NormalizeExecutorKind(id.Kind), id.AgentKind
		}
	}
	return contracts.ExecutorHuman, ""
}

// ProposalExecutorSessionFromContext извлекает идентификатор сессии агента-исполнителя из контекста.
func ProposalExecutorSessionFromContext(ctx context.Context) string {
	if ctx != nil {
		if id, ok := ctx.Value(proposalExecutorCtxKey{}).(contracts.ExecutorIdentity); ok {
			return id.SessionID
		}
	}
	return ""
}

// SearchHit возвращается полнотекстовым поиском и поиском по точному ID.
type SearchHit struct {
	MaterialID    string                `json:"material_id"`
	ExternalKey   string                `json:"external_key"`
	Zone          contracts.ContextZone `json:"zone"`
	VikingURI     string                `json:"viking_uri"`
	Title         string                `json:"title"`
	Snippet       string                `json:"snippet"`
	AbstractL0    string                `json:"abstract_l0,omitempty"`
	MatchSource   string                `json:"match_source,omitempty"`
	BlobSHA256    string                `json:"blob_sha256"`
	SourceVersion string                `json:"source_version"`
	Score         float64               `json:"score"`
	WebURL        string                `json:"web_url,omitempty"`
}

// SearchQuery фильтрует поиск материалов.
type SearchQuery struct {
	Query      string
	Zone       contracts.ContextZone
	SourceKind string
	Limit      int
}

// AuditFilter фильтрует запросы отредактированной телеметрии аудита хуков.
type AuditFilter struct {
	SessionID     string
	Decision      string
	ViewerActorID string
	ViewerIsAdmin bool
	EnforceACL    bool
	Limit         int
}

// ProposalFilter фильтрует список командных предложений.
type ProposalFilter struct {
	Status   contracts.ProposalStatus
	RepoName string
}

// TaskFilter фильтрует список командных задач.
type TaskFilter struct {
	Status          contracts.TaskStatus
	Statuses        []contracts.TaskStatus
	Phase           contracts.SDDPhase
	AssigneeActorID string
	SpecID          string
	ProjectKey      string
	RepoID          string
	ChangeSlug      string
	Query           string
	Limit           int
	Offset          int
}

// CreateTaskInput описывает параметры создания командной задачи.
type CreateTaskInput struct {
	ID               string
	ProjectKey       string
	PrimaryRepoID    string
	TicketKey        string
	ChangeSlug       string
	Title            string
	Description      string
	Status           contracts.TaskStatus
	Phase            contracts.SDDPhase
	AssigneeActorID  string
	CreatedBy        string
	SpecID           string
	SourceProposalID string
	PinnedURIs       []string
}

// UpdateTaskInput описывает частичное обновление командной задачи с оптимистичной блокировкой.
type UpdateTaskInput struct {
	ExpectedRevision int64
	TicketKey        *string
	ChangeSlug       *string
	Title            *string
	Description      *string
	Status           *contracts.TaskStatus
	Phase            *contracts.SDDPhase
	AssigneeActorID  *string
	SpecID           *string
	PinnedURIs       *[]string
}

// ActorStore управляет участниками команды, токенами и веб-сессиями.
type ActorStore interface {
	UpsertActor(ctx context.Context, actor Actor) error
	GetActorByID(ctx context.Context, id string) (*Actor, error)
	GetActorByTokenHash(ctx context.Context, tokenHash string) (*Actor, error)
	ListActors(ctx context.Context) ([]Actor, error)
	ListAllActors(ctx context.Context) ([]Actor, error)
	CreateActor(ctx context.Context, id, name string, role contracts.Role, tokenHash string) (*Actor, error)
	UpdateActorRole(ctx context.Context, id string, role contracts.Role) (*Actor, error)
	SetActorActive(ctx context.Context, id string, active bool) (*Actor, int64, error)
	RotateActorToken(ctx context.Context, id, newTokenHash string) (*Actor, int64, error)

	CreateWebSession(ctx context.Context, session contracts.WebSession, sessionTokenHash string) error
	GetWebSessionByTokenHash(ctx context.Context, sessionTokenHash string) (*contracts.WebSession, *Actor, error)
	TouchWebSession(ctx context.Context, id string, seenAt time.Time) error
	DeleteWebSession(ctx context.Context, id string) error
	DeleteExpiredWebSessions(ctx context.Context, before time.Time) error
}

// SourceMaterialStore управляет источниками синхронизации (Git/Confluence) и материалами контекста.
type SourceMaterialStore interface {
	UpsertSource(ctx context.Context, src Source) error
	GetSourceByName(ctx context.Context, name string) (*Source, error)
	ListSources(ctx context.Context) ([]Source, error)
	RecordSourceSyncResult(ctx context.Context, sourceID string, syncErr string) error

	UpsertMaterial(ctx context.Context, in UpsertMaterialInput) (*MaterialRecord, bool, error)
	GetMaterial(ctx context.Context, id string) (*MaterialRecord, error)
	ListActiveMaterials(ctx context.Context, zones []contracts.ContextZone) ([]MaterialRecord, error)
	RevokeMaterial(ctx context.Context, id string) error
	SearchMaterials(ctx context.Context, q SearchQuery) ([]SearchHit, error)
}

// SpecProposalStore управляет спецификациями OpenSpec, предложениями, допусками (admissions) и мэйнтейнерами.
type SpecProposalStore interface {
	UpsertSpec(ctx context.Context, slug, title, materialID, sha256Hex string) (*SpecRecord, bool, error)
	GetSpecBySlug(ctx context.Context, slug string) (*SpecRecord, error)
	ListSpecs(ctx context.Context) ([]SpecRecord, error)
	ListAllSpecs(ctx context.Context) ([]SpecRecord, error)
	ApproveSpec(ctx context.Context, slug, expectedSHA256 string, expectedRevision int64, approverID string) (*SpecRecord, error)
	UpsertSpecForRepo(ctx context.Context, repoName, slug, title, materialID, sha256Hex, specKind string) (*SpecRecord, bool, error)
	GetSpecByRepoSlug(ctx context.Context, repoName, slug string) (*SpecRecord, error)
	ListSpecsByRepo(ctx context.Context, repoName string) ([]SpecRecord, error)
	ApproveSpecForRepo(ctx context.Context, repoName, slug, expectedSHA256 string, expectedRevision int64, approverID string) (*SpecRecord, error)
	GetSpecRevision(ctx context.Context, specID string, revision int64) (*SpecRevisionRecord, error)
	ListSpecRevisions(ctx context.Context, specID string) ([]SpecRevisionRecord, error)

	CreateProposal(ctx context.Context, specID, authorID string, kind contracts.ProposalKind, title, body string, taskUUID ...string) (*ProposalRecord, error)
	CreateProposalForRepo(ctx context.Context, repoName, specID, authorID string, kind contracts.ProposalKind, title, body string, taskUUID ...string) (*ProposalRecord, error)
	GetProposal(ctx context.Context, id string) (*ProposalRecord, error)
	ListProposals(ctx context.Context, status contracts.ProposalStatus) ([]ProposalRecord, error)
	ListProposalsFiltered(ctx context.Context, filter ProposalFilter) ([]ProposalRecord, error)
	BeginPublication(ctx context.Context, id, sha, reviewer string) (*ProposalRecord, error)
	ApproveProposal(ctx context.Context, id, expectedSHA256, reviewerID, publishedMaterialID string) (*ProposalRecord, error)
	RejectProposal(ctx context.Context, id, expectedSHA256, reviewerID string, reason ...string) (*ProposalRecord, error)

	RecordAdmission(ctx context.Context, adm contracts.Admission) (*contracts.Admission, error)
	ListAdmissions(ctx context.Context, specID string, limit int) ([]contracts.Admission, error)
	ListAdmissionsBySpec(ctx context.Context, specID string, limit int) ([]contracts.Admission, error)

	UpsertCapabilityMaintainer(ctx context.Context, capability, reviewerActorID string) (CapabilityMaintainer, error)
	DeleteCapabilityMaintainer(ctx context.Context, capability string) (bool, error)
	GetCapabilityMaintainer(ctx context.Context, capability string) (CapabilityMaintainer, error)
	ListCapabilityMaintainers(ctx context.Context) ([]CapabilityMaintainer, error)
}

// TaskMailStore управляет командными задачами, workflow-снимками, пинами материалов и тредами переписки.
type TaskMailStore interface {
	MyProjectAssignments(context.Context, string, string) ([]ProjectAssignment, error)
	ReadWorkflow(context.Context, string) (Workflow, error)
	ListWorkflows(ctx context.Context, taskIDs []string) (map[string]Workflow, error)
	WriteWorkflow(context.Context, string, string, WorkflowCommand, bool) (WorkflowReceipt, error)
	ResolveProjectTask(context.Context, ProjectTaskKey, string, string, string) (string, error)
	LookupProjectTask(context.Context, ProjectTaskKey) (string, error)
	TaskPins(context.Context, string) ([]PinnedMaterial, error)
	SetTaskPin(ctx context.Context, task, material, expected, next string) error

	CreateTask(ctx context.Context, in CreateTaskInput) (*contracts.Task, error)
	GetTask(ctx context.Context, id string) (*contracts.Task, error)
	GetTaskByProjectTicket(ctx context.Context, projectKey, ticketKey string) (*contracts.Task, error)
	ListTasks(ctx context.Context, filter TaskFilter) ([]contracts.Task, error)
	UpdateTask(ctx context.Context, id string, in UpdateTaskInput) (*contracts.Task, error)

	PostTaskMessage(ctx context.Context, msg TaskMessage, ev *contracts.Event) (TaskMessage, bool, error)
	SetTaskMessageActionPage(ctx context.Context, messageID, actionPageID string) error
	GetTaskMessage(ctx context.Context, id string) (TaskMessage, error)
	ListTaskMessages(ctx context.Context, filter TaskMessageFilter) ([]TaskMessage, error)

	UpsertTaskSubscription(ctx context.Context, in TaskSubscriptionInput) (*TaskSubscription, error)
	DeleteTaskSubscription(ctx context.Context, taskID, subscriberAddress string) error
	ListTaskSubscriptions(ctx context.Context, taskID string) ([]TaskSubscription, error)
	ListSubscribedTaskIDs(ctx context.Context, subscriberAddress string) ([]string, error)
	LinkProposalTask(ctx context.Context, proposalID, taskID string) error
}

// ActionPageStore управляет страницами действий (чекпоинтами и вопросами).
type ActionPageStore interface {
	CreateActionPage(ctx context.Context, page ActionPage) (ActionPage, bool, error)
	GetActionPage(ctx context.Context, id string) (ActionPage, error)
	GetActionPageByIdempotency(ctx context.Context, createdBy, key string) (ActionPage, error)
	ListActionPages(ctx context.Context, filter ActionPageFilter) ([]ActionPage, error)
	RecordActionPageResponse(ctx context.Context, id string, expectedSHA string, resp ActionPageResponse) (ActionPage, error)
	RecordActionPageResponseTx(ctx context.Context, id string, expectedSHA string, resp ActionPageResponse, ev *contracts.Event) (ActionPage, *TaskMessage, error)
	CloseActionPage(ctx context.Context, id, actorID, reason string) (ActionPage, bool, error)
}

// LeaseHandoffStore объединяет worktree leases и handoff-пакеты передачи задач.
type LeaseHandoffStore interface {
	TaskHandoffRepository
	AgentLeaseRepository
}

// AuditExportFilter задает параметры курсорной выборки для потокового экспорта аудита.
type AuditExportFilter struct {
	SessionID        string
	Decision         string
	From             *time.Time
	To               *time.Time
	CursorOccurredAt *time.Time
	CursorID         int64
	Limit            int
}

// AuditEventPageItem представляет запись журнала аудита с ее внутренним ID для курсорной пагинации.
type AuditEventPageItem struct {
	ID          int64
	Event       contracts.AuditEvent
	ProducerID  string
	EventID     string
	PayloadHash string
}

// ReliabilityStore объединяет аудит хуков и контракты надежности (recovery/ownership/producers).
type ReliabilityStore interface {
	ReliabilityRepository
	InsertAuditEvents(ctx context.Context, events []contracts.AuditEvent) error
	ListAuditEvents(ctx context.Context, filter AuditFilter) ([]contracts.AuditEvent, error)
	ListAuditEventsPage(ctx context.Context, filter AuditExportFilter) ([]AuditEventPageItem, error)
}

// EventStreamStore управляет журналом и подписками событий control-plane.
type EventStreamStore interface {
	AppendEvent(ctx context.Context, ev contracts.Event) (contracts.Event, error)
	ListEventsSince(ctx context.Context, sinceSeq int64, limit int) ([]contracts.Event, error)
	ListEventsBefore(ctx context.Context, beforeSeq int64, limit int) ([]contracts.Event, error)
	SubscribeEvents(ctx context.Context) (<-chan int64, func(), error)
}

// Repository определяет все операции персистентности, необходимые control-plane.
// ADRStore manages first-class Architecture Decision Records and their directed links.
type ADRStore interface {
	UpsertADR(ctx context.Context, in contracts.ADRUpsertInput) (*contracts.ADR, bool, error)
	GetADR(ctx context.Context, id string) (*contracts.ADR, error)
	GetADRBySource(ctx context.Context, projectID, repoName, sourcePath string) (*contracts.ADR, error)
	ListADRs(ctx context.Context, filter contracts.ADRFilter) ([]contracts.ADR, error)
	ApproveADR(ctx context.Context, id string) (*contracts.ADR, error)
	CreateADRLink(ctx context.Context, fromID, toID string, kind contracts.ADRLinkKind) (*contracts.ADRLink, error)
	DeleteADRLink(ctx context.Context, fromID, toID string, kind contracts.ADRLinkKind) (bool, error)
	ListADRLinks(ctx context.Context, adrID string) (outgoing []contracts.ADRLink, incoming []contracts.ADRLink, err error)
}

// URLAuditStore выполняет предмиграционный аудит коллизий URL по repositories, tasks, specs и adrs.
type URLAuditStore interface {
	AuditURLCollisions(ctx context.Context) (contracts.URLAuditReport, error)
}

type Repository interface {
	Ping(ctx context.Context) error
	ActorStore
	SourceMaterialStore
	SpecProposalStore
	TaskMailStore
	ActionPageStore
	LeaseHandoffStore
	AgentSessionRepository
	ReliabilityStore
	EventStreamStore
	RepositoryRegistryStore
	ADRStore
	TaskSpecLinkStore
	URLAuditStore
}

// Compile-time проверки соответствия реализаций всем ролевым интерфейсам и композитному Repository.
var (
	_ ActorStore              = (*PGStore)(nil)
	_ SourceMaterialStore     = (*PGStore)(nil)
	_ SpecProposalStore       = (*PGStore)(nil)
	_ TaskMailStore           = (*PGStore)(nil)
	_ ActionPageStore         = (*PGStore)(nil)
	_ LeaseHandoffStore       = (*PGStore)(nil)
	_ AgentSessionRepository  = (*PGStore)(nil)
	_ ReliabilityStore        = (*PGStore)(nil)
	_ EventStreamStore        = (*PGStore)(nil)
	_ RepositoryRegistryStore = (*PGStore)(nil)
	_ ADRStore                = (*PGStore)(nil)
	_ TaskSpecLinkStore       = (*PGStore)(nil)
	_ URLAuditStore           = (*PGStore)(nil)
	_ Repository              = (*PGStore)(nil)

	_ ActorStore              = (*MemoryStore)(nil)
	_ SourceMaterialStore     = (*MemoryStore)(nil)
	_ SpecProposalStore       = (*MemoryStore)(nil)
	_ TaskMailStore           = (*MemoryStore)(nil)
	_ ActionPageStore         = (*MemoryStore)(nil)
	_ LeaseHandoffStore       = (*MemoryStore)(nil)
	_ AgentSessionRepository  = (*MemoryStore)(nil)
	_ ReliabilityStore        = (*MemoryStore)(nil)
	_ EventStreamStore        = (*MemoryStore)(nil)
	_ RepositoryRegistryStore = (*MemoryStore)(nil)
	_ ADRStore                = (*MemoryStore)(nil)
	_ TaskSpecLinkStore       = (*MemoryStore)(nil)
	_ URLAuditStore           = (*MemoryStore)(nil)
	_ Repository              = (*MemoryStore)(nil)
)

// HashToken детерминированно хеширует bearer-токен в SHA-256 hex.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// HashBytes вычисляет SHA-256 hex для произвольных данных.
func HashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
