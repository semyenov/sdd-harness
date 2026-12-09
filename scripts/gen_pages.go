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
}

var docsList = []docSpec{
	{Src: "docs/why-ctx-and-concepts.md", Slug: "why-ctx", Title: "Зачем CTX и концепты", Desc: "Что мы построили, почему это работает и на какие статьи индустрии опирается"},
	{Src: "docs/TEAM_ROLLOUT.md", Slug: "team-rollout", Title: "Внедрение в команде", Desc: "Топология, TLS/SSE, GitHub Releases, роли и 4-недельный rollout"},
	{Src: "docs/quickstart-and-demo.md", Slug: "quickstart", Title: "Quickstart и демо", Desc: "Локальный запуск стека ctx-* и первый цикл за 5 минут"},
	{Src: "docs/architecture.md", Slug: "architecture", Title: "Архитектура", Desc: "C4, Web UI v2 (templ + Tailwind v4), PG 17, OpenViking"},
	{Src: "docs/workflow-and-collaboration.md", Slug: "workflow", Title: "SDD-цикл и почта", Desc: "OpenSpec, чекпоинты, From/To адресация и подписки"},
	{Src: "docs/context-and-knowledge.md", Slug: "context", Title: "Контекст и знания", Desc: "Brownfield Discovery (BMAD), JIT pack, векторный поиск Cmd+K"},
	{Src: "docs/security-and-resilience.md", Slug: "security", Title: "Безопасность", Desc: "Fail-closed секреты, строгий CSP, --token-stdin, checksums"},
	{Src: "docs/walkthrough.md", Slug: "walkthrough", Title: "Сквозной Walkthrough", Desc: "Полный пример задачи от ctx agent start до финализации"},
	{Src: "docs/ctx-team-presentation.md", Slug: "presentation", Title: "Презентация для команды", Desc: "Слайды для знакомства команды с CTX v0.2.0"},
}

type pageData struct {
	Title      string
	ActiveSlug string
	RootPrefix string
	Docs       []docSpec
	Body       template.HTML
}

var mdLinkRe = regexp.MustCompile(`href="(\./)?([A-Za-z0-9._-]+\.md)(#[^"]*)?"`)
var navLineRe = regexp.MustCompile(`(?s)^\s*<p>(<strong>)?Навигация:(</strong>)?.*?</p>\s*`)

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
      display: block;
      padding: 7px 10px;
      margin-bottom: 2px;
      border-radius: 8px;
      font-size: 13px;
      color: var(--muted);
    }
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
    .docs-grid {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(230px, 1fr));
      gap: 10px;
      margin-top: 8px;
    }
    .doc-link {
      display: block;
      padding: 12px 14px;
      border-radius: 10px;
      border: 1px solid var(--border);
      background: var(--surface);
      color: var(--text);
    }
    .doc-link:hover { border-color: var(--accent); text-decoration: none; }
    .doc-link strong { display: block; font-size: 13.5px; margin-bottom: 2px; }
    .doc-link span { display: block; font-size: 12px; color: var(--muted); }
`

const sidebarHTML = `
    <aside>
      <a class="brand" href="{{.RootPrefix}}index.html">CTX <span>v0.2.0</span></a>
      <nav>
        <a href="{{.RootPrefix}}index.html"{{if eq .ActiveSlug "home"}} class="active"{{end}}>Установка и обзор</a>
        <div class="nav-sep"></div>
        {{range .Docs}}
        <a href="{{$.RootPrefix}}docs/{{.Slug}}.html"{{if eq $.ActiveSlug .Slug}} class="active"{{end}}>{{.Title}}</a>
        {{end}}
        <div class="nav-sep"></div>
        <a href="https://github.com/semyenov/sdd-harness">GitHub Repo &rarr;</a>
        <a href="https://github.com/semyenov/sdd-harness/releases">Releases &rarr;</a>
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
      background: rgba(15, 13, 12, 0.88);
      padding: 24px;
      flex-direction: column;
      gap: 12px;
    }
    #mermaid-modal.open { display: flex; }
    .mm-bar {
      display: flex;
      justify-content: flex-end;
      gap: 8px;
    }
    .mm-bar button {
      background: var(--card);
      color: var(--text);
      border: 1px solid var(--border);
      border-radius: 8px;
      padding: 6px 12px;
      font-size: 13px;
      cursor: pointer;
    }
    .mm-bar button:hover { border-color: var(--accent); color: var(--accent); }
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
      <button type="button" id="mm-out">−</button>
      <button type="button" id="mm-reset">100%</button>
      <button type="button" id="mm-in">+</button>
      <button type="button" id="mm-close">Закрыть (Esc)</button>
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
      let scale = 1.25, tx = 0, ty = 0, dragging = false, sx = 0, sy = 0;
      const applyTransform = () => {
        const svg = stage.querySelector('svg');
        if (svg) svg.style.transform = 'translate(' + tx + 'px,' + ty + 'px) scale(' + scale + ')';
      };
      document.querySelectorAll('.mermaid').forEach((el) => {
        el.addEventListener('click', () => {
          const svg = el.querySelector('svg');
          if (!svg) return;
          stage.innerHTML = '';
          const clone = svg.cloneNode(true);
          clone.removeAttribute('style');
          stage.appendChild(clone);
          scale = 1.25; tx = 0; ty = 0;
          applyTransform();
          modal.classList.add('open');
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
        scale = Math.min(4, Math.max(0.4, scale + delta));
        applyTransform();
      }, { passive: false });
      document.getElementById('mm-in').onclick = () => { scale = Math.min(4, scale + 0.25); applyTransform(); };
      document.getElementById('mm-out').onclick = () => { scale = Math.max(0.4, scale - 0.25); applyTransform(); };
      document.getElementById('mm-reset').onclick = () => { scale = 1; tx = 0; ty = 0; applyTransform(); };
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
  <style>` + sharedCSS + `</style>
</head>
<body>
  <div class="layout">` + sidebarHTML + `
    <main>
      <h1 style="margin:0 0 8px;font-size:28px;letter-spacing:-0.02em;">CTX (sdd-harness)</h1>
      <p style="margin:0 0 24px;color:var(--muted);font-size:15px;">Командная платформа Spec-Driven Development для людей и параллельных ИИ-агентов (agy, Codex, pi-go) на чистом Go.</p>

      <section class="card">
        <h2>1. Установка CLI (macOS и Linux)</h2>
        <pre><code>curl -fsSL https://semyenov.github.io/sdd-harness/install.sh | sh</code></pre>
      </section>

      <section class="card">
        <h2>Установка на Windows (PowerShell)</h2>
        <pre><code>irm https://semyenov.github.io/sdd-harness/install.ps1 | iex</code></pre>
      </section>

      <section class="card">
        <h2>2. Подключение к командному Hub и brownfield-репозиторию</h2>
        <pre><code>printf '%s\n' '&lt;TOKEN&gt;' | ctx setup --url https://ctx.company.internal --token-stdin
ctx init
ctx agent discover --dir .</code></pre>
      </section>

      <section class="card">
        <h2>Полная документация</h2>
        <div class="docs-grid">
          {{range .Docs}}
          <a class="doc-link" href="./docs/{{.Slug}}.html">
            <strong>{{.Title}}</strong>
            <span>{{.Desc}}</span>
          </a>
          {{end}}
        </div>
      </section>
    </main>
  </div>
</body>
</html>`
