// Пакет contracts определяет общие доменные типы для control-plane, harnessd и CLI.
package contracts

import (
	"regexp"
	"strings"
	"time"
)

var (
	reValidAgentKind    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	reValidAgentSession = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
	reValidWorktreeKey  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/@:-]{0,179}$`)
)

// Role управляет контролем доступа в control-plane.
type Role string

const (
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
	RoleViewer Role = "viewer"
)

// Константы вида фактического исполнителя запроса (Principal vs Executor).
const (
	ExecutorHuman  = "human"
	ExecutorAgent  = "agent"
	ExecutorSystem = "system"
)

// ExecutorIdentity описывает фактического исполнителя действия от имени Principal.
type ExecutorIdentity struct {
	Kind          string `json:"kind"`
	AgentKind     string `json:"agent_kind,omitempty"`
	SessionID     string `json:"session_id,omitempty"`
	ExplicitHuman bool   `json:"-"`
}

// NormalizeExecutorKind нормализует вид исполнителя с безопасным значением по умолчанию "human".
func NormalizeExecutorKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case ExecutorAgent:
		return ExecutorAgent
	case ExecutorSystem:
		return ExecutorSystem
	default:
		return ExecutorHuman
	}
}

// SanitizeAgentKind проверяет и нормализует идентификатор агента по строгому ASCII allowlist.
func SanitizeAgentKind(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	if !reValidAgentKind.MatchString(v) {
		return ""
	}
	return v
}

// SanitizeAgentSession проверяет идентификатор сессии агента по строгому ASCII allowlist.
func SanitizeAgentSession(raw string) string {
	v := strings.TrimSpace(raw)
	if !reValidAgentSession.MatchString(v) {
		return ""
	}
	return v
}

// SanitizeWorktreeKey проверяет логический ключ worktree (<repo>/<branch>) без абсолютных путей хоста и обхода "..".
func SanitizeWorktreeKey(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" || strings.HasPrefix(v, "/") || strings.Contains(v, "..") || strings.Contains(v, "\\") {
		return ""
	}
	if !reValidWorktreeKey.MatchString(v) {
		return ""
	}
	return v
}

// NormalizeWorktreeKey нормализует произвольную логическую пару <repo>/<branch> в безопасный ASCII-ключ (<=180 символов).
func NormalizeWorktreeKey(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return ""
	}
	v = strings.ReplaceAll(v, "\\", "/")
	parts := strings.Split(v, "/")
	cleanParts := make([]string, 0, len(parts))
	for _, part := range parts {
		var b strings.Builder
		lastDash := false
		for _, r := range strings.TrimSpace(part) {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
				b.WriteRune(r)
				lastDash = false
			} else if !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
		seg := strings.Trim(b.String(), ".-")
		for strings.Contains(seg, "..") {
			seg = strings.ReplaceAll(seg, "..", ".")
		}
		seg = strings.Trim(seg, ".-")
		if seg != "" {
			cleanParts = append(cleanParts, seg)
		}
	}
	out := strings.Join(cleanParts, "/")
	if len(out) > 180 {
		out = strings.TrimRight(out[:180], "/.-")
	}
	return SanitizeWorktreeKey(out)
}

// SDDPhase определяет, что агенту разрешено изменять в течение сессии.
type SDDPhase string

const (
	PhaseSpec      SDDPhase = "spec"
	PhaseImplement SDDPhase = "implement"
	PhaseReview    SDDPhase = "review"
)

// ContextZone разделяет авторитетные, утвержденные командой и приватные материалы.
type ContextZone string

const (
	ZoneConfirmed ContextZone = "confirmed"
	ZoneTeam      ContextZone = "team"
	ZonePrivate   ContextZone = "private"
)

// ExposureState определяет, доступен ли материал для поиска и включения в бандлы.
type ExposureState string

const (
	ExposureActive  ExposureState = "active"
	ExposureRevoked ExposureState = "revoked"
)

// SpecStatus отслеживает жизненный цикл утверждения спецификации.
type SpecStatus string

const (
	SpecDraft      SpecStatus = "draft"
	SpecApproved   SpecStatus = "approved"
	SpecSuperseded SpecStatus = "superseded"
)

// ProposalKind классифицирует предложения командных знаний, отправленные агентами.
type ProposalKind string

const (
	ProposalDecision  ProposalKind = "decision"
	ProposalNote      ProposalKind = "note"
	ProposalSpecDelta ProposalKind = "spec_delta"
)

// ProposalStatus отслеживает ревью предложения человеком.
type ProposalStatus string

const (
	ProposalPublishing ProposalStatus = "publishing"
	ProposalPending    ProposalStatus = "pending"
	ProposalApproved   ProposalStatus = "approved"
	ProposalRejected   ProposalStatus = "rejected"
)

// EventKind идентифицирует SSE-события реального времени, генерируемые control-plane.
type EventKind string

const (
	EventSpecUpdated              EventKind = "spec.updated"
	EventContextUpdated           EventKind = "context.updated"
	EventProposalCreated          EventKind = "proposal.created"
	EventProposalApproved         EventKind = "proposal.approved"
	EventProposalRejected         EventKind = "proposal.rejected"
	EventAdmissionRecorded        EventKind = "admission.recorded"
	EventTaskCreated              EventKind = "task.created"
	EventTaskUpdated              EventKind = "task.updated"
	EventTaskPinsUpdated          EventKind = "task.pins_updated"
	EventActionPageCreated        EventKind = "action_page.created"
	EventActionPageResponded      EventKind = "action_page.responded"
	EventActionPageClosed         EventKind = "action_page.closed"
	EventWorkflowDecisionRecorded EventKind = "workflow.decision_recorded"
	EventTaskMessagePosted        EventKind = "task_message.posted"
	EventAgentLeaseUpdated        EventKind = "agent_lease.updated"
	EventTaskHandoffUpdated       EventKind = "task_handoff_updated"
)

// TaskStatus определяет жизненный цикл командной задачи в control-plane.
type TaskStatus string

const (
	TaskStatusTodo       TaskStatus = "todo"
	TaskStatusInProgress TaskStatus = "in_progress"
	TaskStatusInReview   TaskStatus = "in_review"
	TaskStatusDone       TaskStatus = "done"
	TaskStatusArchived   TaskStatus = "archived"
)

// IsValidTaskStatus проверяет допустимость статуса задачи.
func IsValidTaskStatus(s TaskStatus) bool {
	switch s {
	case TaskStatusTodo, TaskStatusInProgress, TaskStatusInReview, TaskStatusDone, TaskStatusArchived:
		return true
	default:
		return false
	}
}

// IsValidSDDPhase проверяет допустимость SDD-фазы.
func IsValidSDDPhase(p SDDPhase) bool {
	switch p {
	case PhaseSpec, PhaseImplement, PhaseReview:
		return true
	default:
		return false
	}
}

// PublicActor -- безопасное представление участника команды без хеша токена.
type PublicActor struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Role   Role   `json:"role"`
	Active bool   `json:"active"`
}

// Task представляет командную задачу в control-plane.
type Task struct {
	ID               string     `json:"id"`
	ProjectKey       string     `json:"project_key,omitempty"`
	TicketKey        string     `json:"ticket_key,omitempty"`
	ChangeSlug       string     `json:"change_slug,omitempty"`
	Title            string     `json:"title"`
	Description      string     `json:"description"`
	Status           TaskStatus `json:"status"`
	Phase            SDDPhase   `json:"phase"`
	AssigneeActorID  string     `json:"assignee_actor_id,omitempty"`
	CreatedBy        string     `json:"created_by"`
	SpecID           string     `json:"spec_id,omitempty"`
	SpecSlug         string     `json:"spec_slug,omitempty"`
	SourceProposalID string     `json:"source_proposal_id,omitempty"`
	PinnedURIs       []string   `json:"pinned_uris"`
	PinsCount        int        `json:"pins_count"`
	ProposalsCount   int        `json:"proposals_count"`
	Revision         int64      `json:"revision"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// TaskPinDetail описывает закрепленный за задачей материал с признаком устаревания.
type TaskPinDetail struct {
	MaterialID    string      `json:"material_id"`
	Title         string      `json:"title"`
	VikingURI     string      `json:"viking_uri"`
	Zone          ContextZone `json:"zone"`
	PinnedSHA256  string      `json:"pinned_sha256"`
	LatestSHA256  string      `json:"latest_sha256"`
	Outdated      bool        `json:"outdated"`
	SourceVersion string      `json:"source_version,omitempty"`
}

// WebSession описывает серверную браузерную сессию (сырой токен в структуре не хранится).
type WebSession struct {
	ID         string    `json:"id"`
	ActorID    string    `json:"actor_id"`
	CSRFToken  string    `json:"csrf_token"`
	ExpiresAt  time.Time `json:"expires_at"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
}

// TOCEntry представляет заголовок Markdown, извлеченный для навигации L1.
type TOCEntry struct {
	Level int    `json:"level"`
	Title string `json:"title"`
	Slug  string `json:"slug"`
	Line  int    `json:"line"`
}

// Event сохраняется в таблице events Postgres и передается по SSE.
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

// CheckStep определяет одну детерминированную команду проверки в .ctx/checks.json.
type CheckStep struct {
	Name           string   `json:"name"`
	Command        []string `json:"command"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
}

// ChecksPlan загружается из .ctx/checks.json внутри репозитория.
type ChecksPlan struct {
	MaxStopRetries int         `json:"max_stop_retries,omitempty"`
	Steps          []CheckStep `json:"steps"`
}

// CheckResult фиксирует результат выполнения одного CheckStep.
type CheckResult struct {
	Name       string `json:"name"`
	Passed     bool   `json:"passed"`
	ExitCode   int    `json:"exit_code"`
	DurationMS int64  `json:"duration_ms"`
	Output     string `json:"output,omitempty"`
}

// Admission связывает результаты детерминированной верификации с конкретной спецификацией и SHA коммита.
type Admission struct {
	ID           string        `json:"id"`
	TaskID       string        `json:"task_id,omitempty"`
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

// AuditEvent -- это очищенная телеметрия аудита хуков, загружаемая harnessd в control-plane.
type AuditEvent struct {
	OccurredAt    time.Time `json:"occurred_at"`
	ActorID       string    `json:"actor_id"`
	AgentKind     string    `json:"agent_kind"`
	SessionID     string    `json:"session_id"`
	Phase         SDDPhase  `json:"phase"`
	HookEvent     string    `json:"hook_event"`
	ToolName      string    `json:"tool_name,omitempty"`
	Decision      string    `json:"decision"`
	Audience      string    `json:"audience,omitempty"`
	Reason        string    `json:"reason,omitempty"`
	FilePath      string    `json:"file_path,omitempty"`
	FileSHA256    string    `json:"file_sha256,omitempty"`
	CommandSHA256 string    `json:"command_sha256,omitempty"`
	DurationMS    int64     `json:"duration_ms"`
}
