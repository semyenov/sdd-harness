package api

import (
	"bytes"
	"embed"
	"html/template"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

//go:embed templates/*
var templateFS embed.FS

var (
	safeMarkdown = goldmark.New(
		goldmark.WithExtensions(extension.GFM),
	)
	telegraphBaseCSS = mustReadTemplateFile("templates/styles.css")
	baseTemplateFuncs = template.FuncMap{
		"baseCSS": func() template.CSS {
			return template.CSS(telegraphBaseCSS)
		},
		"topNav": func(active string) template.HTML {
			return template.HTML(hubTopNavHTML(active))
		},
	}

	loginPageTmpl      = mustParseEmbeddedTemplate("templates/login.html")
	actionPageTmpl     = mustParseEmbeddedTemplate("templates/action_page.html")
	reviewPageTmpl     = mustParseEmbeddedTemplate("templates/review_page.html")
	inboxPageTmpl      = mustParseEmbeddedTemplate("templates/inbox.html")
	threadPageTmpl     = mustParseEmbeddedTemplate("templates/thread.html")
	tasksPageTmpl      = mustParseEmbeddedTemplate("templates/tasks.html")
	specsPageTmpl      = mustParseEmbeddedTemplate("templates/specs.html")
	specDetailPageTmpl = mustParseEmbeddedTemplate("templates/spec_detail.html")
	proposalsPageTmpl  = mustParseEmbeddedTemplate("templates/proposals.html")
)

func mustReadTemplateFile(name string) string {
	raw, err := templateFS.ReadFile(name)
	if err != nil {
		panic("embed template read " + name + ": " + err.Error())
	}
	return string(raw)
}

func mustParseEmbeddedTemplate(name string) *template.Template {
	raw := mustReadTemplateFile(name)
	return template.Must(template.New(name).Funcs(baseTemplateFuncs).Parse(raw))
}

func renderSafeMarkdown(src string) (template.HTML, error) {
	var buf bytes.Buffer
	if err := safeMarkdown.Convert([]byte(src), &buf); err != nil {
		return "", err
	}
	return template.HTML(buf.String()), nil
}

func hubTopNavHTML(active string) string {
	cls := func(name string) string {
		if active == name {
			return ` class="active"`
		}
		return ""
	}
	return `<nav class="tg-topnav" aria-label="Разделы">` +
		`<span class="tg-brand">SDD Harness</span>` +
		`<span class="tg-topnav-links">` +
		`<a href="/inbox"` + cls("inbox") + `>Входящие</a>` +
		`<a href="/tasks"` + cls("tasks") + `>Задачи</a>` +
		`<a href="/proposals"` + cls("proposals") + `>Предложения</a>` +
		`<a href="/specs"` + cls("specs") + `>Спецификации</a>` +
		`</span>` +
		`</nav>`
}

func shortSHA(sha string) string {
	s := strings.TrimSpace(sha)
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func truncateSnippet(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}

type actionPageSourceView struct {
	Title      string
	URI        string
	MaterialID string
	ShortSHA   string
	Status     string
}

type actionPageOptionView struct {
	ID          string
	Label       string
	Description string
	Style       string
}

type reviewAnnotationView struct {
	FilePath       string
	LineRange      string
	RequirementRef string
	Comment        string
}

type actionPageView struct {
	ID                  string
	Title               string
	Subtitle            string
	GateLevel           string
	GateLabel           string
	IsL3                bool
	CreatedBy           string
	CreatedByName       string
	CreatedByBadge      string
	RecipientActorID    string
	RecipientName       string
	AudienceLabel       string
	IsRestricted        bool
	RefLabel            string
	VersionRef          string
	LatestVersion       string
	StaleVersion        bool
	InboxPath           string
	ThreadPath          string
	ReviewPath          string
	ParentSummary       string
	ParentPath          string
	CreatedAt           string
	TaskLabel           string
	BodyHTML            template.HTML
	Mode                string
	Options             []actionPageOptionView
	Sources             []actionPageSourceView
	AllowComment        bool
	ContentSHA256       string
	ShortSHA            string
	Status              string
	CSRFToken           string
	CanRespond          bool
	ReadOnlyReason      string
	SelectedLabels      []string
	ResponseActor       string
	ResponseComment     string
	ResponseAnnotations []reviewAnnotationView
	ResponseTime        string
	ResponseSHA         string
	ClosedBy            string
	ClosedByName        string
	CloseReason         string
	ClosedAt            string
	ErrorMessage        string
}

type reviewReqDiffView struct {
	Key       string
	Text      string
	Status    string
	Editorial bool
	Prev      string
}

type reviewQuestionView struct {
	Text         string
	Requirements string
	StatusText   string
}

type reviewSourceView struct {
	MaterialID string
	Version    string
	Status     string
}

type reviewPageView struct {
	TaskID             string
	Snapshot           string
	Title              string
	Description        string
	StatusBadge        string
	Revision           int64
	ActionLabel        string
	EffectText         string
	VersionSHA         string
	ReviewerID         string
	ReviewerName       string
	ReviewerPublicKey  string
	CanSign            bool
	CSRFToken          string
	ClosedReceipt       string
	ClosedNotice        string
	RecordedAnnotations []reviewAnnotationView
	ErrorMessage        string
	Requirements       []reviewReqDiffView
	Questions          []reviewQuestionView
	Sources            []reviewSourceView
	HasSpec            bool
	SubmissionID       string
	SubmissionActor    string
	SubmissionCoverage string
	AssignmentID       string
	AssignmentAssignee string
	AssignmentReqs     string
	AssignmentOutcome  string
	AssignmentCrit     string
	SubmissionResult   string
	SubmissionCheck    string
	ReturnReason       string
	RawSnapshotText    string
}

type inboxItemView struct {
	ID               string
	TypeLabel        string
	ItemType         string
	GateLevel        string
	GateLabel        string
	IsL3             bool
	StatusLabel      string
	IsAnswered       bool
	IsClosed         bool
	CanQuickRespond  bool
	PageSHA256       string
	QuickOptions     []actionPageOptionView
	ResponseSummary  string
	TaskLabel        string
	Title            string
	Subtitle         string
	URLPath          string
	AuthorActorID    string
	AuthorName       string
	AuthorBadge      string
	RecipientActorID string
	RecipientName    string
	AudienceLabel    string
	IsRestricted     bool
	RefLabel         string
	LatestVersion    string
	StaleVersion     bool
	MessageCount     int
	UpdatedAt        string
}

type activeAgentLeaseView struct {
	WorktreeKey     string
	Branch          string
	ActorName       string
	AgentBadge      string
	Phase           string
	State           string
	StateLabel      string
	IsWaiting       bool
	WaitingPagePath string
	TaskPath        string
	ConflictSummary string
	HeartbeatAt     string
	CanRelease      bool
}

type inboxPageView struct {
	ActorID          string
	ActorName        string
	CSRFToken        string
	ActiveAgents     []activeAgentLeaseView
	Scope            string
	Gate             string
	Query            string
	HasQuery         bool
	FilterTaskID     string
	FilterTaskLabel  string
	CurrentURL       string
	MineURL          string
	WaitingURL       string
	AllURL           string
	GateAllURL       string
	GateL3URL        string
	GateL2URL        string
	GateL1URL        string
	GateL0URL        string
	ClearSearchURL   string
	ClearTaskURL     string
	EmptyTitle       string
	EmptyBody        string
	EmptyActionLabel string
	EmptyActionURL   string
	Items            []inboxItemView
}

type threadTaskPageView struct {
	ID                  string
	Title               string
	Subtitle            string
	GateLevel           string
	GateLabel           string
	IsL3                bool
	Path                string
	CreatedByName       string
	CreatedByBadge      string
	RecipientName       string
	AudienceLabel       string
	IsRestricted        bool
	RefLabel            string
	VersionRef          string
	LatestVersion       string
	StaleVersion        bool
	StatusLabel         string
	IsAnswered          bool
	IsClosed            bool
	OpenByDefault       bool
	BodyHTML            template.HTML
	ResponseSummary     string
	ResponseComment     string
	ResponseAnnotations []reviewAnnotationView
	ResponseTime        string
	CreatedAt           string
}

type threadRecipientOptionView struct {
	ID    string
	Label string
}

type threadMessageView struct {
	ID               string
	ShortID          string
	ParentID         string
	Depth            int
	AuthorActorID    string
	AuthorName       string
	AuthorKind       string
	AuthorKindLabel  string
	RecipientActorID string
	RecipientName    string
	AudienceLabel    string
	IsRestricted     bool
	Kind             string
	KindLabel        string
	RefLabel         string
	VersionRef       string
	LatestVersion    string
	StaleVersion     bool
	ActionPagePath   string
	DecisionID       string
	BodyHTML         template.HTML
	QuoteText        string
	CreatedAt        string
}

type threadHandoffView struct {
	ID              string
	Status          string
	StatusLabel     string
	FromActorID     string
	FromName        string
	FromBadge       string
	ToActorID       string
	ToName          string
	Capability      string
	WorktreeKey     string
	TransferLease   bool
	Summary         string
	ContextRefs     []string
	ResolutionNote  string
	AcceptedByName  string
	ResolvedByName  string
	CanAccept       bool
	CanComplete     bool
	CanDecline      bool
	CreatedAt       string
}

type threadPageView struct {
	TaskID              string
	TaskLabel           string
	TaskTitle           string
	TaskDescriptionHTML template.HTML
	TaskStatusLabel     string
	TaskCreatedByName   string
	TaskAssigneeName    string
	LatestVersion       string
	ReviewPath          string
	AudienceLabel       string
	TaskPages           []threadTaskPageView
	Handoffs            []threadHandoffView
	Messages            []threadMessageView
	RecipientOptions    []threadRecipientOptionView
	CurrentActorID      string
	CanReply            bool
	CSRFToken           string
	ErrorMessage        string
}

type taskOverviewItemView struct {
	ID              string
	TicketKey       string
	Title           string
	Description     string
	Status          string
	AssigneeActorID string
	CreatedBy       string
	LatestVersion   string
	ThreadPath      string
	ArchivePath     string
	ReviewPath      string
	OpenPageCount    int
	TotalPageCount   int
	MessageCount     int
	ActiveAgentBadge string
	ActiveAgentState string
	UpdatedAt        string
}

type tasksOverviewPageView struct {
	ActorID      string
	ActorName    string
	CSRFToken    string
	ActiveAgents []activeAgentLeaseView
	Items        []taskOverviewItemView
}

type specOverviewItemView struct {
	Slug       string
	Title      string
	Status     string
	Revision   int64
	ShortSHA   string
	ApprovedBy string
	URLPath    string
	UpdatedAt  string
}

type maintainerRowView struct {
	Capability      string
	ReviewerActorID string
	ReviewerName    string
	UpdatedAt       string
}

type specsOverviewPageView struct {
	ActorID      string
	ActorName    string
	IsAdmin      bool
	CSRFToken    string
	Items        []specOverviewItemView
	Maintainers  []maintainerRowView
	ActorOptions []threadRecipientOptionView
}

type specDetailPageView struct {
	Slug             string
	Title            string
	Status           string
	Revision         int64
	CurrentSHA256    string
	ShortSHA         string
	ApprovedBy       string
	ApprovedSHA256   string
	UpdatedAt        string
	BodyHTML         template.HTML
	CanOpenDecision  bool
	OpenDecisionPath string
	CSRFToken        string
}

type proposalOverviewItemView struct {
	ID               string
	Title            string
	Kind             string
	Status           string
	IsPending        bool
	AuthorActorID    string
	AuthorName       string
	AuthorBadge      string
	ReviewedBy       string
	ReviewedByName   string
	ShortSHA         string
	Snippet          string
	DecisionPagePath string
	OpenDecisionPath string
	CreatedAt        string
}

type proposalsOverviewPageView struct {
	ActorID   string
	ActorName string
	CanOpen   bool
	CSRFToken string
	Items     []proposalOverviewItemView
}
