package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// ArchitectureTraceInput задает query-параметры для прямой трассировки C1-C4.
type ArchitectureTraceInput struct {
	Repo   string `query:"repo" doc:"Canonical repository id (e.g. semyenov/sdd-harness)"`
	Route  string `query:"route" doc:"HTTP route to trace (e.g. GET /specs/{slug})"`
	Symbol string `query:"symbol" doc:"Go function, method, or interface symbol to trace"`
	Rev    string `query:"rev" doc:"Git revision (default HEAD, or WORKTREE)"`
}

// ArchitectureTraceOutput возвращает граф C1-C4 с типизированными ребрами и диагностикой.
type ArchitectureTraceOutput struct {
	Body openspec.C4TraceResult
}

// ArchitectureReverseInput задает query-параметры для обратного резолва из кода C4 в C3/C2/C1.
type ArchitectureReverseInput struct {
	Repo   string `query:"repo" doc:"Canonical repository id"`
	File   string `query:"file" doc:"Repository-relative Go file path"`
	Line   int    `query:"line" minimum:"0" doc:"Optional 1-based line number inside file"`
	Symbol string `query:"symbol" doc:"Go symbol (e.g. handleGetSpecHTML or PGStore.GetSpecByRepoSlug)"`
	Rev    string `query:"rev" doc:"Git revision (default HEAD, or WORKTREE)"`
}

// ArchitectureReverseOutput возвращает C3-компонент, контейнеры C2, C1 и спецификации для кода C4.
type ArchitectureReverseOutput struct {
	Body openspec.C4ReverseResult
}

func registerC4TraceRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "trace-architecture-c1-c4",
		Method:      http.MethodGet,
		Path:        "/api/v1/architecture/trace",
		Summary:     "Trace C1-C4 path and typed edge provenance for a Go route or symbol",
	}, func(ctx context.Context, in *ArchitectureTraceInput) (*ArchitectureTraceOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		res, err := executeC4Trace(ctx, deps, in)
		if err != nil {
			return nil, err
		}
		return &ArchitectureTraceOutput{Body: *res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "reverse-architecture-c4",
		Method:      http.MethodGet,
		Path:        "/api/v1/architecture/reverse",
		Summary:     "Resolve Go code file:line or symbol back to C3 component, C2 containers, C1 system, and specs",
	}, func(ctx context.Context, in *ArchitectureReverseInput) (*ArchitectureReverseOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		file := strings.TrimSpace(in.File)
		symbol := strings.TrimSpace(in.Symbol)
		if file == "" && symbol == "" {
			return nil, huma.Error422UnprocessableEntity("either file or symbol query parameter is required")
		}
		if err := openspec.ValidateTraceGitRev(in.Rev); err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		if file != "" {
			if err := openspec.ValidateTraceRelPath(file); err != nil {
				return nil, huma.Error422UnprocessableEntity(err.Error())
			}
		}

		repoID := strings.ToLower(strings.TrimSpace(in.Repo))
		repoRoot, resolvedRepoID := resolveTraceRepoRoot(ctx, deps, repoID)
		if repoRoot == "" {
			return &ArchitectureReverseOutput{
				Body: openspec.C4ReverseResult{
					RepoID: repoID,
					GitRev: strings.TrimSpace(in.Rev),
					Status: openspec.TraceStatusRepoUnavailable,
					Diagnostics: []openspec.TraceDiagnostic{{
						Code:     "repo_source_unavailable",
						Severity: "error",
						Target:   repoID,
						GitRev:   strings.TrimSpace(in.Rev),
						Message:  fmt.Sprintf("Локальный Git-источник для репозитория %q не найден.", repoID),
					}},
				},
			}, nil
		}

		res, err := openspec.ReverseResolveC4(ctx, openspec.C4ReverseRequest{
			RepoRoot: repoRoot,
			RepoID:   resolvedRepoID,
			File:     file,
			Line:     in.Line,
			Symbol:   symbol,
			GitRev:   strings.TrimSpace(in.Rev),
		})
		if err != nil {
			if errors.Is(err, openspec.ErrInvalidTraceInput) {
				return nil, huma.Error422UnprocessableEntity(err.Error())
			}
			return nil, huma.Error500InternalServerError("reverse C4 resolution failed", err)
		}
		return &ArchitectureReverseOutput{Body: *res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "trace-architecture-c1-c4-fragment",
		Method:      http.MethodGet,
		Path:        "/api/v1/architecture/trace/fragment",
		Summary:     "Render pure-Go escaped HTMX HTML fragment for C1-C4 trace and edge provenance",
	}, func(ctx context.Context, in *ArchitectureTraceInput) (*huma.StreamResponse, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		res, err := executeC4Trace(ctx, deps, in)
		if err != nil {
			return nil, err
		}
		fragment := renderC4TraceHTMXFragment(res)
		return &huma.StreamResponse{
			Body: func(hctx huma.Context) {
				hctx.SetHeader("Content-Type", "text/html; charset=utf-8")
				hctx.SetHeader("Cache-Control", "no-store")
				hctx.SetStatus(http.StatusOK)
				_, _ = hctx.BodyWriter().Write([]byte(fragment))
			},
		}, nil
	})
}

func executeC4Trace(ctx context.Context, deps Dependencies, in *ArchitectureTraceInput) (*openspec.C4TraceResult, error) {
	route := strings.TrimSpace(in.Route)
	symbol := strings.TrimSpace(in.Symbol)
	if route == "" && symbol == "" {
		return nil, huma.Error422UnprocessableEntity("either route or symbol query parameter is required")
	}
	if err := openspec.ValidateTraceGitRev(in.Rev); err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}

	repoID := strings.ToLower(strings.TrimSpace(in.Repo))
	repoRoot, resolvedRepoID := resolveTraceRepoRoot(ctx, deps, repoID)
	if repoRoot == "" {
		return &openspec.C4TraceResult{
			RepoID:      repoID,
			GitRev:      strings.TrimSpace(in.Rev),
			QueryRoute:  route,
			QuerySymbol: symbol,
			Status:      openspec.TraceStatusRepoUnavailable,
			Nodes:       []openspec.C4TraceNode{},
			Edges:       []openspec.C4TraceEdge{},
			Diagnostics: []openspec.TraceDiagnostic{{
				Code:     "repo_source_unavailable",
				Severity: "error",
				Target:   repoID,
				GitRev:   strings.TrimSpace(in.Rev),
				Message:  fmt.Sprintf("Локальный Git-источник для репозитория %q не найден.", repoID),
			}},
		}, nil
	}

	res, err := openspec.TraceC1ToC4(ctx, openspec.C4TraceRequest{
		RepoRoot: repoRoot,
		RepoID:   resolvedRepoID,
		Route:    route,
		Symbol:   symbol,
		GitRev:   strings.TrimSpace(in.Rev),
	})
	if err != nil {
		if errors.Is(err, openspec.ErrInvalidTraceInput) {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		return nil, huma.Error500InternalServerError("C1-C4 trace failed", err)
	}
	return res, nil
}

func resolveTraceRepoRoot(ctx context.Context, deps Dependencies, wantRepoID string) (string, string) {
	want := strings.ToLower(strings.TrimSpace(wantRepoID))
	if deps.Repo != nil {
		if sources, err := deps.Repo.ListSources(ctx); err == nil {
			slices.SortFunc(sources, func(a, b store.Source) int {
				return cmp.Compare(a.Name, b.Name)
			})
			for _, src := range sources {
				if !src.Enabled || !strings.EqualFold(strings.TrimSpace(src.Kind), "git") {
					continue
				}
				localPath := strings.TrimSpace(sourceConfigString(src.Config, "local_path"))
				if localPath == "" {
					continue
				}
				st, statErr := os.Stat(localPath)
				if statErr != nil || !st.IsDir() {
					continue
				}
				cfgRepo := strings.ToLower(strings.TrimSpace(sourceConfigString(src.Config, "repo_name")))
				manifestRepo := ""
				if m, mErr := openspec.LoadArchitecture(localPath); mErr == nil && m != nil {
					manifestRepo = strings.ToLower(strings.TrimSpace(m.RepoID))
				}
				effectiveRepo := cfgRepo
				if manifestRepo != "" {
					effectiveRepo = manifestRepo
				}
				if want == "" || want == cfgRepo || want == manifestRepo {
					return localPath, effectiveRepo
				}
			}
		}
	}

	// Запасной вариант: текущая локальная рабочая копия git, только если repo_id совпадает или не указан.
	if cwd, err := os.Getwd(); err == nil && strings.TrimSpace(cwd) != "" {
		cmd := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel")
		cmd.Dir = cwd
		if out, gErr := cmd.Output(); gErr == nil {
			top := strings.TrimSpace(string(out))
			if top != "" {
				if absTop, aErr := filepath.Abs(top); aErr == nil {
					if m, mErr := openspec.LoadArchitecture(absTop); mErr == nil && m != nil {
						manifestRepo := strings.ToLower(strings.TrimSpace(m.RepoID))
						if want == "" || want == manifestRepo {
							return absTop, manifestRepo
						}
					}
				}
			}
		}
	}
	return "", want
}

func sourceConfigString(cfg map[string]any, key string) string {
	if cfg == nil {
		return ""
	}
	v, ok := cfg[key]
	if !ok {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return s
}

func renderC4TraceHTMXFragment(res *openspec.C4TraceResult) string {
	if res == nil {
		return `<section class="c4-trace-panel" data-status="error"><p>Пустой результат трассировки.</p></section>`
	}
	var b strings.Builder
	b.WriteString(`<section class="c4-trace-panel" data-status="`)
	b.WriteString(html.EscapeString(res.Status))
	b.WriteString(`">`)

	b.WriteString(`<header class="c4-trace-header">`)
	b.WriteString(`<span class="c4-trace-repo">`)
	b.WriteString(html.EscapeString(res.RepoID))
	b.WriteString(`</span>`)
	if res.GitRev != "" {
		b.WriteString(` <code class="c4-trace-rev">@`)
		b.WriteString(html.EscapeString(res.GitRev))
		b.WriteString(`</code>`)
	}
	if res.QueryRoute != "" {
		b.WriteString(` <span class="c4-trace-query">`)
		b.WriteString(html.EscapeString(res.QueryRoute))
		b.WriteString(`</span>`)
	} else if res.QuerySymbol != "" {
		b.WriteString(` <span class="c4-trace-query">`)
		b.WriteString(html.EscapeString(res.QuerySymbol))
		b.WriteString(`</span>`)
	}
	b.WriteString(`</header>`)

	if len(res.Diagnostics) > 0 {
		b.WriteString(`<ul class="c4-trace-diagnostics">`)
		for _, d := range res.Diagnostics {
			b.WriteString(`<li class="c4-trace-diag" data-code="`)
			b.WriteString(html.EscapeString(d.Code))
			b.WriteString(`"><strong>`)
			b.WriteString(html.EscapeString(d.Code))
			b.WriteString(`</strong>: `)
			b.WriteString(html.EscapeString(d.Message))
			b.WriteString(`</li>`)
		}
		b.WriteString(`</ul>`)
	}

	if len(res.Nodes) > 0 {
		b.WriteString(`<ol class="c4-trace-nodes">`)
		for _, n := range res.Nodes {
			b.WriteString(`<li class="c4-trace-node" data-level="`)
			b.WriteString(html.EscapeString(n.Level))
			b.WriteString(`" data-kind="`)
			b.WriteString(html.EscapeString(n.Kind))
			b.WriteString(`">`)
			b.WriteString(`<span class="c4-level-badge">`)
			b.WriteString(html.EscapeString(n.Level))
			b.WriteString(`</span> `)
			b.WriteString(`<span class="c4-node-label">`)
			b.WriteString(html.EscapeString(n.Label))
			b.WriteString(`</span>`)
			if n.File != "" {
				b.WriteString(` <code class="c4-code-ref">`)
				b.WriteString(html.EscapeString(n.File))
				if n.Line > 0 {
					b.WriteString(`:`)
					b.WriteString(strconv.Itoa(n.Line))
				}
				b.WriteString(`</code>`)
			}
			if n.OwnershipDeclared != nil && !*n.OwnershipDeclared {
				note := n.OwnershipNote
				if note == "" {
					note = openspec.UndeclaredOwnershipLabel
				}
				b.WriteString(` <span class="c4-ownership-badge">`)
				b.WriteString(html.EscapeString(note))
				b.WriteString(`</span>`)
			}
			b.WriteString(`</li>`)
		}
		b.WriteString(`</ol>`)
	}

	if len(res.Edges) > 0 {
		b.WriteString(`<ul class="c4-trace-edges">`)
		for _, e := range res.Edges {
			b.WriteString(`<li class="c4-trace-edge" data-evidence="`)
			b.WriteString(html.EscapeString(string(e.Evidence.Kind)))
			b.WriteString(`">`)
			b.WriteString(`<span class="c4-edge-from">`)
			b.WriteString(html.EscapeString(e.From))
			b.WriteString(`</span> -&gt; <span class="c4-edge-to">`)
			b.WriteString(html.EscapeString(e.To))
			b.WriteString(`</span> (`)
			b.WriteString(html.EscapeString(e.Label))
			b.WriteString(`) <span class="c4-evidence-badge">`)
			b.WriteString(html.EscapeString(string(e.Evidence.Kind)))
			b.WriteString(`</span>`)
			if e.Evidence.File != "" {
				b.WriteString(` <code class="c4-evidence-source">`)
				b.WriteString(html.EscapeString(e.Evidence.File))
				if e.Evidence.Line > 0 {
					b.WriteString(`:`)
					b.WriteString(strconv.Itoa(e.Evidence.Line))
				}
				b.WriteString(`</code>`)
			}
			if e.Evidence.Note != "" {
				b.WriteString(` <span class="c4-evidence-note">`)
				b.WriteString(html.EscapeString(e.Evidence.Note))
				b.WriteString(`</span>`)
			}
			b.WriteString(`</li>`)
		}
		b.WriteString(`</ul>`)
	}

	b.WriteString(`</section>`)
	return b.String()
}
