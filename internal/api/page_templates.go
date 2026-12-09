package api

import (
	"bytes"
	"context"
	"embed"
	"html/template"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

//go:embed templates/*
var templateFS embed.FS

var (
	telegraphBaseCSS  = mustReadTemplateFile("templates/styles.css")
	uiEnhanceJS       = mustReadTemplateFile("templates/ui_enhance.js")
	baseTemplateFuncs = template.FuncMap{
		"baseCSSLink": func() template.HTML {
			return template.HTML(`<link rel="stylesheet" href="` + uiAssets.styles.path + `">`)
		},
		"themeBootScript": func() template.HTML {
			return template.HTML(`<script>(function(){try{var t=localStorage.getItem("sdd_theme");if(t==="light"||t==="dark"){document.documentElement.setAttribute("data-theme",t);}}catch(_){}})();</script>`)
		},
		"topNav": func(active string) template.HTML {
			return template.HTML(hubTopNavHTML(active, navShellView{}))
		},
		"topNavShell": func(active string, shell navShellView) template.HTML {
			return template.HTML(hubTopNavHTML(active, shell))
		},
		"uiFooter": func() template.HTML {
			return template.HTML(hubUIFooterHTML())
		},
		"tocMobile": func(items []tocHeadingView) template.HTML {
			return template.HTML(renderTOCMobileHTML(items))
		},
		"tocDesktop": func(items []tocHeadingView) template.HTML {
			return template.HTML(renderTOCDesktopHTML(items))
		},
	}

	actionPageTmpl     = mustParseEmbeddedTemplate("templates/action_page.html")
	reviewPageTmpl     = mustParseEmbeddedTemplate("templates/review_page.html")
	inboxPageTmpl      = mustParseEmbeddedTemplate("templates/inbox.html")
	threadPageTmpl     = mustParseEmbeddedTemplate("templates/thread.html")
	specsPageTmpl      = mustParseEmbeddedTemplate("templates/specs.html")
	specDetailPageTmpl     = mustParseEmbeddedTemplate("templates/spec_detail.html")
	proposalsPageTmpl      = mustParseEmbeddedTemplate("templates/proposals.html")
	proposalDetailPageTmpl = mustParseEmbeddedTemplate("templates/proposal_detail.html")
	eventsPageTmpl     = mustParseEmbeddedTemplate("templates/events.html")
	teamPageTmpl       = mustParseEmbeddedTemplate("templates/team.html")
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

type navShellView struct {
	ActorID        string
	ActorName      string
	CSRFToken      string
	InboxCount     int
	ProposalsCount int
	AgentsCount    int
	AgentsState    string
	StreamEpoch        string
	StreamCursor       int64
	BreadcrumbTitle    string
	BreadcrumbSubtitle string
	BreadcrumbStatus   string
	BreadcrumbTone     string
}

type navShellOpts struct {
	InboxCount     *int
	ProposalsCount *int
	AgentsCount    *int
	AgentsState    *string
	CSRFToken      string
}

func buildNavShellForAuth(ctx context.Context, repo store.Repository, res *authResult, opts ...navShellOpts) navShellView {
	var actor *store.Actor
	var opt navShellOpts
	if len(opts) > 0 {
		opt = opts[0]
	}
	if res != nil {
		actor = res.Actor
		if opt.CSRFToken == "" && res.Session != nil {
			opt.CSRFToken = res.Session.CSRFToken
		}
	}
	return buildNavShell(ctx, repo, actor, opt)
}

func buildNavShell(ctx context.Context, repo store.Repository, actor *store.Actor, opts ...navShellOpts) navShellView {
	shell := navShellView{}
	if actor == nil {
		return shell
	}
	var opt navShellOpts
	if len(opts) > 0 {
		opt = opts[0]
	}
	shell.ActorID = actor.ID
	shell.ActorName = strings.TrimSpace(actor.Name)
	if shell.ActorName == "" {
		shell.ActorName = actor.ID
	}
	shell.CSRFToken = strings.TrimSpace(opt.CSRFToken)
	if opt.InboxCount != nil {
		shell.InboxCount = *opt.InboxCount
	} else if mine, err := buildUnifiedInbox(ctx, repo, actor, "mine", "", "", "", 100); err == nil {
		shell.InboxCount = len(mine)
	}
	if opt.ProposalsCount != nil {
		shell.ProposalsCount = *opt.ProposalsCount
	} else {
		if pending, err := repo.ListProposals(ctx, contracts.ProposalPending); err == nil {
			shell.ProposalsCount += len(pending)
		}
		if publishing, err := repo.ListProposals(ctx, contracts.ProposalPublishing); err == nil {
			shell.ProposalsCount += len(publishing)
		}
	}
	if opt.AgentsCount != nil && opt.AgentsState != nil {
		shell.AgentsCount = *opt.AgentsCount
		shell.AgentsState = strings.TrimSpace(*opt.AgentsState)
	} else if leases, err := repo.ListAgentLeases(ctx, store.AgentLeaseFilter{ActiveOnly: true, Limit: 50}); err == nil {
		shell.AgentsCount, shell.AgentsState = summarizeAgentsNavStateFromLeases(leases)
	}
	if rel, ok := repo.(store.ReliabilityRepository); ok {
		if st, err := rel.GetStreamState(ctx); err == nil {
			shell.StreamEpoch = st.Epoch
			shell.StreamCursor = st.HighWatermark
		}
	}
	return shell
}

func toViewNavShell(shell navShellView) views.NavShell {
	return views.NavShell{
		ActorID:        shell.ActorID,
		ActorName:      shell.ActorName,
		CSRFToken:      shell.CSRFToken,
		InboxCount:     shell.InboxCount,
		ProposalsCount: shell.ProposalsCount,
		AgentsCount:    shell.AgentsCount,
		AgentsState:    shell.AgentsState,
		StreamEpoch:        shell.StreamEpoch,
		StreamCursor:       shell.StreamCursor,
		BreadcrumbTitle:    shell.BreadcrumbTitle,
		BreadcrumbSubtitle: shell.BreadcrumbSubtitle,
		BreadcrumbStatus:   shell.BreadcrumbStatus,
		BreadcrumbTone:     shell.BreadcrumbTone,
	}
}

func renderComponentToString(c templ.Component) string {
	var buf bytes.Buffer
	if err := c.Render(context.Background(), &buf); err != nil {
		return ""
	}
	return buf.String()
}

func renderTempl(w http.ResponseWriter, ctx context.Context, status int, c templ.Component) {
	renderHTML(w, status, func(buf *bytes.Buffer) error {
		return c.Render(ctx, buf)
	})
}

func renderLoginPage(w http.ResponseWriter, ctx context.Context) {
	renderTempl(w, ctx, http.StatusOK, views.LoginPage(uiAssets.viewPaths()))
}

func hubTopNavHTML(active string, shell navShellView) string {
	return renderComponentToString(views.TopNav(active, toViewNavShell(shell)))
}

func hubUIFooterHTML() string {
	return renderComponentToString(views.UIFooter(uiAssets.viewPaths()))
}

func renderTOCMobileHTML(items []tocHeadingView) string {
	return renderComponentToString(views.TOCMobile(items))
}

func renderTOCDesktopHTML(items []tocHeadingView) string {
	return renderComponentToString(views.TOCDesktop(items))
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
	Selected    bool
}

type reviewAnnotationView struct {
	FilePath       string
	LineRange      string
	RequirementRef string
	Comment        string
}

type actionPageView struct {
	Shell                         navShellView
	TOC                           []tocHeadingView
	ID                            string
	Title                         string
	Subtitle                      string
	GateLevel                     string
	GateLabel                     string
	IsL3                          bool
	CreatedBy                     string
	CreatedByName                 string
	CreatedByBadge                string
	RecipientActorID              string
	RecipientName                 string
	AudienceLabel                 string
	IsRestricted                  bool
	RefLabel                      string
	VersionRef                    string
	LatestVersion                 string
	StaleVersion                  bool
	InboxPath                     string
	ReturnTo                      string
	ThreadPath                    string
	ReviewPath                    string
	SpecPath                      string
	ParentSummary                 string
	ParentPath                    string
	CreatedAt                     string
	TaskLabel                     string
	BodyHTML                      template.HTML
	DocIntroHTML                  template.HTML
	DocSections                   []actionPageDocSectionView
	NextQueueURL                  string
	NextQueueTitle                string
	NextQueueRemaining            int
	InitialAnnCount               int
	Mode                          string
	Options                       []actionPageOptionView
	Sources                       []actionPageSourceView
	AllowComment                  bool
	ContentSHA256                 string
	ShortSHA                      string
	Status                        string
	CSRFToken                     string
	CanRespond                    bool
	ReadOnlyReason                string
	SelectedLabels                []string
	ResponseActor                 string
	ResponseComment               string
	ResponseAnnotations           []reviewAnnotationView
	ResponseTime                  string
	ResponseSHA                   string
	ClosedBy                      string
	ClosedByName                  string
	CloseReason                   string
	ClosedAt                      string
	ErrorMessage                  string
	ErrorField                    string
	IsStaleSHA                    bool
	DraftConfirmL3                bool
	DraftComment                  string
	DraftAnnotationFilePath       string
	DraftAnnotationLineRange      string
	DraftAnnotationRequirementRef string
	DraftAnnotationComment        string
	DraftAnnotationsOpen          bool
}

type reviewReqDiffView struct {
	Key        string
	Text       string
	Status     string
	StatusKind string
	Editorial  bool
	Prev       string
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
	Shell               navShellView
	TaskID              string
	Snapshot            string
	Title               string
	Description         string
	StatusBadge         string
	ReturnTo            string
	InboxPath           string
	NextQueueURL        string
	NextQueueTitle      string
	NextQueueRemaining  int
	Revision            int64
	ActionLabel         string
	EffectText          string
	VersionSHA          string
	ReviewerID          string
	ReviewerName        string
	ReviewerPublicKey   string
	CanSign             bool
	CSRFToken           string
	ClosedReceipt       string
	ClosedNotice        string
	RecordedAnnotations []reviewAnnotationView
	ErrorMessage        string
	Requirements        []reviewReqDiffView
	Questions           []reviewQuestionView
	Sources             []reviewSourceView
	HasSpec             bool
	SubmissionID        string
	SubmissionActor     string
	SubmissionCoverage  string
	AssignmentID        string
	AssignmentAssignee  string
	AssignmentReqs      string
	AssignmentOutcome   string
	AssignmentCrit      string
	SubmissionResult    string
	SubmissionCheck     string
	ReturnReason        string
	RawSnapshotText     string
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
	NeedsAction      bool
	WaitingDuration  string
	ActionLabel      string
}

type activeAgentLeaseView struct {
	WorktreeKey       string
	Branch            string
	ActorName         string
	AgentBadge        string
	Phase             string
	PhaseLabel        string
	State             string
	StateLabel        string
	IsWaiting         bool
	WaitingPagePath   string
	TaskPath          string
	TaskTitle         string
	TicketKey         string
	ActivitySummary   string
	TaskProgress      string
	StatusNote        string
	ConflictSummary   string
	HeartbeatAt       string
	HeartbeatRelative string
	CanRelease        bool
}

type inboxPageView struct {
	Shell                navShellView
	ActorID              string
	ActorName            string
	CSRFToken            string
	ActiveSelectionLabel string
	Scope                string
	Gate                 string
	Query                string
	HasQuery             bool
	FilterTaskID         string
	FilterTaskLabel      string
	CurrentURL           string
	MineURL              string
	WaitingURL           string
	AllURL               string
	MineCount            int
	WaitingCount         int
	AllCount             int
	GateAllURL           string
	GateL3URL            string
	GateL2URL            string
	GateL1URL            string
	GateL0URL            string
	ClearSearchURL       string
	ClearTaskURL         string
	EmptyTitle           string
	EmptyBody            string
	EmptyActionLabel     string
	EmptyActionURL       string
	TwoZoneMode          bool
	ActionItems          []inboxItemView
	BackgroundItems      []inboxItemView
	Items                []inboxItemView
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
	FromAddress      string
	ToAddress        string
	RecipientKind    string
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
	ReplyExcerpt     string
	CreatedAt        string
	IsCompactL0      bool
	RepeatCount      int
}

type threadHandoffView struct {
	ID             string
	Status         string
	StatusLabel    string
	FromActorID    string
	FromName       string
	FromBadge      string
	ToActorID      string
	ToName         string
	Capability     string
	WorktreeKey    string
	TransferLease  bool
	Summary        string
	ContextRefs    []string
	ResolutionNote string
	AcceptedByName string
	ResolvedByName string
	CanAccept      bool
	CanComplete    bool
	CanDecline     bool
	CreatedAt      string
}

type threadPipelineStepView struct {
	Key       string
	Label     string
	State     string // "done", "current", "upcoming"
	IsDone    bool
	IsCurrent bool
}

type threadTimelineItemView struct {
	Kind    string // "checkpoint" or "message"
	Page    *threadTaskPageView
	Message *threadMessageView
}

type threadPageView struct {
	Shell               navShellView
	TOC                 []tocHeadingView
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
	PipelineSteps       []threadPipelineStepView
	ActiveAgents        []activeAgentLeaseView
	View                string
	ViewAllURL          string
	ViewDocsURL         string
	ViewMessagesURL     string
	DocsCount           int
	MessagesCount       int
	DecisionNotes       []threadMessageView
	TaskPages           []threadTaskPageView
	Handoffs            []threadHandoffView
	Messages            []threadMessageView
	Timeline            []threadTimelineItemView
	RecipientOptions    []threadRecipientOptionView
	CurrentActorID        string
	CanReply              bool
	CSRFToken             string
	ErrorMessage          string
	TaskContextItems      []taskContextItemView
	SourceProposalID      string
	Subscriptions         []store.TaskSubscription
	IsSubscribed          bool
	CanToggleSubscription bool
}

type taskContextItemView struct {
	Title      string
	VikingURI  string
	ShortSHA   string
	FullSHA    string
	AbstractL0 string
	URLPath    string
}

type relatedDecisionView struct {
	Title      string
	VikingURI  string
	ShortSHA   string
	AbstractL0 string
}

type specOverviewItemView struct {
	Slug              string
	Title             string
	Excerpt           string
	RequirementCount  int
	ScenarioCount     int
	Status            string
	StatusLabel       string
	Revision          int64
	FullSHA           string
	ShortSHA          string
	ApprovedBy        string
	MaintainerActorID string
	MaintainerName    string
	URLPath           string
	UpdatedAt         string
}

type maintainerRowView struct {
	Capability      string
	Assigned        bool
	ReviewerActorID string
	ReviewerName    string
	UpdatedAt       string
}

type specsOverviewPageView struct {
	Shell            navShellView
	ActorID          string
	ActorName        string
	IsAdmin          bool
	CSRFToken        string
	Status           string
	Query            string
	HasQuery         bool
	AllURL           string
	ApprovedURL      string
	DraftURL         string
	SupersededURL    string
	AllCount         int
	ApprovedCount    int
	DraftCount       int
	SupersededCount  int
	ClearSearchURL   string
	EmptyTitle       string
	EmptyBody        string
	EmptyActionLabel string
	EmptyActionURL   string
	Items            []specOverviewItemView
	Maintainers      []maintainerRowView
	CapabilityRows   []maintainerRowView
	ActorOptions     []threadRecipientOptionView
}

type specDetailPageView struct {
	Shell            navShellView
	TOC              []tocHeadingView
	Slug             string
	Title            string
	Status           string
	StatusLabel      string
	Revision         int64
	CurrentSHA256    string
	ShortSHA         string
	ApprovedBy       string
	ApprovedSHA256   string
	UpdatedAt        string
	BodyHTML         template.HTML
	AbstractL0       string
	OverviewHTML     template.HTML
	RelatedDecisions []relatedDecisionView
	CanOpenDecision  bool
	CanonicalPath    string
	OpenDecisionPath string
	CSRFToken        string
}

type proposalOverviewItemView struct {
	ID               string
	Title            string
	Kind             string
	KindLabel        string
	Status           string
	StatusLabel      string
	IsPending        bool
	IsRejected       bool
	AuthorActorID    string
	AuthorName       string
	AuthorBadge      string
	ReviewedBy       string
	ReviewedByName   string
	FullSHA          string
	ShortSHA         string
	Snippet          string
	BodyHTML         template.HTML
	DecisionPagePath string
	OpenDecisionPath string
	PrimaryHref      string
	ApprovePath      string
	RejectPath       string
	CreatedAt        string
}

type proposalsOverviewPageView struct {
	Shell            navShellView
	ActorID          string
	ActorName        string
	CanOpen          bool
	CanApprove       bool
	CSRFToken        string
	Status           string
	Query            string
	HasQuery         bool
	AllURL           string
	PendingURL       string
	ApprovedURL      string
	RejectedURL      string
	AllCount         int
	PendingCount     int
	ApprovedCount    int
	RejectedCount    int
	ClearSearchURL   string
	EmptyTitle       string
	EmptyBody        string
	EmptyActionLabel string
	EmptyActionURL   string
	Items            []proposalOverviewItemView
}

type proposalDetailPageView struct {
	Shell            navShellView
	TOC              []tocHeadingView
	ID               string
	ShortID          string
	Title            string
	Kind             string
	KindLabel        string
	Status           string
	StatusLabel      string
	IsPending        bool
	IsRejected       bool
	AuthorActorID    string
	AuthorName       string
	AuthorBadge      string
	ReviewedBy       string
	ReviewedByName   string
	Reason           string
	FullSHA          string
	ShortSHA         string
	TaskUUID         string
	TaskLabel        string
	TaskPath         string
	CreatedAt        string
	BodyHTML         template.HTML
	DecisionPagePath string
	OpenDecisionPath string
	ApprovePath      string
	RejectPath       string
	CanonicalPath    string
	CanOpen          bool
	CanApprove       bool
	CSRFToken        string
}
