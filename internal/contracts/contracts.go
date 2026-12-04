// Package contracts defines shared domain types across control-plane, harnessd, and CLI.
package contracts

import "time"

// Role governs access control in control-plane.
type Role string

const (
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
	RoleViewer Role = "viewer"
)

// SDDPhase governs what an agent is allowed to mutate during a session.
type SDDPhase string

const (
	PhaseSpec      SDDPhase = "spec"
	PhaseImplement SDDPhase = "implement"
	PhaseReview    SDDPhase = "review"
)

// ContextZone separates authoritative, team-approved, and private materials.
type ContextZone string

const (
	ZoneConfirmed ContextZone = "confirmed"
	ZoneTeam      ContextZone = "team"
	ZonePrivate   ContextZone = "private"
)

// ExposureState controls whether a material is searchable and included in bundles.
type ExposureState string

const (
	ExposureActive  ExposureState = "active"
	ExposureRevoked ExposureState = "revoked"
)

// SpecStatus tracks approval lifecycle of a specification.
type SpecStatus string

const (
	SpecDraft      SpecStatus = "draft"
	SpecApproved   SpecStatus = "approved"
	SpecSuperseded SpecStatus = "superseded"
)

// ProposalKind classifies agent-submitted team knowledge proposals.
type ProposalKind string

const (
	ProposalDecision  ProposalKind = "decision"
	ProposalNote      ProposalKind = "note"
	ProposalSpecDelta ProposalKind = "spec_delta"
)

// ProposalStatus tracks human review of a proposal.
type ProposalStatus string

const (
	ProposalPublishing ProposalStatus = "publishing"
	ProposalPending    ProposalStatus = "pending"
	ProposalApproved   ProposalStatus = "approved"
	ProposalRejected   ProposalStatus = "rejected"
)

// EventKind identifies real-time SSE events emitted by control-plane.
type EventKind string

const (
	EventSpecUpdated       EventKind = "spec.updated"
	EventContextUpdated    EventKind = "context.updated"
	EventProposalCreated   EventKind = "proposal.created"
	EventProposalRejected  EventKind = "proposal.rejected"
	EventAdmissionRecorded EventKind = "admission.recorded"
)

// TOCEntry represents a Markdown heading extracted for L1 navigation.
type TOCEntry struct {
	Level int    `json:"level"`
	Title string `json:"title"`
	Slug  string `json:"slug"`
	Line  int    `json:"line"`
}

// Event is persisted in Postgres events and streamed over SSE.
type Event struct {
	Seq       int64          `json:"seq"`
	Kind      EventKind      `json:"kind"`
	EntityID  string         `json:"entity_id"`
	SpecID    string         `json:"spec_id,omitempty"`
	Revision  int64          `json:"revision"`
	Summary   string         `json:"summary"`
	Payload   map[string]any `json:"payload,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

// CheckStep defines a single deterministic check command in .harness/checks.json.
type CheckStep struct {
	Name           string   `json:"name"`
	Command        []string `json:"command"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
}

// ChecksPlan is loaded from .harness/checks.json inside a repository.
type ChecksPlan struct {
	MaxStopRetries int         `json:"max_stop_retries,omitempty"`
	Steps          []CheckStep `json:"steps"`
}

// CheckResult records execution of one CheckStep.
type CheckResult struct {
	Name       string `json:"name"`
	Passed     bool   `json:"passed"`
	ExitCode   int    `json:"exit_code"`
	DurationMS int64  `json:"duration_ms"`
	Output     string `json:"output,omitempty"`
}

// Admission binds deterministic verification results to an exact spec and commit SHA.
type Admission struct {
	ID           string        `json:"id"`
	SessionID    string        `json:"session_id"`
	ActorID      string        `json:"actor_id"`
	RepoName     string        `json:"repo_name"`
	BranchName   string        `json:"branch_name"`
	CommitSHA    string        `json:"commit_sha"`
	SpecID       string        `json:"spec_id"`
	SpecSHA256   string        `json:"spec_sha256"`
	ChecksPassed bool          `json:"checks_passed"`
	Checks       []CheckResult `json:"checks"`
	CreatedAt    time.Time     `json:"created_at"`
}

// AuditEvent is redacted hook telemetry uploaded by harnessd to control-plane.
type AuditEvent struct {
	OccurredAt    time.Time `json:"occurred_at"`
	ActorID       string    `json:"actor_id"`
	AgentKind     string    `json:"agent_kind"`
	SessionID     string    `json:"session_id"`
	Phase         SDDPhase  `json:"phase"`
	HookEvent     string    `json:"hook_event"`
	ToolName      string    `json:"tool_name,omitempty"`
	Decision      string    `json:"decision"`
	Reason        string    `json:"reason,omitempty"`
	FilePath      string    `json:"file_path,omitempty"`
	FileSHA256    string    `json:"file_sha256,omitempty"`
	CommandSHA256 string    `json:"command_sha256,omitempty"`
	DurationMS    int64     `json:"duration_ms"`
}
