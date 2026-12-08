package api

import (
	"context"
	"embed"
	stdhtml "html"
	"html/template"
	"strconv"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

//go:embed templates/*
var templateFS embed.FS

var (
	telegraphBaseCSS = mustReadTemplateFile("templates/styles.css")
	htmxJS           = mustReadTemplateFile("templates/htmx.min.js")
	uiEnhanceJS      = mustReadTemplateFile("templates/ui_enhance.js")
	baseTemplateFuncs = template.FuncMap{
		"baseCSS": func() template.CSS {
			return template.CSS(telegraphBaseCSS)
		},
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

	loginPageTmpl      = mustParseEmbeddedTemplate("templates/login.html")
	actionPageTmpl     = mustParseEmbeddedTemplate("templates/action_page.html")
	reviewPageTmpl     = mustParseEmbeddedTemplate("templates/review_page.html")
	inboxPageTmpl      = mustParseEmbeddedTemplate("templates/inbox.html")
	threadPageTmpl     = mustParseEmbeddedTemplate("templates/thread.html")
	tasksPageTmpl      = mustParseEmbeddedTemplate("templates/tasks.html")
	specsPageTmpl      = mustParseEmbeddedTemplate("templates/specs.html")
	specDetailPageTmpl = mustParseEmbeddedTemplate("templates/spec_detail.html")
	proposalsPageTmpl  = mustParseEmbeddedTemplate("templates/proposals.html")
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
	StreamEpoch    string
	StreamCursor   int64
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

func hubTopNavHTML(active string, shell navShellView) string {
	linkAttr := func(name string, count int) string {
		var b strings.Builder
		if active == name {
			b.WriteString(` class="active"`)
		}
		if count > 0 {
			b.WriteString(` data-count="`)
			b.WriteString(strconv.Itoa(count))
			b.WriteString(`"`)
		}
		return b.String()
	}
	actorLabel := strings.TrimSpace(shell.ActorName)
	if actorLabel == "" {
		actorLabel = "Настройки"
	}
	actorSub := strings.TrimSpace(shell.ActorID)

	var b strings.Builder
	b.WriteString(`<header class="tg-topbar-wrap"><nav class="tg-topnav" aria-label="Разделы">`)
	b.WriteString(`<div class="tg-topnav-left">`)
	b.WriteString(`<a href="/inbox" class="tg-brand"><span class="tg-brand-mark" aria-hidden="true"></span>SDD Harness</a>`)
	b.WriteString(`<span class="tg-topnav-links" hx-boost="true">`)
	agentsAttr := func() string {
		var ab strings.Builder
		if active == "agents" {
			ab.WriteString(` class="active"`)
		}
		if shell.AgentsCount > 0 {
			ab.WriteString(` data-count="`)
			ab.WriteString(strconv.Itoa(shell.AgentsCount))
			ab.WriteString(`"`)
			if st := strings.TrimSpace(shell.AgentsState); st != "" {
				ab.WriteString(` data-agents-state="`)
				ab.WriteString(stdhtml.EscapeString(st))
				ab.WriteString(`"`)
			}
		}
		return ab.String()
	}
	moreActive := active == "proposals" || active == "architecture" || active == "events" || active == "team"
	moreBtnAttr := ` id="tg-nav-more-btn" class="tg-nav-more-btn`
	if moreActive {
		moreBtnAttr += ` active`
	}
	moreBtnAttr += `" popovertarget="tg-more-popover" aria-label="Дополнительные разделы"`
	if shell.ProposalsCount > 0 {
		moreBtnAttr += ` data-count="` + strconv.Itoa(shell.ProposalsCount) + `"`
	}
	b.WriteString(`<a id="tg-nav-inbox" href="/inbox"` + linkAttr("inbox", shell.InboxCount) + `>Входящие</a>`)
	b.WriteString(`<a href="/tasks"` + linkAttr("tasks", 0) + `>Задачи</a>`)
	b.WriteString(`<a href="/specs"` + linkAttr("specs", 0) + `>Спецификации</a>`)
	b.WriteString(`<a id="tg-nav-agents" href="/agents"` + agentsAttr() + `>Агенты</a>`)
	b.WriteString(`</span>`)
	b.WriteString(`<button type="button"` + moreBtnAttr + `>Еще</button>`)
	b.WriteString(`<div id="tg-more-popover" popover class="tg-popover tg-nav-more-menu" hx-boost="true">`)
	b.WriteString(`<a id="tg-nav-proposals" href="/proposals"` + linkAttr("proposals", shell.ProposalsCount) + `>Предложения</a>`)
	b.WriteString(`<a href="/architecture"` + linkAttr("architecture", 0) + `>Архитектура</a>`)
	b.WriteString(`<a href="/events"` + linkAttr("events", 0) + `>События</a>`)
	b.WriteString(`<a href="/team"` + linkAttr("team", 0) + `>Команда</a>`)
	b.WriteString(`</div></div>`)
	b.WriteString(`<div class="tg-topnav-right">`)
	b.WriteString(`<button type="button" class="tg-nav-action tg-cmdk-trigger" data-open-cmdk aria-label="Быстрый переход"><span class="tg-cmdk-label">Переход</span><span class="tg-kbd">Ctrl+K</span></button>`)
	escapedActorLabel := stdhtml.EscapeString(actorLabel)
	b.WriteString(`<button type="button" class="tg-nav-action tg-prefs-btn" popovertarget="tg-prefs-popover" aria-label="Меню темы и профиля: `)
	b.WriteString(escapedActorLabel)
	b.WriteString(`" title="`)
	b.WriteString(escapedActorLabel)
	b.WriteString(`"><span class="tg-prefs-label">`)
	b.WriteString(escapedActorLabel)
	b.WriteString(`</span></button>`)
	b.WriteString(`</div></nav><div id="tg-htmx-bar" class="tg-htmx-bar" role="progressbar" aria-hidden="true"></div></header>`)
	b.WriteString(`<div id="tg-prefs-popover" popover class="tg-popover">`)
	if actorSub != "" {
		b.WriteString(`<div class="tg-popover-user"><strong>`)
		b.WriteString(stdhtml.EscapeString(actorLabel))
		b.WriteString(`</strong><code>`)
		b.WriteString(stdhtml.EscapeString(actorSub))
		b.WriteString(`</code></div>`)
	}
	b.WriteString(`<div class="tg-popover-label">Тема оформления</div>`)
	b.WriteString(`<div class="tg-theme-group" role="group" aria-label="Выбор темы">`)
	b.WriteString(`<button type="button" class="tg-theme-btn" data-set-theme="system" aria-pressed="true">Авто</button>`)
	b.WriteString(`<button type="button" class="tg-theme-btn" data-set-theme="light" aria-pressed="false">Светлая</button>`)
	b.WriteString(`<button type="button" class="tg-theme-btn" data-set-theme="dark" aria-pressed="false">Темная</button>`)
	b.WriteString(`</div>`)
	b.WriteString(`<div class="tg-popover-hint"><span>Клавиши навигации</span><span><span class="tg-kbd">j</span> <span class="tg-kbd">k</span> <span class="tg-kbd">/</span> <span class="tg-kbd">?</span></span></div>`)
	if csrf := strings.TrimSpace(shell.CSRFToken); csrf != "" {
		b.WriteString(`<div class="tg-popover-actions"><button type="button" class="tg-btn secondary tg-popover-logout" data-logout data-csrf-token="`)
		b.WriteString(stdhtml.EscapeString(csrf))
		b.WriteString(`">Выйти</button></div>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

func hubUIFooterHTML() string {
	return `<dialog id="tg-cmdk" class="tg-cmdk" aria-label="Быстрый переход">` +
		`<div class="tg-cmdk-head">` +
		`<input id="tg-cmdk-input" class="tg-cmdk-input" type="search" maxlength="120" placeholder="Поиск задач, страниц, спецификаций, команд..." autocomplete="off">` +
		`<span class="tg-kbd">Esc</span>` +
		`</div>` +
		`<ul id="tg-cmdk-list" class="tg-cmdk-list"></ul>` +
		`<div class="tg-cmdk-foot">` +
		`<span><span class="tg-kbd">j</span>/<span class="tg-kbd">k</span> список</span>` +
		`<span><span class="tg-kbd">/</span> поиск</span>` +
		`<span><span class="tg-kbd">g</span> <span class="tg-kbd">i</span>/<span class="tg-kbd">t</span>/<span class="tg-kbd">a</span>/<span class="tg-kbd">p</span>/<span class="tg-kbd">s</span>/<span class="tg-kbd">e</span>/<span class="tg-kbd">m</span> разделы</span>` +
		`<span><span class="tg-kbd">Ctrl+Enter</span> отправить</span>` +
		`</div>` +
		`</dialog>` +
		`<div id="tg-sse-toast" class="tg-sse-toast" role="status" aria-live="polite">` +
		`<span class="tg-dot tg-dot-accent tg-dot-pulse" aria-hidden="true"></span>` +
		`<span id="tg-sse-text">Появились новые обновления</span>` +
		`<a id="tg-sse-open" class="tg-btn tg-btn-sm tg-sse-open" href="/inbox">Открыть</a>` +
		`<button id="tg-sse-reload" type="button" class="tg-btn secondary tg-btn-sm">Обновить</button>` +
		`<button id="tg-sse-dismiss" type="button" class="tg-btn secondary tg-btn-xs" aria-label="Скрыть">x</button>` +
		`</div>` +
		`<script src="` + uiAssets.htmx.path + `"></script>` +
		`<script>if(window.htmx){htmx.config.allowEval=false;htmx.config.selfRequestsOnly=true;htmx.config.includeIndicatorStyles=false;}</script>` +
		`<script src="` + uiAssets.uiEnhance.path + `"></script>`
}

func renderTOCMobileHTML(items []tocHeadingView) string {
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<details class="tg-toc-mobile"><summary class="tg-toc-mobile-summary">Оглавление (`)
	b.WriteString(strconv.Itoa(len(items)))
	b.WriteString(`)</summary><ul class="tg-toc-mobile-list">`)
	for _, it := range items {
		b.WriteString(`<li class="tg-toc-l`)
		b.WriteString(strconv.Itoa(it.Level))
		b.WriteString(`"><a href="#`)
		b.WriteString(stdhtml.EscapeString(it.ID))
		b.WriteString(`">`)
		b.WriteString(stdhtml.EscapeString(it.Text))
		b.WriteString(`</a></li>`)
	}
	b.WriteString(`</ul></details>`)
	return b.String()
}

func renderTOCDesktopHTML(items []tocHeadingView) string {
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<nav class="tg-aside-card tg-toc-desktop" aria-label="Оглавление"><h2 class="tg-aside-title">Оглавление</h2><ul class="tg-toc">`)
	for _, it := range items {
		b.WriteString(`<li class="tg-toc-l`)
		b.WriteString(strconv.Itoa(it.Level))
		b.WriteString(`"><a href="#`)
		b.WriteString(stdhtml.EscapeString(it.ID))
		b.WriteString(`">`)
		b.WriteString(stdhtml.EscapeString(it.Text))
		b.WriteString(`</a></li>`)
	}
	b.WriteString(`</ul></nav>`)
	return b.String()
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
	Shell               navShellView
	TOC                 []tocHeadingView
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
	Shell              navShellView
	TaskID             string
	Snapshot           string
	Title              string
	Description        string
	StatusBadge        string
	ReturnTo           string
	InboxPath          string
	NextQueueURL       string
	NextQueueTitle     string
	NextQueueRemaining int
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

type threadPipelineStepView struct {
	Key       string
	Label     string
	State     string // "done", "current", "upcoming"
	IsDone    bool
	IsCurrent bool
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
	RecipientOptions    []threadRecipientOptionView
	CurrentActorID      string
	CanReply            bool
	CSRFToken           string
	ErrorMessage        string
	TaskContextItems    []taskContextItemView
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

type taskOverviewItemView struct {
	ID               string
	TicketKey        string
	Title            string
	Description      string
	Status           string
	AssigneeActorID  string
	AssigneeName     string
	CreatedBy        string
	CreatedByName    string
	LatestVersion    string
	ThreadPath       string
	ArchivePath      string
	ReviewPath       string
	OpenPageCount    int
	TotalPageCount   int
	MessageCount     int
	ActiveAgentBadge    string
	ActiveAgentState    string
	ActiveAgentPhase    string
	ActiveAgentProgress string
	ActiveAgentActivity string
	UpdatedAt           string
}

type tasksOverviewPageView struct {
	Shell            navShellView
	ActorID          string
	ActorName        string
	CSRFToken        string
	Status           string
	Query               string
	HasQuery            bool
	AllURL              string
	ActiveURL           string
	InReviewURL         string
	DoneURL             string
	ClearSearchURL      string
	EmptyTitle          string
	EmptyBody           string
	EmptyActionLabel    string
	EmptyActionURL      string
	Items               []taskOverviewItemView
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
	CreatedAt        string
}

type proposalsOverviewPageView struct {
	Shell            navShellView
	ActorID          string
	ActorName        string
	CanOpen          bool
	CSRFToken        string
	Status           string
	Query            string
	HasQuery         bool
	AllURL           string
	PendingURL       string
	ApprovedURL      string
	RejectedURL      string
	ClearSearchURL   string
	EmptyTitle       string
	EmptyBody        string
	EmptyActionLabel string
	EmptyActionURL   string
	Items            []proposalOverviewItemView
}
