package contracts

import "time"

// ConnectorKind identifies an external communication connector managed by ctx-serve.
type ConnectorKind string

const (
	ConnectorKindOWA   ConnectorKind = "owa"
	ConnectorKindAChat ConnectorKind = "achat"
)

// ConnectorIngestTrigger defines explicit parameters for server-side read-only ingestion.
type ConnectorIngestTrigger struct {
	Kind      ConnectorKind `json:"kind"`
	TargetIDs []string      `json:"target_ids,omitempty"`
	Since     *time.Time    `json:"since,omitempty"`
	MaxItems  int           `json:"max_items,omitempty"`
	TaskID    string        `json:"task_id,omitempty"`
	ActorID   string        `json:"actor_id,omitempty"`
}

// ConnectorStatus reports safe operational status without exposing any credentials or secret URLs.
type ConnectorStatus struct {
	Kind                   ConnectorKind `json:"kind"`
	Enabled                bool          `json:"enabled"`
	LastSyncAt             *time.Time    `json:"last_sync_at,omitempty"`
	LastErrorCode          string        `json:"last_error_code,omitempty"`
	BlockedSecretsCount    int           `json:"blocked_secrets_count"`
	NotificationsSentCount int           `json:"notifications_sent_count"`
}

// NotificationEvent represents an outbound L1-L3 notification payload (compact summary, no raw dump).
type NotificationEvent struct {
	GateLevel      string `json:"gate_level"` // L0, L1, L2, L3
	EntityID       string `json:"entity_id"`
	Title          string `json:"title"`
	Summary        string `json:"summary"`
	WebURL         string `json:"web_url"`
	IdempotencyKey string `json:"idempotency_key"`
	Digest         bool   `json:"digest,omitempty"`
}
