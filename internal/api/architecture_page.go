package api

import (
	"bytes"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

var architecturePageTmpl = mustParseEmbeddedTemplate("templates/architecture.html")

type archRepoDepView struct {
	ProviderRepoID string
	ContractSlug   string
	PinnedShort    string
	Drifted        bool
}

type archRepoCardView struct {
	RepoID        string
	DisplayName   string
	DefaultBranch string
	Kind          string
	Stack         string
	ArchSHAShort  string
	Dependencies  []archRepoDepView
	UsedBy        []archRepoDepView
	DriftedCount  int
}

type archStackTabView struct {
	Name  string
	Count int
}

type archC3ComponentView struct {
	ID             string
	Description    string
	Packages       []string
	AllowedImports []string
	StdlibOnly     bool
}

type architecturePageView struct {
	Shell            navShellView
	ActorID          string
	ActorName        string
	StackFilter      string
	DriftedOnly      bool
	TotalRepos       int
	TotalEdges       int
	DriftedEdges     int
	Stacks           []archStackTabView
	Repos            []archRepoCardView
	Mermaid          string
	DiagramView      string
	DiagramTitle     string
	DiagramSVG       template.HTML
	HasC2View        bool
	HasC3View        bool
	C3Components     []archC3ComponentView
	ViewC2URL        string
	ViewC3URL        string
	ViewLandscapeURL string
}

func registerArchitecturePageRoutes(r chi.Router, deps Dependencies) {
	r.Get("/architecture", func(w http.ResponseWriter, req *http.Request) {
		ctx := req.Context()
		res, err := authenticateHTTPRequest(ctx, deps.Repo, req)
		if err != nil || res == nil || res.Actor == nil {
			renderLoginPage(w, ctx)
			return
		}
		stackFilter := strings.ToLower(strings.TrimSpace(req.URL.Query().Get("stack")))
		driftedOnly := req.URL.Query().Get("drifted") == "1" || strings.EqualFold(req.URL.Query().Get("drifted"), "true")
		requestedView := strings.ToLower(strings.TrimSpace(req.URL.Query().Get("view")))
		requestedRepo := strings.TrimSpace(req.URL.Query().Get("repo"))

		allRepos, err := deps.Repo.ListRepositories(ctx)
		if err != nil {
			http.Error(w, "failed to load repositories", http.StatusInternalServerError)
			return
		}

		stackCounts := make(map[string]int)
		var filteredNodes []store.RepositoryRecord
		var filteredEdges []store.RepoDependency
		var cards []archRepoCardView
		usedByMap := make(map[string][]archRepoDepView)
		totalEdges := 0
		driftedEdges := 0

		allDepsByRepo := make(map[string][]store.RepoDependency, len(allRepos))
		for _, repo := range allRepos {
			depsList, _ := deps.Repo.ListRepoDependencies(ctx, repo.RepoID)
			allDepsByRepo[repo.RepoID] = depsList
			for _, d := range depsList {
				usedByMap[d.ProviderRepoID] = append(usedByMap[d.ProviderRepoID], archRepoDepView{
					ProviderRepoID: repo.RepoID,
					ContractSlug:   d.ContractSlug,
					Drifted:        d.Drifted,
				})
			}
		}

		for _, repo := range allRepos {
			if repo.Stack != "" {
				stackCounts[strings.ToLower(repo.Stack)]++
			}
			depsList := allDepsByRepo[repo.RepoID]
			repoDrifted := 0
			var depViews []archRepoDepView
			for _, d := range depsList {
				totalEdges++
				if d.Drifted {
					driftedEdges++
					repoDrifted++
				}
				pinnedShort := d.PinnedSHA256
				if len(pinnedShort) > 12 {
					pinnedShort = pinnedShort[:12]
				}
				depViews = append(depViews, archRepoDepView{
					ProviderRepoID: d.ProviderRepoID,
					ContractSlug:   d.ContractSlug,
					PinnedShort:    pinnedShort,
					Drifted:        d.Drifted,
				})
			}
			if stackFilter != "" && strings.ToLower(repo.Stack) != stackFilter {
				continue
			}
			if driftedOnly && repoDrifted == 0 {
				continue
			}
			filteredNodes = append(filteredNodes, repo)
			filteredEdges = append(filteredEdges, depsList...)
			shaShort := repo.ArchitectureSHA256
			if len(shaShort) > 12 {
				shaShort = shaShort[:12]
			}
			displayName := repo.DisplayName
			if displayName == "" {
				displayName = repo.RepoID
			}
			cards = append(cards, archRepoCardView{
				RepoID:        repo.RepoID,
				DisplayName:   displayName,
				DefaultBranch: repo.DefaultBranch,
				Kind:          repo.Kind,
				Stack:         repo.Stack,
				ArchSHAShort:  shaShort,
				Dependencies:  depViews,
				UsedBy:        usedByMap[repo.RepoID],
				DriftedCount:  repoDrifted,
			})
		}

		stacks := make([]archStackTabView, 0, len(stackCounts))
		for s, cnt := range stackCounts {
			stacks = append(stacks, archStackTabView{Name: s, Count: cnt})
		}
		sort.Slice(stacks, func(i, j int) bool {
			return stacks[i].Name < stacks[j].Name
		})

		actorName := strings.TrimSpace(res.Actor.Name)
		if actorName == "" {
			actorName = res.Actor.ID
		}

		var focusRepo *store.RepositoryRecord
		var focusManifest *archManifestDTO
		for i := range filteredNodes {
			m := parseArchManifestDTO(filteredNodes[i].ArchitectureJSON)
			if requestedRepo != "" && filteredNodes[i].RepoID == requestedRepo {
				focusRepo = &filteredNodes[i]
				focusManifest = m
				break
			}
			if focusRepo == nil && (manifestHasC2(m) || manifestHasC3(m)) {
				focusRepo = &filteredNodes[i]
				focusManifest = m
			}
		}

		hasC2 := manifestHasC2(focusManifest)
		hasC3 := manifestHasC3(focusManifest)
		var c3Components []archC3ComponentView
		if hasC3 {
			c3Components = make([]archC3ComponentView, 0, len(focusManifest.Components))
			for _, comp := range focusManifest.Components {
				c3Components = append(c3Components, archC3ComponentView{
					ID:             comp.ID,
					Description:    comp.Description,
					Packages:       comp.Packages,
					AllowedImports: comp.AllowedImports,
					StdlibOnly:     comp.StdlibOnly,
				})
			}
		}
		diagramView := "landscape"
		switch requestedView {
		case "c2":
			if hasC2 {
				diagramView = "c2"
			}
		case "c3":
			if hasC3 {
				diagramView = "c3"
			}
		case "landscape":
			diagramView = "landscape"
		default:
			if len(filteredNodes) == 1 && hasC2 {
				diagramView = "c2"
			}
		}

		diagramTitle := "Граф сервисов и контрактов"
		if focusRepo != nil {
			focusName := focusRepo.DisplayName
			if focusName == "" {
				focusName = focusRepo.RepoID
			}
			switch diagramView {
			case "c2":
				diagramTitle = fmt.Sprintf("Система и контейнеры (C1/C2) — %s", focusName)
			case "c3":
				diagramTitle = fmt.Sprintf("Компоненты и зависимости (C3) — %s", focusName)
			}
		}

		var diagramSVG template.HTML
		if len(filteredNodes) > 0 {
			diagramSVG = renderArchitectureSVG(diagramView, filteredNodes, filteredEdges, focusRepo, focusManifest)
		}

		buildViewURL := func(view string) string {
			q := url.Values{}
			q.Set("view", view)
			if stackFilter != "" {
				q.Set("stack", stackFilter)
			}
			if driftedOnly {
				q.Set("drifted", "1")
			}
			if requestedRepo != "" {
				q.Set("repo", requestedRepo)
			}
			return "/architecture?" + q.Encode()
		}

		w.Header().Set("Content-Security-Policy", actionPageCSP)
		w.Header().Set("Cache-Control", "no-store")
		renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
			return architecturePageTmpl.Execute(buf, architecturePageView{
				Shell:            buildNavShellForAuth(ctx, deps.Repo, res),
				ActorID:          res.Actor.ID,
				ActorName:        actorName,
				StackFilter:      stackFilter,
				DriftedOnly:      driftedOnly,
				TotalRepos:       len(allRepos),
				TotalEdges:       totalEdges,
				DriftedEdges:     driftedEdges,
				Stacks:           stacks,
				Repos:            cards,
				Mermaid:          renderArchitecturePageMermaid(filteredNodes, filteredEdges),
				DiagramView:      diagramView,
				DiagramTitle:     diagramTitle,
				DiagramSVG:       diagramSVG,
				HasC2View:        hasC2,
				HasC3View:        hasC3,
				C3Components:     c3Components,
				ViewC2URL:        buildViewURL("c2"),
				ViewC3URL:        buildViewURL("c3"),
				ViewLandscapeURL: buildViewURL("landscape"),
			})
		})
	})
}

func renderArchitecturePageMermaid(repos []store.RepositoryRecord, edges []store.RepoDependency) string {
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	nodeID := func(repoID string) string {
		var sb strings.Builder
		for _, r := range repoID {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
				sb.WriteRune(r)
			} else {
				sb.WriteRune('_')
			}
		}
		if sb.Len() == 0 {
			return "repo"
		}
		return "r_" + sb.String()
	}
	for _, r := range repos {
		label := r.RepoID
		if r.Stack != "" {
			label = fmt.Sprintf("%s (%s)", r.RepoID, r.Stack)
		}
		fmt.Fprintf(&b, "  %s[\"%s\"]\n", nodeID(r.RepoID), strings.ReplaceAll(label, `"`, `'`))
	}
	for _, e := range edges {
		slug := strings.ReplaceAll(e.ContractSlug, `"`, `'`)
		if e.Drifted {
			fmt.Fprintf(&b, "  %s -. \"DRIFT: %s\" .-> %s\n", nodeID(e.ConsumerRepoID), slug, nodeID(e.ProviderRepoID))
		} else {
			fmt.Fprintf(&b, "  %s -->|\"%s\"| %s\n", nodeID(e.ConsumerRepoID), slug, nodeID(e.ProviderRepoID))
		}
	}
	return b.String()
}
