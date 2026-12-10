//go:build ignore

package main

import (
	"bytes"
	"flag"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"regexp"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
)

type docSpec struct {
	Src   string
	Slug  string
	Title string
	Desc  string
	Icon  template.HTML
}

var docsList = []docSpec{
	{Src: "docs/why-ctx-and-concepts.md", Slug: "why-ctx", Title: "Философия и концепты", Desc: "Отказы агентной разработки, гарантии CTX, C4 и диалектика", Icon: `<path d="M12 2a7 7 0 0 0-4 12.7V17a1 1 0 0 0 1 1h6a1 1 0 0 0 1-1v-2.3A7 7 0 0 0 12 2z"/><path d="M9 21h6"/>`},
	{Src: "docs/TEAM_ROLLOUT.md", Slug: "team-rollout", Title: "Внедрение в команде", Desc: "Топология, TLS/SSE, GitHub Releases, роли и 4-недельный rollout", Icon: `<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/>`},
	{Src: "docs/quickstart-and-demo.md", Slug: "quickstart", Title: "Локальный запуск", Desc: "Поднятие стека ctx-* и первый цикл за 5 минут", Icon: `<polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/>`},
	{Src: "docs/architecture.md", Slug: "architecture", Title: "Архитектура", Desc: "C4, Web UI v2 (templ + Tailwind v4), PG 17, OpenViking", Icon: `<path d="M21 8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16Z"/><path d="m3.3 7 8.7 5 8.7-5"/><path d="M12 22V12"/>`},
	{Src: "docs/workflow-and-collaboration.md", Slug: "workflow", Title: "Рабочий цикл и почта", Desc: "OpenSpec, чекпоинты, From/To адресация и подписки", Icon: `<circle cx="18" cy="18" r="3"/><circle cx="6" cy="6" r="3"/><path d="M6 21V9a9 9 0 0 0 9 9"/>`},
	{Src: "docs/context-and-knowledge.md", Slug: "context", Title: "Контекст и память", Desc: "Brownfield Discovery (BMAD), JIT pack, векторный поиск Cmd+K", Icon: `<path d="M4 19.5v-15A2.5 2.5 0 0 1 6.5 2H19a1 1 0 0 1 1 1v18a1 1 0 0 1-1 1H6.5a1 1 0 0 1 0-5H20"/>`},
	{Src: "docs/security-and-resilience.md", Slug: "security", Title: "Безопасность", Desc: "Fail-closed секреты, строгий CSP, --token-stdin, checksums", Icon: `<path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/>`},
	{Src: "docs/walkthrough.md", Slug: "walkthrough", Title: "Пример задачи", Desc: "Сквозной разбор от ctx agent start до финализации", Icon: `<path d="M4 17l6-6-6-6"/><path d="M12 19h8"/>`},
	{Src: "docs/ctx-team-presentation.md", Slug: "presentation", Title: "Презентация", Desc: "Обзорные слайды по архитектуре и процессу CTX v0.2.0", Icon: `<path d="M2 3h20"/><path d="M21 3v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V3"/><path d="m7 21 5-5 5 5"/>`},
}

type pageData struct {
	Title      string
	ActiveSlug string
	RootPrefix string
	Docs       []docSpec
	Body       template.HTML
}

var mdLinkRe = regexp.MustCompile(`href="(\./)?([A-Za-z0-9._-]+\.md)(#[^"]*)?"`)
var navLineRe = regexp.MustCompile(`(?s)<p>(<strong>)?Навигация:(</strong>)?.*?</p>\s*(<hr\s*/?>\s*)?`)

func main() {
	outDir := flag.String("out", "_site", "output directory for GitHub Pages")
	flag.Parse()

	if err := os.MkdirAll(filepath.Join(*outDir, "docs"), 0o755); err != nil {
		fatal(err)
	}

	slugByFile := make(map[string]string, len(docsList)+1)
	slugByFile["README.md"] = "../index.html"
	for _, d := range docsList {
		slugByFile[filepath.Base(d.Src)] = d.Slug + ".html"
	}

	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM, extension.Typographer),
		goldmark.WithRendererOptions(html.WithUnsafe()),
	)

	tmpl := template.Must(template.New("doc").Parse(docPageTmpl))

	for _, d := range docsList {
		raw, err := os.ReadFile(d.Src)
		if err != nil {
			fatal(fmt.Errorf("read %s: %w", d.Src, err))
		}
		var buf bytes.Buffer
		if err := md.Convert(raw, &buf); err != nil {
			fatal(fmt.Errorf("convert %s: %w", d.Src, err))
		}
		rendered := navLineRe.ReplaceAllString(buf.String(), "")
		rendered = mdLinkRe.ReplaceAllStringFunc(rendered, func(m string) string {
			sub := mdLinkRe.FindStringSubmatch(m)
			if len(sub) < 3 {
				return m
			}
			if target, ok := slugByFile[sub[2]]; ok {
				return fmt.Sprintf(`href="%s%s"`, target, sub[3])
			}
			return m
		})

		var out bytes.Buffer
		err = tmpl.Execute(&out, pageData{
			Title:      d.Title,
			ActiveSlug: d.Slug,
			RootPrefix: "../",
			Docs:       docsList,
			Body:       template.HTML(rendered),
		})
		if err != nil {
			fatal(err)
		}
		dst := filepath.Join(*outDir, "docs", d.Slug+".html")
		if err := os.WriteFile(dst, out.Bytes(), 0o644); err != nil {
			fatal(err)
		}
	}

	// Render index.html with local links to ./docs/<slug>.html
	indexTmpl := template.Must(template.New("index").Parse(indexPageTmpl))
	var idx bytes.Buffer
	if err := indexTmpl.Execute(&idx, pageData{
		Title:      "CTX (sdd-harness) — установка и документация",
		ActiveSlug: "home",
		RootPrefix: "./",
		Docs:       docsList,
	}); err != nil {
		fatal(err)
	}
	if err := os.WriteFile(filepath.Join(*outDir, "index.html"), idx.Bytes(), 0o644); err != nil {
		fatal(err)
	}

	for _, f := range []string{"scripts/install.sh", "scripts/install.ps1"} {
		b, err := os.ReadFile(f)
		if err != nil {
			fatal(err)
		}
		if err := os.WriteFile(filepath.Join(*outDir, filepath.Base(f)), b, 0o644); err != nil {
			fatal(err)
		}
	}
	if entries, err := os.ReadDir("docs/assets"); err == nil {
		assetsOut := filepath.Join(*outDir, "docs", "assets")
		if err := os.MkdirAll(assetsOut, 0o755); err != nil {
			fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			b, err := os.ReadFile(filepath.Join("docs/assets", e.Name()))
			if err != nil {
				fatal(err)
			}
			if err := os.WriteFile(filepath.Join(assetsOut, e.Name()), b, 0o644); err != nil {
				fatal(err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(*outDir, ".nojekyll"), nil, 0o644); err != nil {
		fatal(err)
	}
	fmt.Printf("Generated GitHub Pages site in %s (%d docs)\n", *outDir, len(docsList))
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, "gen_pages: %v\n", err)
	os.Exit(1)
}

const sharedCSS = `
    :root {
      color-scheme: light dark;
      --bg: #171513;
      --card: #1f1c19;
      --surface: #282420;
      --border: #36302a;
      --text: #d9d3cb;
      --text-strong: #f5f2ed;
      --muted: #9c948a;
      --accent: #e07b54;
      --accent-soft: rgba(224, 123, 84, 0.14);
    }
    @media (prefers-color-scheme: light) {
      :root {
        --bg: #faf8f5;
        --card: #ffffff;
        --surface: #f2ede6;
        --border: #e4ddd3;
        --text: #3b3630;
        --text-strong: #1c1917;
        --muted: #70685f;
        --accent: #c25934;
        --accent-soft: rgba(194, 89, 52, 0.10);
      }
    }
    * { box-sizing: border-box; }
    body {
      margin: 0;
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
      background: var(--bg);
      color: var(--text);
      line-height: 1.6;
    }
    a { color: var(--accent); text-decoration: none; }
    a:hover { text-decoration: underline; }
    .layout {
      display: grid;
      grid-template-columns: 250px minmax(0, 1fr);
      min-height: 100vh;
    }
    @media (max-width: 860px) {
      .layout { grid-template-columns: 1fr; }
      aside { border-right: none; border-bottom: 1px solid var(--border); position: static !important; height: auto !important; }
    }
    aside {
      position: sticky;
      top: 0;
      height: 100vh;
      overflow-y: auto;
      padding: 20px 14px;
      border-right: 1px solid var(--border);
      background: var(--card);
    }
    .brand {
      display: flex;
      align-items: center;
      justify-content: space-between;
      padding: 0 10px 14px;
      margin-bottom: 12px;
      border-bottom: 1px solid var(--border);
      font-weight: 700;
      font-size: 15px;
      color: var(--text);
    }
    .brand span { font-size: 11px; padding: 2px 7px; border-radius: 999px; background: var(--accent-soft); color: var(--accent); font-weight: 600; }
    nav a {
      display: flex;
      align-items: center;
      gap: 9px;
      padding: 7px 10px;
      margin-bottom: 2px;
      border-radius: 8px;
      font-size: 13px;
      color: var(--muted);
    }
    .nav-ico { width: 15px; height: 15px; flex-shrink: 0; opacity: 0.85; }
    nav a.active .nav-ico { opacity: 1; }
    .doc-link-head { display: flex; align-items: center; gap: 8px; margin-bottom: 4px; }
    .doc-link-head svg { width: 15px; height: 15px; color: var(--accent); flex-shrink: 0; }
    nav a:hover { background: var(--surface); color: var(--text); text-decoration: none; }
    nav a.active { background: var(--accent-soft); color: var(--accent); font-weight: 600; }
    .nav-sep { height: 1px; background: var(--border); margin: 12px 10px; }
    main {
      max-width: 860px;
      width: 100%;
      min-width: 0;
      margin: 0 auto;
      padding: 36px 28px 64px;
    }
    .card {
      background: var(--card);
      border: 1px solid var(--border);
      border-radius: 12px;
      padding: 20px;
      margin-bottom: 16px;
    }
    .card h2 { margin: 0 0 10px; font-size: 15px; }
    .prose h1 { font-size: 26px; margin: 0 0 16px; letter-spacing: -0.02em; color: var(--text-strong); }
    .prose h2 { font-size: 19px; margin: 28px 0 12px; padding-bottom: 6px; border-bottom: 1px solid var(--border); color: var(--text-strong); }
    .prose h3 { font-size: 15.5px; margin: 20px 0 8px; color: var(--text-strong); }
    .prose hr { border: none; border-top: 1px solid var(--border); margin: 28px 0; }
    .prose strong { color: var(--text-strong); }
    .prose p, .prose li { font-size: 14.5px; color: var(--text); }
    .prose code {
      font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
      font-size: 12.5px;
      padding: 1.5px 5px;
      border-radius: 5px;
      background: var(--surface);
      color: var(--text-strong);
      border: 1px solid var(--border);
    }
    .prose pre, pre {
      margin: 12px 0;
      padding: 13px 15px;
      border-radius: 9px;
      background: var(--surface);
      border: 1px solid var(--border);
      overflow-x: auto;
      font-size: 12.5px;
      line-height: 1.5;
    }
    .prose pre code { border: none; padding: 0; background: transparent; }
    .prose table {
      width: 100%;
      border-collapse: collapse;
      margin: 14px 0;
      font-size: 13.5px;
    }
    .prose th, .prose td {
      border: 1px solid var(--border);
      padding: 8px 10px;
      text-align: left;
    }
    .prose th { background: var(--surface); font-weight: 600; }
    .prose blockquote {
      margin: 14px 0;
      padding: 10px 14px;
      border-left: 3px solid var(--accent);
      background: var(--surface);
      border-radius: 0 8px 8px 0;
      color: var(--muted);
    }
    .prose img {
      max-width: 100%;
      height: auto;
      border-radius: 10px;
      border: 1px solid var(--border);
      margin: 14px 0;
      display: block;
    }
    .docs-section { margin-top: 28px; }
    .docs-section-head {
      display: flex;
      align-items: baseline;
      justify-content: space-between;
      margin-bottom: 14px;
    }
    .docs-section-head h2 { margin: 0; font-size: 15px; font-weight: 600; color: var(--text-strong); letter-spacing: -0.01em; }
    .docs-section-head span { font-size: 12px; color: var(--muted); }
    .docs-grid {
      display: grid;
      grid-template-columns: repeat(auto-fill, minmax(250px, 1fr));
      gap: 12px;
    }
    .doc-link {
      display: flex;
      flex-direction: column;
      gap: 10px;
      padding: 16px;
      border-radius: 12px;
      border: 1px solid var(--border);
      background: var(--card);
      color: var(--text);
      text-decoration: none;
      transition: border-color 0.15s, background 0.15s, transform 0.15s;
    }
    .doc-link:hover {
      border-color: var(--accent);
      background: var(--surface);
      text-decoration: none;
      transform: translateY(-1px);
    }
    .doc-link-top {
      display: flex;
      align-items: center;
      justify-content: space-between;
    }
    .doc-ico {
      width: 32px;
      height: 32px;
      border-radius: 8px;
      background: rgba(196, 113, 74, 0.12);
      color: var(--accent);
      display: inline-flex;
      align-items: center;
      justify-content: center;
    }
    .doc-ico svg { width: 16px; height: 16px; }
    .doc-arrow {
      font-size: 13px;
      color: var(--muted);
      opacity: 0.45;
      transition: opacity 0.15s, transform 0.15s, color 0.15s;
    }
    .doc-link:hover .doc-arrow {
      opacity: 1;
      color: var(--accent);
      transform: translateX(2px);
    }
    .doc-link strong { display: block; font-size: 14px; font-weight: 600; color: var(--text-strong); margin-bottom: 4px; }
    .doc-link span { display: block; font-size: 12.5px; line-height: 1.45; color: var(--muted); }
`

const sidebarHTML = `
    <aside>
      <a class="brand" href="{{.RootPrefix}}index.html">CTX <span>v0.2.0</span></a>
      <nav>
        <a href="{{.RootPrefix}}index.html"{{if eq .ActiveSlug "home"}} class="active"{{end}}><svg class="nav-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round"><path d="M12 2L2 7l10 5 10-5-10-5z"/><path d="M2 17l10 5 10-5"/><path d="M2 12l10 5 10-5"/></svg><span>Обзор и установка</span></a>
        <div class="nav-sep"></div>
        {{range .Docs}}
        <a href="{{$.RootPrefix}}docs/{{.Slug}}.html"{{if eq $.ActiveSlug .Slug}} class="active"{{end}}><svg class="nav-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round">{{.Icon}}</svg><span>{{.Title}}</span></a>
        {{end}}
        <div class="nav-sep"></div>
        <a href="https://github.com/semyenov/sdd-harness"><svg class="nav-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round"><path d="M15 22v-4a4.8 4.8 0 0 0-1-3.5c3 0 6-2 6-5.5.08-1.25-.27-2.48-1-3.5.28-1.15.28-2.35 0-3.5 0 0-1 0-3 1.5-2.64-.5-5.36-.5-8 0C6 2 5 2 5 2c-.3 1.15-.3 2.35 0 3.5A5.403 5.403 0 0 0 4 9c0 3.5 3 5.5 6 5.5-.39.49-.68 1.05-.85 1.65-.17.6-.22 1.23-.15 1.85v4"/><path d="M9 18c-4.51 2-5-2-7-2"/></svg><span>GitHub Repo</span></a>
        <a href="https://github.com/semyenov/sdd-harness/releases"><svg class="nav-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round"><path d="M20.59 13.41l-7.17 7.17a2 2 0 0 1-2.83 0L2 12V2h10l8.59 8.59a2 2 0 0 1 0 2.82z"/><line x1="7" y1="7" x2="7.01" y2="7"/></svg><span>Releases</span></a>
      </nav>
    </aside>
`

const docPageTmpl = `<!doctype html>
<html lang="ru">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{.Title}} — CTX</title>
  <style>` + sharedCSS + `
    .mermaid {
      position: relative;
      margin: 16px 0;
      padding: 16px;
      border-radius: 10px;
      background: var(--card);
      border: 1px solid var(--border);
      overflow-x: auto;
      text-align: center;
      cursor: zoom-in;
      transition: border-color 0.15s;
    }
    .mermaid:hover { border-color: var(--muted); }
    .mermaid::after {
      content: "Открыть";
      position: absolute;
      top: 8px;
      right: 10px;
      font-size: 11px;
      color: var(--muted);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: 6px;
      padding: 2px 7px;
      opacity: 0.7;
    }
    .mermaid:hover::after { opacity: 1; color: var(--text-strong); border-color: var(--muted); }
    #mermaid-modal {
      display: none;
      position: fixed;
      inset: 0;
      z-index: 100;
      background: rgba(15, 13, 12, 0.82);
      backdrop-filter: blur(6px);
      padding: 20px;
      flex-direction: column;
      gap: 12px;
    }
    #mermaid-modal.open { display: flex; }
    .mm-bar {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 12px;
    }
    .mm-hint {
      font-size: 12px;
      color: var(--muted);
    }
    .mm-actions {
      display: flex;
      align-items: center;
      gap: 6px;
    }
    .mm-bar button {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      gap: 6px;
      height: 32px;
      min-width: 32px;
      background: var(--card);
      color: var(--text);
      border: 1px solid var(--border);
      border-radius: 8px;
      padding: 0 10px;
      font-size: 12.5px;
      cursor: pointer;
    }
    .mm-bar button svg { width: 15px; height: 15px; }
    .mm-bar button:hover { border-color: var(--muted); color: var(--text-strong); background: var(--surface); }
    .mm-pct {
      font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
      font-size: 12px;
      color: var(--muted);
      min-width: 44px;
      text-align: center;
    }
    .mm-stage {
      flex: 1;
      overflow: hidden;
      background: var(--card);
      border: 1px solid var(--border);
      border-radius: 12px;
      padding: 24px;
      display: flex;
      align-items: center;
      justify-content: center;
      cursor: grab;
      user-select: none;
    }
    .mm-stage.dragging { cursor: grabbing; }
    .mm-stage svg {
      max-width: none !important;
      height: auto !important;
      transform-origin: center center;
    }
  </style>
</head>
<body>
  <div class="layout">` + sidebarHTML + `
    <main class="prose">
      {{.Body}}
    </main>
  </div>
  <div id="mermaid-modal" role="dialog" aria-modal="true" aria-label="Просмотр схемы">
    <div class="mm-bar">
      <span class="mm-hint">Перетаскивайте мышкой · Колесо — масштаб · Esc — закрыть</span>
      <div class="mm-actions">
        <button type="button" id="mm-out" title="Уменьшить"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="8"/><line x1="21" y1="21" x2="16.65" y2="16.65"/><line x1="8" y1="11" x2="14" y2="11"/></svg></button>
        <span class="mm-pct" id="mm-pct">100%</span>
        <button type="button" id="mm-in" title="Увеличить"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="8"/><line x1="21" y1="21" x2="16.65" y2="16.65"/><line x1="11" y1="8" x2="11" y2="14"/><line x1="8" y1="11" x2="14" y2="11"/></svg></button>
        <button type="button" id="mm-reset" title="Вписать в экран"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><polyline points="15 3 21 3 21 9"/><polyline points="9 21 3 21 3 15"/><line x1="21" y1="3" x2="14" y2="10"/><line x1="3" y1="21" x2="10" y2="14"/></svg><span>Вписать</span></button>
        <button type="button" id="mm-close" title="Закрыть"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/></svg></button>
      </div>
    </div>
    <div class="mm-stage" id="mm-stage"></div>
  </div>
  <script type="module">
    const blocks = document.querySelectorAll('pre > code.language-mermaid');
    if (blocks.length > 0) {
      const { default: mermaid } = await import('https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.esm.min.mjs');
      const isDark = window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches;
      mermaid.initialize({
        startOnLoad: false,
        theme: 'base',
        flowchart: { htmlLabels: false, padding: 16 },
        themeVariables: isDark ? {
          darkMode: true,
          background: '#1f1c19',
          mainBkg: '#2c2723',
          primaryColor: '#2c2723',
          primaryTextColor: '#f5f2ed',
          primaryBorderColor: '#574f46',
          secondaryColor: '#25211e',
          tertiaryColor: '#1a1715',
          lineColor: '#8f867c',
          textColor: '#e5dfd6',
          clusterBkg: '#1b1815',
          clusterBorder: '#3e3832',
          edgeLabelBackground: '#1f1c19',
          attributeBackgroundColorOdd: '#25211d',
          attributeBackgroundColorEven: '#1e1b18'
        } : {
          darkMode: false,
          background: '#ffffff',
          mainBkg: '#ffffff',
          primaryColor: '#ffffff',
          primaryTextColor: '#1c1917',
          primaryBorderColor: '#cfc6ba',
          secondaryColor: '#f5f1eb',
          tertiaryColor: '#faf8f5',
          lineColor: '#78716c',
          textColor: '#3b3630',
          clusterBkg: '#f5f1eb',
          clusterBorder: '#e2d9ce',
          edgeLabelBackground: '#ffffff',
          attributeBackgroundColorOdd: '#ffffff',
          attributeBackgroundColorEven: '#f5f1eb'
        }
      });
      blocks.forEach((code) => {
        const div = document.createElement('div');
        div.className = 'mermaid';
        div.textContent = code.textContent;
        code.parentElement.replaceWith(div);
      });
      await mermaid.run({ querySelector: '.mermaid' });

      const modal = document.getElementById('mermaid-modal');
      const stage = document.getElementById('mm-stage');
      const pctEl = document.getElementById('mm-pct');
      let scale = 1, fitScale = 1, tx = 0, ty = 0, dragging = false, sx = 0, sy = 0;
      const applyTransform = () => {
        const svg = stage.querySelector('svg');
        if (svg) svg.style.transform = 'translate(' + tx + 'px,' + ty + 'px) scale(' + scale + ')';
        if (pctEl) pctEl.textContent = Math.round(scale * 100) + '%';
      };
      const computeFit = () => {
        const svg = stage.querySelector('svg');
        if (!svg) return 1;
        const w = parseFloat(svg.getAttribute('width')) || 0;
        const h = parseFloat(svg.getAttribute('height')) || 0;
        if (!w || !h) return 1;
        const sw = Math.max(200, stage.clientWidth - 48);
        const sh = Math.max(200, stage.clientHeight - 48);
        return Math.min(sw / w, sh / h, 2.0);
      };
      document.querySelectorAll('.mermaid').forEach((el) => {
        el.addEventListener('click', () => {
          const svg = el.querySelector('svg');
          if (!svg) return;
          stage.innerHTML = '';
          const clone = svg.cloneNode(true);
          clone.removeAttribute('style');
          const vb = svg.viewBox && svg.viewBox.baseVal;
          const natW = (vb && vb.width > 0) ? vb.width : svg.getBoundingClientRect().width;
          const natH = (vb && vb.height > 0) ? vb.height : svg.getBoundingClientRect().height;
          if (natW > 0 && natH > 0) {
            clone.setAttribute('width', String(natW));
            clone.setAttribute('height', String(natH));
          }
          clone.style.flexShrink = '0';
          clone.style.maxWidth = 'none';
          clone.style.maxHeight = 'none';
          stage.appendChild(clone);
          modal.classList.add('open');
          requestAnimationFrame(() => {
            fitScale = computeFit();
            scale = fitScale; tx = 0; ty = 0;
            applyTransform();
          });
        });
      });
      stage.addEventListener('mousedown', (e) => {
        dragging = true; sx = e.clientX - tx; sy = e.clientY - ty;
        stage.classList.add('dragging');
      });
      window.addEventListener('mousemove', (e) => {
        if (!dragging) return;
        tx = e.clientX - sx; ty = e.clientY - sy;
        applyTransform();
      });
      window.addEventListener('mouseup', () => {
        if (!dragging) return;
        dragging = false; stage.classList.remove('dragging');
      });
      stage.addEventListener('wheel', (e) => {
        e.preventDefault();
        const delta = e.deltaY < 0 ? 0.15 : -0.15;
        scale = Math.min(4, Math.max(0.3, scale + delta));
        applyTransform();
      }, { passive: false });
      document.getElementById('mm-in').onclick = () => { scale = Math.min(4, scale + 0.25); applyTransform(); };
      document.getElementById('mm-out').onclick = () => { scale = Math.max(0.3, scale - 0.25); applyTransform(); };
      document.getElementById('mm-reset').onclick = () => { fitScale = computeFit(); scale = fitScale; tx = 0; ty = 0; applyTransform(); };
      const close = () => modal.classList.remove('open');
      document.getElementById('mm-close').onclick = close;
      modal.addEventListener('click', (e) => { if (e.target === modal) close(); });
      document.addEventListener('keydown', (e) => { if (e.key === 'Escape') close(); });
    }
  </script>
</body>
</html>`

const indexPageTmpl = `<!doctype html>
<html lang="ru">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{.Title}}</title>
  <style>` + sharedCSS + `
    .hero { margin-bottom: 28px; }
    .hero-pills { display: flex; flex-wrap: wrap; gap: 6px; margin-bottom: 14px; }
    .hero-pill {
      font-size: 11.5px;
      font-weight: 500;
      padding: 2px 9px;
      border-radius: 999px;
      background: var(--surface);
      border: 1px solid var(--border);
      color: var(--muted);
    }
    .hero h1 { margin: 0 0 10px; font-size: 32px; letter-spacing: -0.025em; color: var(--text-strong); line-height: 1.15; }
    .hero p { margin: 0 0 20px; color: var(--muted); font-size: 15.5px; max-width: 660px; }
    .hero-cta { display: flex; flex-wrap: wrap; gap: 10px; }
    .btn-primary, .btn-secondary {
      display: inline-flex;
      align-items: center;
      gap: 7px;
      height: 36px;
      padding: 0 14px;
      border-radius: 8px;
      font-size: 13.5px;
      font-weight: 600;
      text-decoration: none;
    }
    .btn-primary { background: var(--accent); color: #fff; }
    .btn-primary:hover { opacity: 0.92; text-decoration: none; }
    .btn-secondary { background: var(--card); color: var(--text-strong); border: 1px solid var(--border); font-weight: 500; }
    .btn-secondary:hover { border-color: var(--muted); text-decoration: none; }
    .install-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; margin-bottom: 12px; }
    .install-head h2 { margin: 0; font-size: 15px; color: var(--text-strong); }
    .os-tabs { display: inline-flex; gap: 4px; background: var(--surface); padding: 3px; border-radius: 8px; border: 1px solid var(--border); }
    .os-tab {
      background: transparent;
      border: none;
      color: var(--muted);
      font-size: 12px;
      font-weight: 500;
      padding: 4px 10px;
      border-radius: 6px;
      cursor: pointer;
    }
    .os-tab.active { background: var(--card); color: var(--text-strong); box-shadow: 0 1px 2px rgba(0,0,0,0.12); }
    .code-wrap { position: relative; }
    .code-wrap pre { padding-right: 92px; margin: 0; }
    .copy-btn {
      position: absolute;
      top: 8px;
      right: 8px;
      height: 28px;
      padding: 0 10px;
      border-radius: 6px;
      border: 1px solid var(--border);
      background: var(--card);
      color: var(--muted);
      font-size: 11.5px;
      cursor: pointer;
    }
    .copy-btn:hover { color: var(--text-strong); border-color: var(--muted); }
    .step-label { font-size: 12px; font-weight: 600; color: var(--muted); margin: 14px 0 6px; }
  </style>
</head>
<body>
  <div class="layout">` + sidebarHTML + `
    <main>
      <div class="hero">
        <div class="hero-pills">
          <span class="hero-pill">v0.2.0</span>
          <span class="hero-pill">1 клиентский + 1 серверный бинарник</span>
          <span class="hero-pill">Pure Go · Zero Node.js / Python</span>
          <span class="hero-pill">agy · Codex · pi-go</span>
        </div>
        <h1>CTX — Spec-Driven Control Plane</h1>
        <p>Вся платформа — это <strong>один бинарник <code>ctx</code></strong> на ноутбуке разработчика (CLI, демон, хуки, TUI и навык) и <strong>один бинарник <code>ctx-serve</code></strong> на сервере команды (Web UI, API, MCP и раздача обновлений). Без Node.js, Python, Docker и боли с зависимостями на рабочих машинах.</p>
        <div class="hero-cta">
          <a class="btn-primary" href="./docs/why-ctx.html">Философия и концепты &rarr;</a>
          <a class="btn-secondary" href="./docs/team-rollout.html">Внедрение в команде</a>
        </div>
      </div>

      <section class="card">
        <div class="install-head">
          <h2>Быстрая установка</h2>
          <div class="os-tabs" role="tablist">
            <button type="button" class="os-tab active" data-os="unix">macOS / Linux</button>
            <button type="button" class="os-tab" data-os="win">Windows (PowerShell)</button>
          </div>
        </div>
        <div class="code-wrap" data-panel="unix">
          <pre><code id="cmd-unix">curl -fsSL https://semyenov.github.io/sdd-harness/install.sh | sh</code></pre>
          <button type="button" class="copy-btn" data-copy="cmd-unix">Копировать</button>
        </div>
        <div class="code-wrap" data-panel="win" style="display:none">
          <pre><code id="cmd-win">irm https://semyenov.github.io/sdd-harness/install.ps1 | iex</code></pre>
          <button type="button" class="copy-btn" data-copy="cmd-win">Копировать</button>
        </div>
        <div class="step-label">Подключение к командному Hub и brownfield-репозиторию</div>
        <div class="code-wrap">
          <pre><code id="cmd-setup">printf '%s\n' '&lt;TOKEN&gt;' | ctx setup --url https://ctx.company.internal --token-stdin
ctx init
ctx agent discover --dir .</code></pre>
          <button type="button" class="copy-btn" data-copy="cmd-setup">Копировать</button>
        </div>
      </section>

      <section class="docs-section">
        <div class="docs-section-head">
          <h2>Документация</h2>
          <span>9 разделов</span>
        </div>
        <div class="docs-grid">
          {{range .Docs}}
          <a class="doc-link" href="./docs/{{.Slug}}.html">
            <div class="doc-link-top">
              <div class="doc-ico"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round">{{.Icon}}</svg></div>
              <span class="doc-arrow">&rarr;</span>
            </div>
            <div>
              <strong>{{.Title}}</strong>
              <span>{{.Desc}}</span>
            </div>
          </a>
          {{end}}
        </div>
      </section>
    </main>
  </div>
  <script>
    document.querySelectorAll('.os-tab').forEach((btn) => {
      btn.addEventListener('click', () => {
        const os = btn.dataset.os;
        document.querySelectorAll('.os-tab').forEach((b) => b.classList.toggle('active', b === btn));
        document.querySelectorAll('[data-panel]').forEach((p) => { p.style.display = p.dataset.panel === os ? '' : 'none'; });
      });
    });
    document.querySelectorAll('.copy-btn').forEach((btn) => {
      btn.addEventListener('click', async () => {
        const el = document.getElementById(btn.dataset.copy);
        if (!el) return;
        try {
          await navigator.clipboard.writeText(el.textContent);
          const prev = btn.textContent;
          btn.textContent = 'Скопировано';
          setTimeout(() => { btn.textContent = prev; }, 1500);
        } catch (_) {}
      });
    });
  </script>
</body>
</html>`
