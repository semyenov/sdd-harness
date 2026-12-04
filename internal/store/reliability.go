package store

import (
	"context"
	"errors"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

// PublicationStatus tracks remote projection publication state separately from PostgreSQL commit.
type PublicationStatus string

const (
	PublicationPending    PublicationStatus = "pending"
	PublicationConfirmed  PublicationStatus = "confirmed"
	PublicationSuperseded PublicationStatus = "superseded"
	PublicationDegraded   PublicationStatus = "degraded"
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

// URIOwnership records the single authoritative owner and publication convergence state for a canonical URI.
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

// PublicationIntent tracks one durable remote publication attempt for a committed material version.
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

// URIOwnershipConflict records a sanitized ownership rejection without exposing content or secrets.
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

// AtomicIngestInput commits a sanitized material version, optional spec revision,
// exactly one logical event, URI ownership check, and durable publication intent in one transaction.
type AtomicIngestInput struct {
	TransitionKey string
	Material      UpsertMaterialInput
	SpecSlug      string // optional: when non-empty, updates specs table atomically
	SpecTitle     string
	EventKind     contracts.EventKind
	EventSummary  string
	EventPayload  map[string]any
}

// AtomicIngestResult reports the outcome of CommitSourceVersion.
type AtomicIngestResult struct {
	Material    *MaterialRecord
	Spec        *SpecRecord
	Event       *contracts.Event
	Intent      *PublicationIntent
	Ownership   *URIOwnership
	Deduplicated bool
}

// OwnershipTransferInput explicitly reassigns a canonical URI to a new owner and version.
type OwnershipTransferInput struct {
	VikingURI         string
	NewSourceID       string
	NewExternalKey    string
	NewMaterialID     string
	TransitionKey     string
	ActorID           string
}

// AuditProducerBinding binds a UUIDv4 producer_id to a single non-viewer actor_id.
type AuditProducerBinding struct {
	ProducerID string    `json:"producer_id"`
	ActorID    string    `json:"actor_id"`
	Active     bool      `json:"active"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// AuditV1EventItem represents a validated audit.v1 event ready for atomic storage.
type AuditV1EventItem struct {
	EventID     string
	PayloadHash string
	Event       contracts.AuditEvent
}

// AuditV1AckItem is returned for each committed or idempotently matched event.
type AuditV1AckItem struct {
	EventID     string `json:"event_id"`
	PayloadHash string `json:"payload_hash"`
}

// StreamState captures the durable SSE epoch, retention boundary, and commit-visible high watermark.
type StreamState struct {
	Epoch             string    `json:"epoch"`
	RetentionBoundary int64     `json:"retention_boundary"`
	HighWatermark     int64     `json:"high_watermark"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// RecoveryItem represents one immutable item in a recovery.v1 snapshot page.
type RecoveryItem struct {
	Kind  string         `json:"kind"` // "context" | "spec"
	URI   string         `json:"uri"`
	State string         `json:"state"` // "present" | "deleted"
	Value map[string]any `json:"value,omitempty"`
}

// RecoverySnapshotMeta describes a created recovery.v1 snapshot and its initial bounded lease.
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

// RecoveryPage holds one immutable page returned by POST /api/v1/recovery/pages.
type RecoveryPage struct {
	SnapshotID    string         `json:"snapshot_id"`
	Epoch         string         `json:"epoch"`
	Cursor        int64          `json:"cursor"`
	Items         []RecoveryItem `json:"items"`
	NextPageToken *string        `json:"next_page_token"`
}

// RecoveryLeaseInfo reports renewed lease bounds.
type RecoveryLeaseInfo struct {
	SnapshotID   string    `json:"snapshot_id"`
	Epoch        string    `json:"epoch"`
	Cursor       int64     `json:"cursor"`
	ExpiresAt    time.Time `json:"expires_at"`
	MaxExpiresAt time.Time `json:"max_expires_at"`
}

// ReliabilityRepository extends Repository with durable publication, audit.v1, and recovery.v1 operations.
// Both MemoryStore and PGStore implement this interface.
type ReliabilityRepository interface {
	// Slice 1: Atomic publication recovery and URI ownership
	CommitSourceVersion(ctx context.Context, in AtomicIngestInput) (*AtomicIngestResult, error)
	TransferURIOwnership(ctx context.Context, in OwnershipTransferInput) (*URIOwnership, *PublicationIntent, error)
	GetURIOwnership(ctx context.Context, vikingURI string) (*URIOwnership, error)
	ListURIOwnership(ctx context.Context) ([]URIOwnership, error)
	ListURIOwnershipConflicts(ctx context.Context, vikingURI string, limit int) ([]URIOwnershipConflict, error)
	ListPendingPublicationIntents(ctx context.Context, limit int) ([]PublicationIntent, error)
	MarkPublicationIntentResult(ctx context.Context, intentID string, status PublicationStatus, sanitizedErr string) error

	// Slice 2: audit.v1 producer provisioning and atomic idempotent batch ingestion
	ProvisionAuditProducer(ctx context.Context, producerID, actorID string, active bool) error
	GetAuditProducer(ctx context.Context, producerID string) (*AuditProducerBinding, error)
	InsertAuditV1Batch(ctx context.Context, producerID, actorID string, items []AuditV1EventItem) ([]AuditV1AckItem, error)

	// Slice 3: Commit-visible SSE ordering, retention boundary, and recovery.v1 snapshots/leases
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
