package views

import (
	"sort"
	"strconv"
	"strings"

	"github.com/a-h/templ"
)

//go:generate go run github.com/a-h/templ/cmd/templ@latest generate

const (
	themeBootScriptHTML = `<script>(function(){try{var t=localStorage.getItem("sdd_theme");if(t==="light"||t==="dark"){document.documentElement.setAttribute("data-theme",t);}}catch(_){}})();</script>`
	htmxConfigScript    = `<script>if(window.htmx){htmx.config.allowEval=false;htmx.config.selfRequestsOnly=true;htmx.config.includeIndicatorStyles=false;}</script>`
	loginSubmitScript   = `<script>
    const form = document.getElementById("login-form");
    const input = document.getElementById("token-input");
    const btn = document.getElementById("login-btn");
    const errBox = document.getElementById("login-error");
    form.addEventListener("submit", async (ev) => {
      ev.preventDefault();
      errBox.classList.add("hidden");
      btn.disabled = true;
      try {
        const res = await fetch("/api/v1/auth/session", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          credentials: "same-origin",
          body: JSON.stringify({ token: input.value.trim() }),
        });
        if (!res.ok) {
          throw new Error("Неверный токен или неактивная учетная запись.");
        }
        window.location.reload();
      } catch (e) {
        errBox.textContent = e instanceof Error ? e.message : "Ошибка входа.";
        errBox.classList.remove("hidden");
        btn.disabled = false;
      }
    });
  </script>`
)

// AssetPaths holds versioned static asset paths served by internal/web.AssetRegistry.
type AssetPaths struct {
	StylesPath     string
	HTMXPath       string
	IdiomorphPath  string
	SvgPanZoomPath string
	AlpinePath     string
	UIEnhancePath  string
}

// RepoOption describes a selectable repository in the global sidebar switcher.
type RepoOption struct {
	ProjectID   string
	RepoID      string
	DisplayName string
}

// RepoGroup groups repositories by canonical project_id for SidebarRepoSwitcher.
type RepoGroup struct {
	ProjectID string
	Repos     []RepoOption
}

// GroupRepoOptions groups flat RepoOptions by ProjectID (falling back to namespace of RepoID or "default").
func GroupRepoOptions(opts []RepoOption) []RepoGroup {
	if len(opts) == 0 {
		return nil
	}
	byProj := make(map[string][]RepoOption)
	var keys []string
	for _, opt := range opts {
		pid := strings.ToLower(strings.TrimSpace(opt.ProjectID))
		if pid == "" {
			if idx := strings.Index(strings.TrimSpace(opt.RepoID), "/"); idx > 0 {
				pid = strings.ToLower(strings.TrimSpace(opt.RepoID[:idx]))
			}
		}
		if pid == "" {
			pid = "default"
		}
		if _, exists := byProj[pid]; !exists {
			keys = append(keys, pid)
		}
		byProj[pid] = append(byProj[pid], opt)
	}
	sort.Strings(keys)
	groups := make([]RepoGroup, 0, len(keys))
	for _, k := range keys {
		groups = append(groups, RepoGroup{
			ProjectID: k,
			Repos:     byProj[k],
		})
	}
	return groups
}

// NavShell carries authenticated navigation bar state and SSE stream metadata.
type NavShell struct {
	ActorID            string
	ActorName          string
	CSRFToken          string
	ActiveRepo         string
	RepoOptions        []RepoOption
	CurrentPath        string
	InboxCount         int
	ProposalsCount     int
	AgentsCount        int
	AgentsState        string
	StreamEpoch        string
	StreamCursor       int64
	BreadcrumbTitle    string
	BreadcrumbSubtitle string
	BreadcrumbStatus   string
	BreadcrumbTone     string
}

// LayoutConfig configures BaseLayout for authenticated or unauthenticated pages.
type LayoutConfig struct {
	Title          string
	ActiveNav      string
	Shell          *NavShell
	Assets         AssetPaths
	DisableHistory bool
}

// AgentCard describes a single active agent lease card on /agents.
type AgentCard struct {
	WorktreeKey        string
	ParentWorktreeKey  string
	ParentSessionID    string
	Role               string
	IsOrphanSubagent   bool
	Children           []AgentCard
	Branch             string
	ActorName          string
	AgentBadge         string
	PhaseLabel         string
	StateLabel         string
	IsWaiting          bool
	WaitingPagePath    string
	TaskPath           string
	TaskTitle          string
	TicketKey          string
	RepoID             string
	ActivitySummary    string
	TaskProgress       string
	StatusNote         string
	ConflictSummary    string
	HeartbeatAt        string
	HeartbeatRelative  string
	CanRelease         bool
	HasTaskProgressBar bool
	TaskProgressDone   int
	TaskProgressTotal  int
	HasConflict        bool
	IsStaleHeartbeat   bool
	CopyWorktreeText   string
}

// AgentsPageData holds all typed view data for GET /agents.
type AgentsPageData struct {
	Shell            NavShell
	ActorID          string
	ActorName        string
	CSRFToken        string
	Filter           string
	ReturnTo         string
	AllCount         int
	WaitingCount     int
	WorkingCount     int
	ConflictCount    int
	AllURL           string
	WaitingURL       string
	WorkingURL       string
	ConflictsURL     string
	EmptyTitle       string
	EmptyBody        string
	EmptyActionLabel string
	EmptyActionURL   string
	Agents           []AgentCard
}

func agentsStateAttr(count int, state string) templ.Attributes {
	if count <= 0 {
		return templ.Attributes{}
	}
	st := strings.TrimSpace(state)
	if st == "" {
		return templ.Attributes{}
	}
	return templ.Attributes{"data-agents-state": st}
}

func countAttr(count int) templ.Attributes {
	if count <= 0 {
		return templ.Attributes{}
	}
	return templ.Attributes{"data-count": strconv.Itoa(count)}
}

func mainStreamAttrs(shell NavShell, disableHistory bool) templ.Attributes {
	attrs := templ.Attributes{
		"data-stream-epoch":  shell.StreamEpoch,
		"data-stream-cursor": strconv.FormatInt(shell.StreamCursor, 10),
	}
	if scope := strings.TrimSpace(shell.ActiveRepo); scope != "" {
		attrs["data-active-scope"] = scope
	}
	if disableHistory {
		attrs["hx-history"] = "false"
	}
	return attrs
}

func actorDisplayLabel(name string) string {
	if s := strings.TrimSpace(name); s != "" {
		return s
	}
	return "Настройки"
}

func agentHeartbeatClass(c AgentCard) string {
	if c.IsStaleHeartbeat {
		return "tg-agent-heartbeat is-stale"
	}
	return "tg-agent-heartbeat"
}

func agentHeartbeatLabel(c AgentCard) string {
	label := c.HeartbeatRelative
	if label == "" {
		label = c.HeartbeatAt
	}
	if c.IsStaleHeartbeat {
		return label + " · нет сигнала > 5 мин"
	}
	return label
}
