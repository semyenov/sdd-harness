package api

import (
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// TaskMessageDTO расширяет TaskMessage метаданными актуальности версии и явной меткой untrusted_content.
type TaskMessageDTO struct {
	store.TaskMessage
	LatestVersion    string `json:"latest_version,omitempty"`
	StaleVersion     bool   `json:"stale_version,omitempty"`
	UntrustedContent bool   `json:"untrusted_content"`
	MessagePath      string `json:"message_path"`
}

// InboxItem представляет один элемент в едином входящем ящике (/inbox и GET /api/v1/inbox).
type InboxItem struct {
	ItemType         string    `json:"item_type"` // "action_page", "review", "thread"
	ID               string    `json:"id"`
	TaskID           string    `json:"task_id,omitempty"`
	TaskLabel        string    `json:"task_label,omitempty"`
	Title            string    `json:"title"`
	Subtitle         string    `json:"subtitle,omitempty"`
	URLPath          string    `json:"url_path"`
	AuthorActorID    string    `json:"author_actor_id,omitempty"`
	AuthorKind       string    `json:"author_kind,omitempty"`
	AuthorAgent      string    `json:"author_agent,omitempty"`
	FromAddress      string    `json:"from_address,omitempty"`
	ToAddress        string    `json:"to_address,omitempty"`
	RecipientKind    string    `json:"recipient_kind,omitempty"`
	RecipientActorID string    `json:"recipient_actor_id,omitempty"`
	Audience         string    `json:"audience"`
	Kind             string    `json:"kind,omitempty"`
	GateLevel        string    `json:"gate_level,omitempty"`
	RequirementRef   string    `json:"requirement_ref,omitempty"`
	VersionRef       string    `json:"version_ref,omitempty"`
	LatestVersion    string    `json:"latest_version,omitempty"`
	StaleVersion     bool      `json:"stale_version,omitempty"`
	MessageCount     int       `json:"message_count,omitempty"`
	Status           string    `json:"status"`
	ResponseSummary  string    `json:"response_summary,omitempty"`
	UpdatedAt        time.Time `json:"updated_at"`
	// Внутренние метаданные для SSR 1-клик ответа L1 в /inbox (не сериализуются в JSON API).
	PageSHA256  string                   `json:"-"`
	PageMode    string                   `json:"-"`
	PageOptions []store.ActionPageOption `json:"-"`
	PageKind    string                   `json:"-"`
}

type PostTaskMessageInput struct {
	ID   string `path:"id" format:"uuid"`
	Body struct {
		ParentID             string `json:"parent_id,omitempty"`
		IdempotencyKey       string `json:"idempotency_key,omitempty" maxLength:"128"`
		ToAddress            string `json:"to_address,omitempty" maxLength:"220"`
		RecipientActorID     string `json:"recipient_actor_id,omitempty"`
		RecipientSessionID   string `json:"recipient_session_id,omitempty" maxLength:"128"`
		RecipientWorktreeKey string `json:"recipient_worktree_key,omitempty" maxLength:"180"`
		Audience             string `json:"audience,omitempty" enum:",team,restricted"`
		Kind                 string `json:"kind,omitempty" enum:",question,reply,handoff,status_note,consult,draft_answer"`
		RequirementRef       string `json:"requirement_ref,omitempty" maxLength:"64"`
		VersionRef           string `json:"version_ref,omitempty" maxLength:"64"`
		Capability           string `json:"capability,omitempty" maxLength:"128"`
		BodyMarkdown         string `json:"body_markdown" minLength:"1"`
	}
}

type PostTaskMessageOutput struct {
	Body struct {
		Message       TaskMessageDTO `json:"message"`
		ThreadPath    string         `json:"thread_path"`
		MessagePath   string         `json:"message_path"`
		ActionPageID  string         `json:"action_page_id,omitempty"`
		ActionPageURL string         `json:"action_page_url,omitempty"`
	}
}

type ListTaskMessagesInput struct {
	ID    string `path:"id" format:"uuid"`
	Limit int    `query:"limit"`
}

type ListTaskMessagesOutput struct {
	Body struct {
		TaskID        string           `json:"task_id"`
		TaskLabel     string           `json:"task_label,omitempty"`
		LatestVersion string           `json:"latest_version,omitempty"`
		ThreadPath    string           `json:"thread_path,omitempty"`
		ReviewPath    string           `json:"review_path,omitempty"`
		Messages      []TaskMessageDTO `json:"messages"`
	}
}

type GetInboxInput struct {
	Scope  string `query:"scope"` // mine (default), waiting, all
	Gate   string `query:"gate"`  // L3, L2, L1, L0
	TaskID string `query:"task_id"`
	Q      string `query:"q"`
	Limit  int    `query:"limit"`
}

type GetInboxOutput struct {
	Body struct {
		ActorID string      `json:"actor_id"`
		Scope   string      `json:"scope"`
		Items   []InboxItem `json:"items"`
	}
}

type UpsertMaintainerInput struct {
	Capability string `path:"capability" minLength:"1" maxLength:"128"`
	Body       struct {
		ReviewerActorID string `json:"reviewer_actor_id" minLength:"1"`
	}
}

type MaintainerOutput struct {
	Body store.CapabilityMaintainer
}

type MaintainerEntry struct {
	Capability      string    `json:"capability"`
	ReviewerActorID string    `json:"reviewer_actor_id"`
	ReviewerName    string    `json:"reviewer_name,omitempty"`
	ReviewerRole    string    `json:"reviewer_role,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type ListMaintainersOutput struct {
	Body struct {
		Maintainers []MaintainerEntry `json:"maintainers"`
	}
}

type DeleteMaintainerInput struct {
	Capability string `path:"capability" minLength:"1" maxLength:"128"`
}

type DeleteMaintainerOutput struct {
	Body struct {
		Capability string `json:"capability"`
		Deleted    bool   `json:"deleted"`
	}
}

type ResolveMaintainerInput struct {
	Capability string `query:"capability"`
	TaskID     string `query:"task_id"`
}

type ResolveMaintainerOutput struct {
	Body struct {
		Capability      string `json:"capability,omitempty"`
		ReviewerActorID string `json:"reviewer_actor_id,omitempty"`
		Source          string `json:"source"` // "maintainer", "task_assignee", "admin_fallback", "none"
	}
}

func registerTaskMailRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "post-task-message",
		Method:      http.MethodPost,
		Path:        "/api/v1/tasks/{id}/messages",
		Summary:     "Отправить сообщение в асинхронный тред задачи",
	}, makePostTaskMessageHandler(deps))

	huma.Register(api, huma.Operation{
		OperationID: "list-task-messages",
		Method:      http.MethodGet,
		Path:        "/api/v1/tasks/{id}/messages",
		Summary:     "Прочитать тред переписки задачи с метаданными актуальности версии",
	}, makeListTaskMessagesHandler(deps))

	huma.Register(api, huma.Operation{
		OperationID: "get-inbox",
		Method:      http.MethodGet,
		Path:        "/api/v1/inbox",
		Summary:     "Единый список входящих вопросов /pages/{id}, согласований /reviews/{id} и тредов задач",
	}, makeGetInboxHandler(deps))

	registerMaintainerRoutes(api, deps)
}
