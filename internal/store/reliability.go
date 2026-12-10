package store

import (
	"context"
	"errors"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

// PublicationStatus отслеживает состояние публикации удаленной проекции отдельно от коммита в PostgreSQL.
type PublicationStatus string

const (
	PublicationPending       PublicationStatus = "pending"
	PublicationConfirmed     PublicationStatus = "confirmed"
	PublicationSuperseded    PublicationStatus = "superseded"
	PublicationDegraded      PublicationStatus = "degraded"
	PublicationPendingDelete PublicationStatus = "pending_delete"
	PublicationDeleted       PublicationStatus = "deleted"
)

var (
	ErrOwnershipConflict = errors.New("canonical URI ownership conflict")
	ErrProducerForbidden = errors.New("audit producer unbound, revoked, or unauthorized")
	ErrAuditCollision    = errors.New("audit event_id reused with different payload hash")
	ErrReplayGap         = errors.New("cursor precedes durable retention boundary")
	ErrStreamReset       = errors.New("stream epoch mismatch")
	ErrInvalidCursor     = errors.New("cursor is malformed or exceeds high watermark")
	ErrRecoveryExpired   = errors.New("recovery lease expired or released")
	ErrInvalidRecovery   = errors.New("invalid recovery snapshot, lease, or page token")
	ErrForbiddenScope    = errors.New("principal not authorized for recovery scope")
)

// URIOwnership фиксирует единственного авторитетного владельца и состояние сходимости публикации для канонического URI.
type URIOwnership struct {
	VikingURI           string            `json:"viking_uri"`
	SourceID            string            `json:"source_id"`
	ExternalKey         string            `json:"external_key"`
	MaterialID          string            `json:"material_id"`
	DesiredGeneration   int64             `json:"desired_generation"`
	ConfirmedGeneration int64             `json:"confirmed_generation"`
	ConfirmedVersionID  string            `json:"confirmed_version_id,omitempty"`
	ConfirmedSHA256     string            `json:"confirmed_sha256,omitempty"`
	PublicationStatus   PublicationStatus `json:"publication_status"`
	LastError           string            `json:"last_error,omitempty"`
	UpdatedAt           time.Time         `json:"updated_at"`
}

// PublicationIntent отслеживает одну надежную попытку удаленной публикации для зафиксированной версии материала.
type PublicationIntent struct {
	ID                string            `json:"id"`
	TransitionKey     string            `json:"transition_key"`
	VikingURI         string            `json:"viking_uri"`
	MaterialID        string            `json:"material_id"`
	MaterialVersionID string            `json:"material_version_id"`
	BlobSHA256        string            `json:"blob_sha256"`
	Generation        int64             `json:"generation"`
	Status            PublicationStatus `json:"status"`
	Attempts          int               `json:"attempts"`
	LastError         string            `json:"last_error,omitempty"`
	CreatedAt         time.Time         `json:"created_at"`
	UpdatedAt         time.Time         `json:"updated_at"`
}

// URIOwnershipConflict фиксирует очищенный отказ по владению без раскрытия содержимого или секретов.
type URIOwnershipConflict struct {
	ID                  int64     `json:"id"`
	VikingURI           string    `json:"viking_uri"`
	OwnerSourceID       string    `json:"owner_source_id"`
	OwnerExternalKey    string    `json:"owner_external_key"`
	ClaimantSourceID    string    `json:"claimant_source_id"`
	ClaimantExternalKey string    `json:"claimant_external_key"`
	Reason              string    `json:"reason"`
	CreatedAt           time.Time `json:"created_at"`
}

// AtomicIngestInput фиксирует очищенную версию материала, опциональную ревизию спецификации,
// ровно одно логическое событие, проверку владения URI и надежное намерение публикации в одной транзакции.
type AtomicIngestInput struct {
	TransitionKey string
	Material      UpsertMaterialInput
	SpecRepoName  string // опционально: repo_id для multi-repo привязки спецификации
	SpecSlug      string // опционально: если не пусто, атомарно обновляет таблицу specs
	SpecTitle     string
	EventKind     contracts.EventKind
	EventSpecID   string
	EventSummary  string
	EventPayload  map[string]any
}

// AtomicIngestResult сообщает результат CommitSourceVersion.
type AtomicIngestResult struct {
	Material     *MaterialRecord
	Spec         *SpecRecord
	Event        *contracts.Event
	Intent       *PublicationIntent
	Ownership    *URIOwnership
	Deduplicated bool
}

// OwnershipTransferInput явно переназначает канонический URI новому владельцу и версии.
type OwnershipTransferInput struct {
	VikingURI      string
	NewSourceID    string
	NewExternalKey string
	NewMaterialID  string
	TransitionKey  string
	ActorID        string
}

// AuditProducerBinding привязывает UUIDv4 producer_id к единственному актору с ролью, отличной от viewer.
type AuditProducerBinding struct {
	ProducerID string    `json:"producer_id"`
	ActorID    string    `json:"actor_id"`
	Active     bool      `json:"active"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// AuditV1EventItem представляет проверенное событие audit.v1, готовое к атомарному сохранению.
type AuditV1EventItem struct {
	EventID     string
	PayloadHash string
	Event       contracts.AuditEvent
}

// AuditV1AckItem возвращается для каждого зафиксированного или идемпотентно совпавшего события.
type AuditV1AckItem struct {
	EventID     string `json:"event_id"`
	PayloadHash string `json:"payload_hash"`
}

// StreamState фиксирует надежную эпоху SSE, границу хранения и видимую после коммита верхнюю отметку (high watermark).
type StreamState struct {
	Epoch             string    `json:"epoch"`
	RetentionBoundary int64     `json:"retention_boundary"`
	HighWatermark     int64     `json:"high_watermark"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// RecoveryItem представляет один неизменяемый элемент на странице снимка recovery.v1.
type RecoveryItem struct {
	Kind  string         `json:"kind"` // "context" | "spec"
	URI   string         `json:"uri"`
	State string         `json:"state"` // "present" | "deleted"
	Value map[string]any `json:"value,omitempty"`
}

// RecoverySnapshotMeta описывает созданный снимок recovery.v1 и его начальную ограниченную аренду.
type RecoverySnapshotMeta struct {
	SnapshotID   string    `json:"snapshot_id"`
	LeaseToken   string    `json:"lease_token"`
	Epoch        string    `json:"epoch"`
	Cursor       int64     `json:"cursor"`
	Boundary     int64     `json:"boundary"`
	ExpiresAt    time.Time `json:"expires_at"`
	MaxExpiresAt time.Time `json:"max_expires_at"`
	PageToken    string    `json:"page_token"`
}

// RecoveryPage содержит одну неизменяемую страницу, возвращаемую POST /api/v1/recovery/pages.
type RecoveryPage struct {
	SnapshotID    string         `json:"snapshot_id"`
	Epoch         string         `json:"epoch"`
	Cursor        int64          `json:"cursor"`
	Items         []RecoveryItem `json:"items"`
	NextPageToken *string        `json:"next_page_token"`
}

// RecoveryLeaseInfo сообщает обновленные границы аренды.
type RecoveryLeaseInfo struct {
	SnapshotID   string    `json:"snapshot_id"`
	Epoch        string    `json:"epoch"`
	Cursor       int64     `json:"cursor"`
	ExpiresAt    time.Time `json:"expires_at"`
	MaxExpiresAt time.Time `json:"max_expires_at"`
}

// ReliabilityRepository расширяет Repository надежными операциями публикации, audit.v1 и recovery.v1.
// Этот интерфейс реализуют как MemoryStore, так и PGStore.
type ReliabilityRepository interface {
	// Срез 1: атомарное восстановление публикаций и владение URI
	CommitSourceVersion(ctx context.Context, in AtomicIngestInput) (*AtomicIngestResult, error)
	TransferURIOwnership(ctx context.Context, in OwnershipTransferInput) (*URIOwnership, *PublicationIntent, error)
	GetURIOwnership(ctx context.Context, vikingURI string) (*URIOwnership, error)
	ListURIOwnership(ctx context.Context) ([]URIOwnership, error)
	ListURIOwnershipConflicts(ctx context.Context, vikingURI string, limit int) ([]URIOwnershipConflict, error)
	ListPendingPublicationIntents(ctx context.Context, limit int) ([]PublicationIntent, error)
	MarkPublicationIntentResult(ctx context.Context, intentID string, status PublicationStatus, sanitizedErr string) error

	// Срез 2: регистрация producer audit.v1 и атомарная идемпотентная пакетная запись
	ProvisionAuditProducer(ctx context.Context, producerID, actorID string, active bool) error
	GetAuditProducer(ctx context.Context, producerID string) (*AuditProducerBinding, error)
	InsertAuditV1Batch(ctx context.Context, producerID, actorID string, items []AuditV1EventItem) ([]AuditV1AckItem, error)

	// Срез 3: порядок SSE по видимости коммитов, граница хранения и снимки/аренды recovery.v1
	GetStreamState(ctx context.Context) (StreamState, error)
	ValidateStreamCursor(ctx context.Context, epoch string, cursor int64) (StreamState, error)
	PruneEvents(ctx context.Context, upToCursor int64) (StreamState, error)
	ResetStreamEpoch(ctx context.Context, newEpoch string) (StreamState, error)
	CreateRecoverySnapshot(ctx context.Context, actorID, scope string, pageSize int, leaseTTL, maxLeaseTTL time.Duration) (*RecoverySnapshotMeta, error)
	GetRecoveryPage(ctx context.Context, actorID, snapshotID, leaseToken, pageToken string, pageSize int) (*RecoveryPage, error)
	RenewRecoveryLease(ctx context.Context, actorID, snapshotID, leaseToken string, extendTTL time.Duration) (*RecoveryLeaseInfo, error)
	ReleaseRecoveryLease(ctx context.Context, actorID, snapshotID, leaseToken string) error
	ValidateRecoveryHandoff(ctx context.Context, actorID, snapshotID, leaseToken, epoch string, cursor int64) (StreamState, func(), error)
}
