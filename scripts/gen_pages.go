//go:build pagesgen

package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	stdhtml "html"
	"html/template"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"gopkg.in/yaml.v3"
)

const defaultRepoBlobBase = "https://github.com/semyenov/sdd-harness/blob/main"

type docFrontmatter struct {
	Title     string   `yaml:"title"`
	Status    string   `yaml:"status"`
	Scope     string   `yaml:"scope"`
	AffectsC4 []string `yaml:"affects_c4"`
}

type tocItem struct {
	Level int
	ID    string
	Text  string
}

type pagerLink struct {
	Title string
	Href  string
}

type docSpec struct {
	Src        string
	RelSrc     string
	Slug       string
	OutRelPath string
	Group      string
	Title      string
	Desc       string
	Icon       template.HTML
	Meta       docFrontmatter
}

type searchHeading struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type searchEntry struct {
	Title    string          `json:"title"`
	Slug     string          `json:"slug"`
	Group    string          `json:"group"`
	URL      string          `json:"url"`
	Desc     string          `json:"desc,omitempty"`
	Headings []searchHeading `json:"headings,omitempty"`
	Excerpt  string          `json:"excerpt"`
}

type generateConfig struct {
	RootDir      string
	OutDir       string
	RepoBlobBase string
	WarnWriter   io.Writer
}

type generateStats struct {
	DocCount int
	ADRCount int
}

const adrIconSVG = template.HTML(`<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><line x1="16" y1="13" x2="8" y2="13"/><line x1="16" y1="17" x2="8" y2="17"/>`)

var docsList = []docSpec{
	{Src: "docs/why-ctx-and-concepts.md", RelSrc: "why-ctx-and-concepts.md", Slug: "why-ctx", OutRelPath: "why-ctx.html", Group: "docs", Title: "Философия и концепты", Desc: "Отказы агентной разработки, гарантии CTX, C4 и диалектика", Icon: `<path d="M12 2a7 7 0 0 0-4 12.7V17a1 1 0 0 0 1 1h6a1 1 0 0 0 1-1v-2.3A7 7 0 0 0 12 2z"/><path d="M9 21h6"/>`},
	{Src: "docs/TEAM_ROLLOUT.md", RelSrc: "TEAM_ROLLOUT.md", Slug: "team-rollout", OutRelPath: "team-rollout.html", Group: "docs", Title: "Внедрение в команде", Desc: "Топология, TLS/SSE, GitHub Releases, роли и 4-недельный rollout", Icon: `<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/>`},
	{Src: "docs/quickstart-and-demo.md", RelSrc: "quickstart-and-demo.md", Slug: "quickstart", OutRelPath: "quickstart.html", Group: "docs", Title: "Локальный запуск", Desc: "Поднятие стека ctx-* и первый цикл за 5 минут", Icon: `<polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/>`},
	{Src: "docs/architecture.md", RelSrc: "architecture.md", Slug: "architecture", OutRelPath: "architecture.html", Group: "docs", Title: "Архитектура", Desc: "C4, Web UI v2 (templ + Tailwind v4), service-слой, PG 17, OpenViking", Icon: `<path d="M21 8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16Z"/><path d="m3.3 7 8.7 5 8.7-5"/><path d="M12 22V12"/>`},
	{Src: "docs/workflow-and-collaboration.md", RelSrc: "workflow-and-collaboration.md", Slug: "workflow", OutRelPath: "workflow.html", Group: "docs", Title: "Рабочий цикл и почта", Desc: "OpenSpec, CHECKPOINT 1/2, From/To адресация, /adrs и repo sync", Icon: `<circle cx="18" cy="18" r="3"/><circle cx="6" cy="6" r="3"/><path d="M6 21V9a9 9 0 0 0 9 9"/>`},
	{Src: "docs/context-and-knowledge.md", RelSrc: "context-and-knowledge.md", Slug: "context", OutRelPath: "context.html", Group: "docs", Title: "Контекст и память", Desc: "Brownfield Discovery (gotreesitter), слоистый pack, /adrs и поиск Cmd+K", Icon: `<path d="M4 19.5v-15A2.5 2.5 0 0 1 6.5 2H19a1 1 0 0 1 1 1v18a1 1 0 0 1-1 1H6.5a1 1 0 0 1 0-5H20"/>`},
	{Src: "docs/security-and-resilience.md", RelSrc: "security-and-resilience.md", Slug: "security", OutRelPath: "security.html", Group: "docs", Title: "Безопасность", Desc: "Fail-closed shell-политика, секреты, строгий CSP, Ed25519, checksums", Icon: `<path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/>`},
	{Src: "docs/walkthrough.md", RelSrc: "walkthrough.md", Slug: "walkthrough", OutRelPath: "walkthrough.html", Group: "docs", Title: "Пример задачи", Desc: "Сквозной разбор от ctx agent start, /adrs и /projects до финализации", Icon: `<path d="M4 17l6-6-6-6"/><path d="M12 19h8"/>`},
	{Src: "docs/ROADMAP.md", RelSrc: "ROADMAP.md", Slug: "roadmap", OutRelPath: "roadmap.html", Group: "docs", Title: "Дорожная карта", Desc: "Статус волн развития CTX, выполненных рефакторингов и следующих этапов", Icon: `<path d="M3 3v18h18"/><path d="m19 9-5 5-4-4-3 3"/>`},
	{Src: "docs/ctx-team-presentation.md", RelSrc: "ctx-team-presentation.md", Slug: "presentation", OutRelPath: "presentation.html", Group: "docs", Title: "Презентация", Desc: "Обзорные слайды по архитектуре и процессу CTX v0.4.0", Icon: `<path d="M2 3h20"/><path d="M21 3v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V3"/><path d="m7 21 5-5 5 5"/>`},
}

type pageData struct {
	Title        string
	ActiveSlug   string
	RootPrefix   string
	Docs         []docSpec
	ADRDocs      []docSpec
	DocsCountStr string
	ADRCountStr  string
	Body         template.HTML
	TOC          []tocItem
	Prev         *pagerLink
	Next         *pagerLink
	IsADR        bool
	Meta         docFrontmatter
}

var (
	navLineRe    = regexp.MustCompile(`(?s)<p>(<strong>)?Навигация:(</strong>)?.*?</p>\s*(<hr\s*/?>\s*)?`)
	alertRe      = regexp.MustCompile(`(?is)<blockquote>\s*<p>\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\](?:<br\s*/?>|\r?\n|\s*)(.*?)</p>(.*?)</blockquote>`)
	tableRe      = regexp.MustCompile(`(?is)<table\b[^>]*>.*?</table>`)
	headingRe    = regexp.MustCompile(`(?is)<h([23])\s+[^>]*id="([^"]+)"[^>]*>(.*?)</h[23]>`)
	hrefAttrRe   = regexp.MustCompile(`href="([^"]+)"`)
	srcAttrRe    = regexp.MustCompile(`src="([^"]+)"`)
	htmlTagRe    = regexp.MustCompile(`<[^>]+>`)
	whitespaceRe = regexp.MustCompile(`\s+`)
	firstH1Re    = regexp.MustCompile(`(?m)^#\s+(.+)$`)
)

func main() {
	outDir := flag.String("out", "_site", "output directory for GitHub Pages")
	rootDir := flag.String("root", ".", "repository root directory")
	repoBlobBase := flag.String("repo-blob-base", defaultRepoBlobBase, "GitHub blob base URL for repository links outside docs/")
	flag.Parse()

	stats, err := generateSite(generateConfig{
		RootDir:      *rootDir,
		OutDir:       *outDir,
		RepoBlobBase: *repoBlobBase,
		WarnWriter:   os.Stderr,
	})
	if err != nil {
		fatal(err)
	}
	fmt.Printf("Generated GitHub Pages site in %s (%d docs, %d ADRs)\n", *outDir, stats.DocCount, stats.ADRCount)
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, "gen_pages: %v\n", err)
	os.Exit(1)
}

func formatSectionCount(n int) string {
	mod100 := n % 100
	mod10 := n % 10
	switch {
	case mod100 >= 11 && mod100 <= 14:
		return fmt.Sprintf("%d разделов", n)
	case mod10 == 1:
		return fmt.Sprintf("%d раздел", n)
	case mod10 >= 2 && mod10 <= 4:
		return fmt.Sprintf("%d раздела", n)
	default:
		return fmt.Sprintf("%d разделов", n)
	}
}

func formatADRCount(n int) string {
	mod100 := n % 100
	mod10 := n % 10
	switch {
	case mod100 >= 11 && mod100 <= 14:
		return fmt.Sprintf("%d решений", n)
	case mod10 == 1:
		return fmt.Sprintf("%d решение", n)
	case mod10 >= 2 && mod10 <= 4:
		return fmt.Sprintf("%d решения", n)
	default:
		return fmt.Sprintf("%d решений", n)
	}
}

// splitFrontmatter parses optional leading YAML frontmatter delimited by ---.
// On missing frontmatter it returns empty metadata, raw content, and nil error.
// On malformed or unclosed frontmatter it returns a diagnostic error alongside a safe fallback body.
func splitFrontmatter(raw []byte) (docFrontmatter, []byte, error) {
	var zero docFrontmatter
	norm := bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	if !bytes.HasPrefix(norm, []byte("---\n")) {
		return zero, raw, nil
	}
	rest := norm[len("---\n"):]
	idx := bytes.Index(rest, []byte("\n---"))
	if idx < 0 {
		return zero, raw, fmt.Errorf("unclosed YAML frontmatter delimiter")
	}
	fmBytes := rest[:idx]
	after := rest[idx+len("\n---"):]
	if len(after) > 0 && after[0] == '\n' {
		after = after[1:]
	} else if len(after) > 0 && after[0] != '\n' {
		// Trailing characters on closing fence line; keep safe fallback.
		if nl := bytes.IndexByte(after, '\n'); nl >= 0 {
			after = after[nl+1:]
		} else {
			after = nil
		}
	}

	var meta docFrontmatter
	if err := yaml.Unmarshal(fmBytes, &meta); err != nil {
		return zero, after, fmt.Errorf("invalid YAML frontmatter: %w", err)
	}
	return meta, after, nil
}

func discoverADRDocs(rootDir string, warnW io.Writer) ([]docSpec, error) {
	adrDir := filepath.Join(rootDir, "docs", "adr")
	entries, err := os.ReadDir(adrDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", adrDir, err)
	}

	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, "ADR-") && strings.HasSuffix(name, ".md") {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	var out []docSpec
	for _, name := range names {
		relSrc := "adr/" + name
		fullPath := filepath.Join(adrDir, name)
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", fullPath, err)
		}
		meta, body, fmErr := splitFrontmatter(raw)
		if fmErr != nil && warnW != nil {
			fmt.Fprintf(warnW, "gen_pages: warning: %s: %v\n", relSrc, fmErr)
		}

		baseSlug := strings.TrimSuffix(name, ".md")
		title := strings.TrimSpace(meta.Title)
		if title == "" {
			if m := firstH1Re.FindSubmatch(body); len(m) == 2 {
				title = strings.TrimSpace(string(m[1]))
			}
		}
		if title == "" {
			title = baseSlug
		}

		// Prefix short ADR ID (e.g. "ADR-0001") if not already in title.
		adrID := baseSlug
		if parts := strings.SplitN(baseSlug, "-", 3); len(parts) >= 2 {
			adrID = parts[0] + "-" + parts[1]
		}
		displayTitle := title
		if !strings.HasPrefix(displayTitle, adrID) {
			displayTitle = adrID + ": " + title
		}

		descParts := make([]string, 0, 2)
		if meta.Status != "" {
			descParts = append(descParts, "status: "+meta.Status)
		}
		if meta.Scope != "" {
			descParts = append(descParts, "scope: "+meta.Scope)
		}
		desc := strings.Join(descParts, " | ")
		if desc == "" {
			desc = "Архитектурное решение " + adrID
		}

		out = append(out, docSpec{
			Src:        "docs/" + relSrc,
			RelSrc:     relSrc,
			Slug:       "adr/" + baseSlug,
			OutRelPath: "adr/" + baseSlug + ".html",
			Group:      "adr",
			Title:      displayTitle,
			Desc:       desc,
			Icon:       adrIconSVG,
			Meta:       meta,
		})
	}
	return out, nil
}

func transformGitHubAlerts(rendered string) string {
	labels := map[string]struct {
		Title string
		Icon  string
	}{
		"note":      {Title: "Примечание", Icon: `<svg class="callout-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><line x1="12" y1="16" x2="12" y2="12"/><line x1="12" y1="8" x2="12.01" y2="8"/></svg>`},
		"tip":       {Title: "Совет", Icon: `<svg class="callout-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 2a7 7 0 0 0-4 12.7V17a1 1 0 0 0 1 1h6a1 1 0 0 0 1-1v-2.3A7 7 0 0 0 12 2z"/><path d="M9 21h6"/></svg>`},
		"important": {Title: "Важно", Icon: `<svg class="callout-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 22c5.523 0 10-4.477 10-10S17.523 2 12 2 2 6.477 2 12s4.477 10 10 10z"/><line x1="12" y1="8" x2="12" y2="12"/><line x1="12" y1="16" x2="12.01" y2="16"/></svg>`},
		"warning":   {Title: "Внимание", Icon: `<svg class="callout-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3Z"/><line x1="12" y1="9" x2="12" y2="13"/><line x1="12" y1="17" x2="12.01" y2="17"/></svg>`},
		"caution":   {Title: "Осторожно", Icon: `<svg class="callout-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><polygon points="7.86 2 16.14 2 22 7.86 22 16.14 16.14 22 7.86 22 2 16.14 2 7.86 7.86 2"/><line x1="12" y1="8" x2="12" y2="12"/><line x1="12" y1="16" x2="12.01" y2="16"/></svg>`},
	}

	return alertRe.ReplaceAllStringFunc(rendered, func(block string) string {
		m := alertRe.FindStringSubmatch(block)
		if len(m) < 4 {
			return block
		}
		kind := strings.ToLower(m[1])
		info, ok := labels[kind]
		if !ok {
			return block
		}
		firstPara := strings.TrimSpace(m[2])
		rest := strings.TrimSpace(m[3])

		var body strings.Builder
		if firstPara != "" {
			body.WriteString("<p>")
			body.WriteString(firstPara)
			body.WriteString("</p>")
		}
		if rest != "" {
			body.WriteString(rest)
		}
		return fmt.Sprintf(`<div class="callout callout-%s" role="note"><div class="callout-title">%s<span>%s</span></div><div class="callout-body">%s</div></div>`,
			kind, info.Icon, info.Title, body.String())
	})
}

func wrapTables(rendered string) string {
	return tableRe.ReplaceAllStringFunc(rendered, func(tbl string) string {
		return `<div class="table-wrap">` + tbl + `</div>`
	})
}

func extractTOC(rendered string) []tocItem {
	matches := headingRe.FindAllStringSubmatch(rendered, -1)
	if len(matches) == 0 {
		return nil
	}
	items := make([]tocItem, 0, len(matches))
	for _, m := range matches {
		level := 2
		if m[1] == "3" {
			level = 3
		}
		id := strings.TrimSpace(m[2])
		text := strings.TrimSpace(stdhtml.UnescapeString(htmlTagRe.ReplaceAllString(m[3], "")))
		text = whitespaceRe.ReplaceAllString(text, " ")
		if id == "" || text == "" {
			continue
		}
		items = append(items, tocItem{Level: level, ID: id, Text: text})
	}
	return items
}

func relSiteURL(fromDir, toPath string) string {
	fromDir = strings.TrimPrefix(path.Clean("/"+fromDir), "/")
	toPath = strings.TrimPrefix(path.Clean("/"+toPath), "/")
	if fromDir == "" || fromDir == "." {
		return toPath
	}
	fromParts := strings.Split(fromDir, "/")
	toParts := strings.Split(toPath, "/")
	common := 0
	for common < len(fromParts) && common < len(toParts) && fromParts[common] == toParts[common] {
		common++
	}
	ups := len(fromParts) - common
	parts := make([]string, 0, ups+len(toParts)-common)
	for i := 0; i < ups; i++ {
		parts = append(parts, "..")
	}
	parts = append(parts, toParts[common:]...)
	if len(parts) == 0 {
		return "."
	}
	return strings.Join(parts, "/")
}

func rewriteLinks(rendered, relSrc, outRelPath string, slugMap map[string]string, repoBlobBase string) string {
	srcDir := path.Dir("docs/" + relSrc)
	outDir := path.Dir("docs/" + outRelPath)
	blobBase := strings.TrimRight(repoBlobBase, "/")

	rendered = hrefAttrRe.ReplaceAllStringFunc(rendered, func(m string) string {
		sub := hrefAttrRe.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		href := sub[1]
		if href == "" ||
			strings.HasPrefix(href, "http://") ||
			strings.HasPrefix(href, "https://") ||
			strings.HasPrefix(href, "mailto:") ||
			strings.HasPrefix(href, "tel:") ||
			strings.HasPrefix(href, "#") {
			return m
		}

		rawPath := href
		fragment := ""
		if idx := strings.IndexByte(href, '#'); idx >= 0 {
			rawPath = href[:idx]
			fragment = href[idx:]
		}
		if rawPath == "" {
			return m
		}

		resolved := path.Clean(srcDir + "/" + rawPath)
		if dst, ok := slugMap[resolved]; ok {
			return fmt.Sprintf(`href="%s%s"`, relSiteURL(outDir, dst), fragment)
		}
		if strings.HasPrefix(resolved, "docs/assets/") {
			return fmt.Sprintf(`href="%s%s"`, relSiteURL(outDir, resolved), fragment)
		}
		if !strings.HasPrefix(resolved, "docs/") && !strings.HasPrefix(resolved, "..") && resolved != "." {
			return fmt.Sprintf(`href="%s/%s%s"`, blobBase, resolved, fragment)
		}
		return m
	})

	rendered = srcAttrRe.ReplaceAllStringFunc(rendered, func(m string) string {
		sub := srcAttrRe.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		src := sub[1]
		if src == "" ||
			strings.HasPrefix(src, "http://") ||
			strings.HasPrefix(src, "https://") ||
			strings.HasPrefix(src, "data:") {
			return m
		}
		resolved := path.Clean(srcDir + "/" + src)
		if strings.HasPrefix(resolved, "docs/assets/") {
			return fmt.Sprintf(`src="%s"`, relSiteURL(outDir, resolved))
		}
		return m
	})

	return rendered
}

func buildPlainExcerpt(renderedHTML string, maxRunes int) string {
	text := htmlTagRe.ReplaceAllString(renderedHTML, " ")
	text = stdhtml.UnescapeString(text)
	text = whitespaceRe.ReplaceAllString(strings.TrimSpace(text), " ")
	runes := []rune(text)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes])
	}
	return text
}

func rootPrefixForOutRel(outRelPath string) string {
	dir := path.Dir("docs/" + outRelPath)
	parts := strings.Split(dir, "/")
	return strings.Repeat("../", len(parts))
}

func generateSite(cfg generateConfig) (generateStats, error) {
	if cfg.RootDir == "" {
		cfg.RootDir = "."
	}
	if cfg.OutDir == "" {
		cfg.OutDir = "_site"
	}
	if cfg.RepoBlobBase == "" {
		cfg.RepoBlobBase = defaultRepoBlobBase
	}
	if cfg.WarnWriter == nil {
		cfg.WarnWriter = os.Stderr
	}

	if err := os.MkdirAll(filepath.Join(cfg.OutDir, "docs"), 0o755); err != nil {
		return generateStats{}, err
	}

	adrDocs, err := discoverADRDocs(cfg.RootDir, cfg.WarnWriter)
	if err != nil {
		return generateStats{}, err
	}

	allDocs := make([]docSpec, 0, len(docsList)+len(adrDocs))
	allDocs = append(allDocs, docsList...)
	allDocs = append(allDocs, adrDocs...)

	slugMap := make(map[string]string, len(allDocs)+1)
	slugMap["docs/README.md"] = "index.html"
	for _, d := range allDocs {
		slugMap[d.Src] = "docs/" + d.OutRelPath
	}

	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM, extension.Typographer),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(html.WithUnsafe()),
	)

	tmpl := template.Must(template.New("doc").Parse(docPageTmpl))
	indexTmpl := template.Must(template.New("index").Parse(indexPageTmpl))

	searchEntries := make([]searchEntry, 0, len(allDocs))

	for i, d := range allDocs {
		srcPath := filepath.Join(cfg.RootDir, filepath.FromSlash(d.Src))
		raw, err := os.ReadFile(srcPath)
		if err != nil {
			return generateStats{}, fmt.Errorf("read %s: %w", srcPath, err)
		}
		meta, bodyBytes, fmErr := splitFrontmatter(raw)
		if fmErr != nil {
			fmt.Fprintf(cfg.WarnWriter, "gen_pages: warning: %s: %v\n", d.Src, fmErr)
		}
		if d.Group == "adr" {
			meta = d.Meta
		}

		var buf bytes.Buffer
		if err := md.Convert(bodyBytes, &buf); err != nil {
			return generateStats{}, fmt.Errorf("convert %s: %w", d.Src, err)
		}

		rendered := navLineRe.ReplaceAllString(buf.String(), "")
		rendered = transformGitHubAlerts(rendered)
		rendered = wrapTables(rendered)
		rendered = rewriteLinks(rendered, d.RelSrc, d.OutRelPath, slugMap, cfg.RepoBlobBase)

		toc := extractTOC(rendered)
		curOutDir := path.Dir("docs/" + d.OutRelPath)

		var prevLink, nextLink *pagerLink
		if i > 0 {
			prevDoc := allDocs[i-1]
			prevLink = &pagerLink{
				Title: prevDoc.Title,
				Href:  relSiteURL(curOutDir, "docs/"+prevDoc.OutRelPath),
			}
		}
		if i+1 < len(allDocs) {
			nextDoc := allDocs[i+1]
			nextLink = &pagerLink{
				Title: nextDoc.Title,
				Href:  relSiteURL(curOutDir, "docs/"+nextDoc.OutRelPath),
			}
		}

		var out bytes.Buffer
		err = tmpl.Execute(&out, pageData{
			Title:        d.Title,
			ActiveSlug:   d.Slug,
			RootPrefix:   rootPrefixForOutRel(d.OutRelPath),
			Docs:         docsList,
			ADRDocs:      adrDocs,
			DocsCountStr: formatSectionCount(len(docsList)),
			ADRCountStr:  formatADRCount(len(adrDocs)),
			Body:         template.HTML(rendered),
			TOC:          toc,
			Prev:         prevLink,
			Next:         nextLink,
			IsADR:        d.Group == "adr",
			Meta:         meta,
		})
		if err != nil {
			return generateStats{}, fmt.Errorf("execute doc template %s: %w", d.Slug, err)
		}

		dst := filepath.Join(cfg.OutDir, "docs", filepath.FromSlash(d.OutRelPath))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return generateStats{}, err
		}
		if err := os.WriteFile(dst, out.Bytes(), 0o644); err != nil {
			return generateStats{}, err
		}

		headings := make([]searchHeading, 0, len(toc))
		for _, item := range toc {
			headings = append(headings, searchHeading{ID: item.ID, Text: item.Text})
		}
		searchEntries = append(searchEntries, searchEntry{
			Title:    d.Title,
			Slug:     d.Slug,
			Group:    d.Group,
			URL:      "docs/" + d.OutRelPath,
			Desc:     d.Desc,
			Headings: headings,
			Excerpt:  buildPlainExcerpt(rendered, 1200),
		})
	}

	// Render index.html with local links to ./docs/<outRelPath>
	var idx bytes.Buffer
	if err := indexTmpl.Execute(&idx, pageData{
		Title:        "CTX (sdd-harness) -- установка и документация",
		ActiveSlug:   "home",
		RootPrefix:   "./",
		Docs:         docsList,
		ADRDocs:      adrDocs,
		DocsCountStr: formatSectionCount(len(docsList)),
		ADRCountStr:  formatADRCount(len(adrDocs)),
	}); err != nil {
		return generateStats{}, err
	}
	if err := os.WriteFile(filepath.Join(cfg.OutDir, "index.html"), idx.Bytes(), 0o644); err != nil {
		return generateStats{}, err
	}

	// Write search-index.json
	searchJSON, err := json.Marshal(searchEntries)
	if err != nil {
		return generateStats{}, fmt.Errorf("marshal search index: %w", err)
	}
	if err := os.WriteFile(filepath.Join(cfg.OutDir, "search-index.json"), searchJSON, 0o644); err != nil {
		return generateStats{}, err
	}

	// Copy installer scripts
	for _, f := range []string{"scripts/install.sh", "scripts/install.ps1"} {
		src := filepath.Join(cfg.RootDir, filepath.FromSlash(f))
		b, err := os.ReadFile(src)
		if err != nil {
			return generateStats{}, err
		}
		if err := os.WriteFile(filepath.Join(cfg.OutDir, filepath.Base(f)), b, 0o644); err != nil {
			return generateStats{}, err
		}
	}

	// Copy docs/assets
	assetsSrc := filepath.Join(cfg.RootDir, "docs", "assets")
	if entries, err := os.ReadDir(assetsSrc); err == nil {
		assetsOut := filepath.Join(cfg.OutDir, "docs", "assets")
		if err := os.MkdirAll(assetsOut, 0o755); err != nil {
			return generateStats{}, err
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			b, err := os.ReadFile(filepath.Join(assetsSrc, e.Name()))
			if err != nil {
				return generateStats{}, err
			}
			if err := os.WriteFile(filepath.Join(assetsOut, e.Name()), b, 0o644); err != nil {
				return generateStats{}, err
			}
		}
	}

	if err := os.WriteFile(filepath.Join(cfg.OutDir, ".nojekyll"), nil, 0o644); err != nil {
		return generateStats{}, err
	}

	return generateStats{
		DocCount: len(docsList),
		ADRCount: len(adrDocs),
	}, nil
}

const themeBootScript = `<script>
  (function() {
    try {
      var saved = localStorage.getItem('ctx-docs-theme');
      if (saved === 'light' || saved === 'dark') {
        document.documentElement.dataset.theme = saved;
      } else {
        delete document.documentElement.dataset.theme;
      }
    } catch (_) {}
  })();
</script>`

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
      --note: #60a5fa;
      --note-bg: rgba(96, 165, 250, 0.10);
      --tip: #4ade80;
      --tip-bg: rgba(74, 222, 128, 0.10);
      --important: #c084fc;
      --important-bg: rgba(192, 132, 252, 0.10);
      --warning: #fbbf24;
      --warning-bg: rgba(251, 191, 36, 0.10);
      --caution: #f87171;
      --caution-bg: rgba(248, 113, 113, 0.10);
    }
    @media (prefers-color-scheme: light) {
      :root:not([data-theme="dark"]) {
        --bg: #faf8f5;
        --card: #ffffff;
        --surface: #f2ede6;
        --border: #e4ddd3;
        --text: #3b3630;
        --text-strong: #1c1917;
        --muted: #70685f;
        --accent: #c25934;
        --accent-soft: rgba(194, 89, 52, 0.10);
        --note: #2563eb;
        --note-bg: rgba(37, 99, 235, 0.08);
        --tip: #15803d;
        --tip-bg: rgba(21, 128, 61, 0.08);
        --important: #7e22ce;
        --important-bg: rgba(126, 34, 206, 0.08);
        --warning: #b45309;
        --warning-bg: rgba(180, 83, 9, 0.09);
        --caution: #dc2626;
        --caution-bg: rgba(220, 38, 38, 0.08);
      }
    }
    :root[data-theme="light"] {
      color-scheme: light;
      --bg: #faf8f5;
      --card: #ffffff;
      --surface: #f2ede6;
      --border: #e4ddd3;
      --text: #3b3630;
      --text-strong: #1c1917;
      --muted: #70685f;
      --accent: #c25934;
      --accent-soft: rgba(194, 89, 52, 0.10);
      --note: #2563eb;
      --note-bg: rgba(37, 99, 235, 0.08);
      --tip: #15803d;
      --tip-bg: rgba(21, 128, 61, 0.08);
      --important: #7e22ce;
      --important-bg: rgba(126, 34, 206, 0.08);
      --warning: #b45309;
      --warning-bg: rgba(180, 83, 9, 0.09);
      --caution: #dc2626;
      --caution-bg: rgba(220, 38, 38, 0.08);
    }
    :root[data-theme="dark"] {
      color-scheme: dark;
    }
    * { box-sizing: border-box; }
    html { scroll-behavior: smooth; }
    body {
      margin: 0;
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
      background: var(--bg);
      color: var(--text);
      line-height: 1.6;
    }
    a { color: var(--accent); text-decoration: none; }
    a:hover { text-decoration: underline; }
    .mobile-bar {
      display: none;
      position: sticky;
      top: 0;
      z-index: 40;
      align-items: center;
      justify-content: space-between;
      gap: 10px;
      height: 52px;
      padding: 0 14px;
      background: var(--card);
      border-bottom: 1px solid var(--border);
    }
    .mobile-bar-left { display: flex; align-items: center; gap: 10px; }
    .mobile-brand { font-weight: 700; font-size: 15px; color: var(--text-strong); text-decoration: none; }
    .icon-btn {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      gap: 6px;
      height: 34px;
      min-width: 34px;
      padding: 0 9px;
      border-radius: 8px;
      border: 1px solid var(--border);
      background: var(--surface);
      color: var(--text);
      font-size: 12.5px;
      cursor: pointer;
    }
    .icon-btn:hover { border-color: var(--muted); color: var(--text-strong); }
    .icon-btn svg { width: 16px; height: 16px; }
    #sidebar-backdrop {
      display: none;
      position: fixed;
      inset: 0;
      z-index: 45;
      background: rgba(15, 13, 12, 0.58);
      backdrop-filter: blur(2px);
    }
    #sidebar-backdrop.open { display: block; }
    .layout {
      display: grid;
      grid-template-columns: 262px minmax(0, 1fr);
      min-height: 100vh;
    }
    .layout.has-toc {
      grid-template-columns: 262px minmax(0, 1fr) 232px;
    }
    aside.site-sidebar {
      position: sticky;
      top: 0;
      height: 100vh;
      display: flex;
      flex-direction: column;
      padding: 18px 14px 14px;
      border-right: 1px solid var(--border);
      background: var(--card);
    }
    aside.site-sidebar nav {
      flex: 1;
      overflow-y: auto;
      padding-right: 2px;
    }
    .brand {
      display: flex;
      align-items: center;
      justify-content: space-between;
      padding: 0 10px 12px;
      margin-bottom: 10px;
      border-bottom: 1px solid var(--border);
      font-weight: 700;
      font-size: 15px;
      color: var(--text-strong);
      text-decoration: none;
    }
    .brand:hover { text-decoration: none; }
    .brand span { font-size: 11px; padding: 2px 7px; border-radius: 999px; background: var(--accent-soft); color: var(--accent); font-weight: 600; }
    .search-trigger {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 8px;
      width: 100%;
      height: 34px;
      padding: 0 10px;
      margin-bottom: 12px;
      border-radius: 8px;
      border: 1px solid var(--border);
      background: var(--surface);
      color: var(--muted);
      font-size: 12.5px;
      cursor: pointer;
    }
    .search-trigger:hover { border-color: var(--muted); color: var(--text-strong); }
    .search-trigger-left { display: inline-flex; align-items: center; gap: 7px; }
    .search-trigger svg { width: 14px; height: 14px; }
    .kbd {
      font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
      font-size: 10.5px;
      padding: 1px 5px;
      border-radius: 5px;
      border: 1px solid var(--border);
      background: var(--card);
      color: var(--muted);
    }
    .nav-group-label {
      font-size: 11px;
      font-weight: 600;
      text-transform: uppercase;
      letter-spacing: 0.04em;
      color: var(--muted);
      padding: 6px 10px 4px;
    }
    aside.site-sidebar nav a {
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
    aside.site-sidebar nav a.active .nav-ico { opacity: 1; }
    aside.site-sidebar nav a:hover { background: var(--surface); color: var(--text); text-decoration: none; }
    aside.site-sidebar nav a.active { background: var(--accent-soft); color: var(--accent); font-weight: 600; }
    .nav-sep { height: 1px; background: var(--border); margin: 10px 10px; }
    .sidebar-foot {
      margin-top: 10px;
      padding-top: 10px;
      border-top: 1px solid var(--border);
    }
    .theme-switch {
      display: grid;
      grid-template-columns: repeat(3, 1fr);
      gap: 3px;
      padding: 3px;
      border-radius: 8px;
      border: 1px solid var(--border);
      background: var(--surface);
    }
    .theme-btn {
      border: none;
      background: transparent;
      color: var(--muted);
      font-size: 11.5px;
      font-weight: 500;
      padding: 4px 6px;
      border-radius: 6px;
      cursor: pointer;
    }
    .theme-btn:hover { color: var(--text-strong); }
    .theme-btn.active {
      background: var(--card);
      color: var(--text-strong);
      box-shadow: 0 1px 2px rgba(0,0,0,0.14);
    }
    main {
      max-width: 860px;
      width: 100%;
      min-width: 0;
      margin: 0 auto;
      padding: 34px 28px 64px;
    }
    .toc-aside {
      position: sticky;
      top: 0;
      height: 100vh;
      overflow-y: auto;
      padding: 34px 16px 28px 12px;
      border-left: 1px solid var(--border);
      font-size: 12.5px;
    }
    .toc-title {
      font-size: 11px;
      font-weight: 600;
      text-transform: uppercase;
      letter-spacing: 0.04em;
      color: var(--muted);
      margin-bottom: 10px;
    }
    .toc-list {
      display: flex;
      flex-direction: column;
      gap: 3px;
    }
    .toc-link {
      display: block;
      padding: 3px 6px;
      border-radius: 6px;
      color: var(--muted);
      line-height: 1.35;
      text-decoration: none;
    }
    .toc-link.toc-l3 { padding-left: 16px; font-size: 12px; }
    .toc-link:hover { color: var(--text-strong); background: var(--surface); text-decoration: none; }
    .toc-link.active { color: var(--accent); font-weight: 600; background: var(--accent-soft); }
    @media (max-width: 1180px) {
      .layout.has-toc { grid-template-columns: 262px minmax(0, 1fr); }
      .toc-aside { display: none; }
    }
    @media (max-width: 860px) {
      .mobile-bar { display: flex; }
      .layout, .layout.has-toc { grid-template-columns: 1fr; }
      aside.site-sidebar {
        position: fixed;
        top: 0;
        left: 0;
        bottom: 0;
        width: 280px;
        max-width: 86vw;
        z-index: 50;
        transform: translateX(-100%);
        transition: transform 0.18s ease;
        box-shadow: 0 10px 30px rgba(0, 0, 0, 0.35);
      }
      aside.site-sidebar.open { transform: translateX(0); }
      main { padding: 22px 16px 48px; }
    }
    .card {
      background: var(--card);
      border: 1px solid var(--border);
      border-radius: 12px;
      padding: 20px;
      margin-bottom: 16px;
    }
    .card h2 { margin: 0 0 10px; font-size: 15px; }
    .adr-meta {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 8px;
      margin-bottom: 18px;
      padding: 10px 12px;
      border-radius: 10px;
      border: 1px solid var(--border);
      background: var(--card);
    }
    .adr-badge {
      display: inline-flex;
      align-items: center;
      gap: 5px;
      font-size: 11.5px;
      font-weight: 600;
      padding: 2px 9px;
      border-radius: 999px;
      background: var(--surface);
      border: 1px solid var(--border);
      color: var(--text-strong);
    }
    .adr-badge-status { background: var(--tip-bg); border-color: var(--tip); color: var(--tip); }
    .adr-badge-scope { background: var(--accent-soft); border-color: var(--accent); color: var(--accent); }
    .prose h1 { font-size: 26px; margin: 0 0 16px; letter-spacing: -0.02em; color: var(--text-strong); }
    .prose h2 { font-size: 19px; margin: 28px 0 12px; padding-bottom: 6px; border-bottom: 1px solid var(--border); color: var(--text-strong); scroll-margin-top: 66px; }
    .prose h3 { font-size: 15.5px; margin: 20px 0 8px; color: var(--text-strong); scroll-margin-top: 66px; }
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
    .code-wrap { position: relative; margin: 12px 0; }
    .prose .code-wrap pre, .code-wrap pre { margin: 0; padding-right: 92px; }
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
    .copy-btn, .code-copy-btn {
      position: absolute;
      top: 8px;
      right: 8px;
      height: 26px;
      padding: 0 9px;
      border-radius: 6px;
      border: 1px solid var(--border);
      background: var(--card);
      color: var(--muted);
      font-size: 11.5px;
      cursor: pointer;
    }
    .copy-btn:hover, .code-copy-btn:hover { color: var(--text-strong); border-color: var(--muted); }
    .table-wrap {
      width: 100%;
      overflow-x: auto;
      -webkit-overflow-scrolling: touch;
      margin: 14px 0;
    }
    .prose table {
      width: 100%;
      border-collapse: collapse;
      margin: 0;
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
    .callout {
      margin: 16px 0;
      padding: 12px 14px;
      border-radius: 10px;
      border: 1px solid var(--border);
      border-left-width: 4px;
      background: var(--surface);
    }
    .callout-title {
      display: flex;
      align-items: center;
      gap: 7px;
      font-size: 13px;
      font-weight: 700;
      margin-bottom: 6px;
    }
    .callout-ico { width: 15px; height: 15px; flex-shrink: 0; }
    .callout-body > :first-child { margin-top: 0; }
    .callout-body > :last-child { margin-bottom: 0; }
    .callout-note { border-left-color: var(--note); background: var(--note-bg); }
    .callout-note .callout-title { color: var(--note); }
    .callout-tip { border-left-color: var(--tip); background: var(--tip-bg); }
    .callout-tip .callout-title { color: var(--tip); }
    .callout-important { border-left-color: var(--important); background: var(--important-bg); }
    .callout-important .callout-title { color: var(--important); }
    .callout-warning { border-left-color: var(--warning); background: var(--warning-bg); }
    .callout-warning .callout-title { color: var(--warning); }
    .callout-caution { border-left-color: var(--caution); background: var(--caution-bg); }
    .callout-caution .callout-title { color: var(--caution); }
    .prose img {
      max-width: 100%;
      height: auto;
      border-radius: 10px;
      border: 1px solid var(--border);
      margin: 14px 0;
      display: block;
    }
    .doc-pager {
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 12px;
      margin-top: 38px;
      padding-top: 20px;
      border-top: 1px solid var(--border);
    }
    @media (max-width: 600px) {
      .doc-pager { grid-template-columns: 1fr; }
    }
    .pager-link {
      display: flex;
      flex-direction: column;
      gap: 3px;
      padding: 12px 14px;
      border-radius: 10px;
      border: 1px solid var(--border);
      background: var(--card);
      color: var(--text);
      text-decoration: none;
    }
    .pager-link:hover { border-color: var(--accent); background: var(--surface); text-decoration: none; }
    .pager-next { text-align: right; grid-column: 2; }
    @media (max-width: 600px) { .pager-next { grid-column: 1; text-align: left; } }
    .pager-label { font-size: 11.5px; color: var(--muted); }
    .pager-title { font-size: 13.5px; font-weight: 600; color: var(--text-strong); }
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
      background: var(--accent-soft);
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
    #search-modal {
      display: none;
      position: fixed;
      inset: 0;
      z-index: 90;
      background: rgba(15, 13, 12, 0.72);
      backdrop-filter: blur(4px);
      padding: 64px 16px 24px;
      align-items: flex-start;
      justify-content: center;
    }
    #search-modal.open { display: flex; }
    .search-dialog {
      width: 100%;
      max-width: 620px;
      background: var(--card);
      border: 1px solid var(--border);
      border-radius: 12px;
      overflow: hidden;
      box-shadow: 0 20px 50px rgba(0, 0, 0, 0.45);
    }
    .search-input-row {
      display: flex;
      align-items: center;
      gap: 10px;
      padding: 12px 14px;
      border-bottom: 1px solid var(--border);
    }
    .search-input-row svg { width: 16px; height: 16px; color: var(--muted); flex-shrink: 0; }
    #search-input {
      flex: 1;
      border: none;
      outline: none;
      background: transparent;
      color: var(--text-strong);
      font-size: 14.5px;
    }
    #search-results {
      max-height: 420px;
      overflow-y: auto;
      padding: 8px;
    }
    .search-item {
      display: block;
      padding: 9px 11px;
      border-radius: 8px;
      color: var(--text);
      text-decoration: none;
    }
    .search-item:hover { background: var(--surface); text-decoration: none; }
    .search-item-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
    .search-item-title { font-size: 13.5px; font-weight: 600; color: var(--text-strong); }
    .search-item-group { font-size: 10.5px; padding: 1px 6px; border-radius: 999px; background: var(--surface); border: 1px solid var(--border); color: var(--muted); }
    .search-item-snippet { font-size: 12px; color: var(--muted); margin-top: 3px; line-height: 1.4; }
    .search-empty { padding: 18px 12px; text-align: center; font-size: 13px; color: var(--muted); }
`

const mobileBarHTML = `
  <header class="mobile-bar">
    <div class="mobile-bar-left">
      <button type="button" class="icon-btn" id="mobile-nav-toggle" aria-expanded="false" aria-controls="site-sidebar" aria-label="Открыть меню">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><line x1="3" y1="6" x2="21" y2="6"/><line x1="3" y1="12" x2="21" y2="12"/><line x1="3" y1="18" x2="21" y2="18"/></svg>
      </button>
      <a class="mobile-brand" href="{{.RootPrefix}}index.html">CTX</a>
    </div>
    <button type="button" class="icon-btn" data-open-search aria-label="Поиск по документации">
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="8"/><line x1="21" y1="21" x2="16.65" y2="16.65"/></svg>
      <span>Поиск</span>
    </button>
  </header>
  <div id="sidebar-backdrop" aria-hidden="true"></div>
`

const sidebarHTML = `
    <aside class="site-sidebar" id="site-sidebar" aria-label="Навигация по документации">
      <a class="brand" href="{{.RootPrefix}}index.html">CTX <span>v0.4.0</span></a>
      <button type="button" class="search-trigger" data-open-search>
        <span class="search-trigger-left">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="8"/><line x1="21" y1="21" x2="16.65" y2="16.65"/></svg>
          <span>Поиск...</span>
        </span>
        <span class="kbd">Cmd+K</span>
      </button>
      <nav>
        <a href="{{.RootPrefix}}index.html"{{if eq .ActiveSlug "home"}} class="active"{{end}}><svg class="nav-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round"><path d="M12 2L2 7l10 5 10-5-10-5z"/><path d="M2 17l10 5 10-5"/><path d="M2 12l10 5 10-5"/></svg><span>Обзор и установка</span></a>
        <div class="nav-sep"></div>
        <div class="nav-group-label">Документация</div>
        {{range .Docs}}
        <a href="{{$.RootPrefix}}docs/{{.OutRelPath}}"{{if eq $.ActiveSlug .Slug}} class="active"{{end}}><svg class="nav-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round">{{.Icon}}</svg><span>{{.Title}}</span></a>
        {{end}}
        {{if .ADRDocs}}
        <div class="nav-sep"></div>
        <div class="nav-group-label" data-nav-group="adr">Решения (ADR)</div>
        {{range .ADRDocs}}
        <a href="{{$.RootPrefix}}docs/{{.OutRelPath}}"{{if eq $.ActiveSlug .Slug}} class="active"{{end}}><svg class="nav-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round">{{.Icon}}</svg><span>{{.Title}}</span></a>
        {{end}}
        {{end}}
        <div class="nav-sep"></div>
        <a href="https://github.com/semyenov/sdd-harness"><svg class="nav-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round"><path d="M15 22v-4a4.8 4.8 0 0 0-1-3.5c3 0 6-2 6-5.5.08-1.25-.27-2.48-1-3.5.28-1.15.28-2.35 0-3.5 0 0-1 0-3 1.5-2.64-.5-5.36-.5-8 0C6 2 5 2 5 2c-.3 1.15-.3 2.35 0 3.5A5.403 5.403 0 0 0 4 9c0 3.5 3 5.5 6 5.5-.39.49-.68 1.05-.85 1.65-.17.6-.22 1.23-.15 1.85v4"/><path d="M9 18c-4.51 2-5-2-7-2"/></svg><span>GitHub Repo</span></a>
        <a href="https://github.com/semyenov/sdd-harness/releases"><svg class="nav-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round"><path d="M20.59 13.41l-7.17 7.17a2 2 0 0 1-2.83 0L2 12V2h10l8.59 8.59a2 2 0 0 1 0 2.82z"/><line x1="7" y1="7" x2="7.01" y2="7"/></svg><span>Releases</span></a>
      </nav>
      <div class="sidebar-foot">
        <div class="theme-switch" role="group" aria-label="Переключатель темы">
          <button type="button" class="theme-btn" data-theme-choice="light">Light</button>
          <button type="button" class="theme-btn" data-theme-choice="dark">Dark</button>
          <button type="button" class="theme-btn" data-theme-choice="system">System</button>
        </div>
      </div>
    </aside>
`

const searchModalHTML = `
  <div id="search-modal" role="dialog" aria-modal="true" aria-label="Поиск по документации">
    <div class="search-dialog">
      <div class="search-input-row">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="8"/><line x1="21" y1="21" x2="16.65" y2="16.65"/></svg>
        <input id="search-input" type="search" placeholder="Поиск по разделам, ADR и заголовкам..." autocomplete="off" spellcheck="false">
        <span class="kbd">Esc</span>
      </div>
      <div id="search-results"></div>
    </div>
  </div>
`

const sharedScript = `
  <script>
    (function() {
      const rootPrefix = document.body.dataset.rootPrefix || './';

      // --- Theme switcher (Light / Dark / System) ---
      const THEME_KEY = 'ctx-docs-theme';
      function getSavedTheme() {
        try {
          const v = localStorage.getItem(THEME_KEY);
          return (v === 'light' || v === 'dark' || v === 'system') ? v : 'system';
        } catch (_) {
          return 'system';
        }
      }
      function applyTheme(choice) {
        if (choice === 'light' || choice === 'dark') {
          document.documentElement.dataset.theme = choice;
        } else {
          delete document.documentElement.dataset.theme;
        }
        try { localStorage.setItem(THEME_KEY, choice); } catch (_) {}
        document.querySelectorAll('[data-theme-choice]').forEach((btn) => {
          btn.classList.toggle('active', btn.dataset.themeChoice === choice);
        });
        window.dispatchEvent(new CustomEvent('ctx-theme-change', { detail: { theme: choice } }));
      }
      applyTheme(getSavedTheme());
      document.querySelectorAll('[data-theme-choice]').forEach((btn) => {
        btn.addEventListener('click', () => applyTheme(btn.dataset.themeChoice));
      });

      // --- Mobile collapsible sidebar ---
      const toggleBtn = document.getElementById('mobile-nav-toggle');
      const sidebar = document.getElementById('site-sidebar');
      const backdrop = document.getElementById('sidebar-backdrop');
      function setMobileNav(open) {
        if (!sidebar || !toggleBtn || !backdrop) return;
        sidebar.classList.toggle('open', open);
        backdrop.classList.toggle('open', open);
        toggleBtn.setAttribute('aria-expanded', open ? 'true' : 'false');
      }
      if (toggleBtn) {
        toggleBtn.addEventListener('click', () => {
          setMobileNav(!sidebar.classList.contains('open'));
        });
      }
      if (backdrop) {
        backdrop.addEventListener('click', () => setMobileNav(false));
      }
      if (sidebar) {
        sidebar.querySelectorAll('nav a').forEach((a) => {
          a.addEventListener('click', () => setMobileNav(false));
        });
      }

      // --- Copy buttons on all <pre><code> blocks (excluding Mermaid) ---
      document.querySelectorAll('main.prose pre > code').forEach((code) => {
        if (code.classList.contains('language-mermaid')) return;
        const pre = code.parentElement;
        if (!pre || pre.parentElement.classList.contains('code-wrap')) return;
        const wrap = document.createElement('div');
        wrap.className = 'code-wrap';
        pre.parentNode.insertBefore(wrap, pre);
        wrap.appendChild(pre);
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'code-copy-btn';
        btn.textContent = 'Копировать';
        btn.addEventListener('click', async () => {
          try {
            await navigator.clipboard.writeText(code.textContent || '');
            btn.textContent = 'Скопировано';
            setTimeout(() => { btn.textContent = 'Копировать'; }, 1500);
          } catch (_) {}
        });
        wrap.appendChild(btn);
      });

      // --- Client-side Cmd+K / '/' search over search-index.json (XSS-safe) ---
      const modal = document.getElementById('search-modal');
      const input = document.getElementById('search-input');
      const resultsEl = document.getElementById('search-results');
      let indexCache = null;

      function escapeHTML(str) {
        return String(str || '')
          .replace(/&/g, '&amp;')
          .replace(/</g, '&lt;')
          .replace(/>/g, '&gt;')
          .replace(/"/g, '&quot;')
          .replace(/'/g, '&#39;');
      }

      async function loadIndex() {
        if (indexCache) return indexCache;
        try {
          const resp = await fetch(rootPrefix + 'search-index.json');
          if (!resp.ok) return [];
          const data = await resp.json();
          indexCache = Array.isArray(data) ? data : [];
          return indexCache;
        } catch (_) {
          return [];
        }
      }

      function renderSearchResults(items, query) {
        if (!resultsEl) return;
        resultsEl.textContent = '';
        if (!items || items.length === 0) {
          const empty = document.createElement('div');
          empty.className = 'search-empty';
          empty.textContent = query ? ('Ничего не найдено по запросу "' + query + '"') : 'Начните вводить запрос для поиска по документации';
          resultsEl.appendChild(empty);
          return;
        }
        items.slice(0, 14).forEach((item) => {
          const a = document.createElement('a');
          a.className = 'search-item';
          a.href = rootPrefix + item.url;

          const head = document.createElement('div');
          head.className = 'search-item-head';

          const title = document.createElement('span');
          title.className = 'search-item-title';
          title.textContent = item.title || '';

          const grp = document.createElement('span');
          grp.className = 'search-item-group';
          grp.textContent = item.group === 'adr' ? 'ADR' : 'Docs';

          head.appendChild(title);
          head.appendChild(grp);
          a.appendChild(head);

          const snippetText = item.matchSnippet || item.desc || (item.excerpt || '').slice(0, 120);
          if (snippetText) {
            const snip = document.createElement('div');
            snip.className = 'search-item-snippet';
            snip.textContent = snippetText;
            a.appendChild(snip);
          }

          a.addEventListener('click', closeSearch);
          resultsEl.appendChild(a);
        });
      }

      async function runSearch() {
        const docs = await loadIndex();
        const q = (input.value || '').trim().toLowerCase();
        if (!q) {
          renderSearchResults(docs.slice(0, 8), '');
          return;
        }
        const matched = [];
        for (const doc of docs) {
          const title = (doc.title || '').toLowerCase();
          const desc = (doc.desc || '').toLowerCase();
          const excerpt = (doc.excerpt || '').toLowerCase();
          let score = 0;
          let snippet = doc.desc || '';
          if (title.includes(q)) score += 10;
          if (desc.includes(q)) score += 5;
          if (Array.isArray(doc.headings)) {
            for (const h of doc.headings) {
              if ((h.text || '').toLowerCase().includes(q)) {
                score += 6;
                snippet = 'Раздел: ' + h.text;
                break;
              }
            }
          }
          const idx = excerpt.indexOf(q);
          if (idx >= 0) {
            score += 2;
            const start = Math.max(0, idx - 40);
            const end = Math.min((doc.excerpt || '').length, idx + q.length + 80);
            snippet = (start > 0 ? '...' : '') + (doc.excerpt || '').slice(start, end) + (end < (doc.excerpt || '').length ? '...' : '');
          }
          if (score > 0) {
            matched.push({ ...doc, score, matchSnippet: snippet });
          }
        }
        matched.sort((a, b) => b.score - a.score);
        renderSearchResults(matched, (input.value || '').trim());
      }

      function openSearch() {
        if (!modal || !input) return;
        setMobileNav(false);
        modal.classList.add('open');
        input.focus();
        input.select();
        runSearch();
      }
      function closeSearch() {
        if (!modal) return;
        modal.classList.remove('open');
      }

      document.querySelectorAll('[data-open-search]').forEach((btn) => {
        btn.addEventListener('click', openSearch);
      });
      if (input) {
        input.addEventListener('input', runSearch);
      }
      if (modal) {
        modal.addEventListener('click', (e) => { if (e.target === modal) closeSearch(); });
      }
      document.addEventListener('keydown', (e) => {
        if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
          e.preventDefault();
          openSearch();
          return;
        }
        if (e.key === '/' && !e.metaKey && !e.ctrlKey && !e.altKey) {
          const tag = (e.target && e.target.tagName) ? e.target.tagName.toLowerCase() : '';
          if (tag !== 'input' && tag !== 'textarea' && !(e.target && e.target.isContentEditable)) {
            e.preventDefault();
            openSearch();
            return;
          }
        }
        if (e.key === 'Escape') {
          closeSearch();
          setMobileNav(false);
        }
      });

      // Keep escapeHTML reference reachable for defensive checks
      window.__ctxEscapeHTML = escapeHTML;
    })();
  </script>
`

const docPageTmpl = `<!doctype html>
<html lang="ru">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{.Title}} -- CTX</title>
  ` + themeBootScript + `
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
    .mm-hint { font-size: 12px; color: var(--muted); }
    .mm-actions { display: flex; align-items: center; gap: 6px; }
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
<body data-root-prefix="{{.RootPrefix}}">` + mobileBarHTML + `
  <div class="layout{{if .TOC}} has-toc{{end}}">` + sidebarHTML + `
    <main class="prose">
      {{if and .IsADR (or .Meta.Status .Meta.Scope .Meta.AffectsC4)}}
      <div class="adr-meta" data-adr-badges>
        {{if .Meta.Status}}<span class="adr-badge adr-badge-status">status: {{.Meta.Status}}</span>{{end}}
        {{if .Meta.Scope}}<span class="adr-badge adr-badge-scope">scope: {{.Meta.Scope}}</span>{{end}}
        {{range .Meta.AffectsC4}}<span class="adr-badge">c4: {{.}}</span>{{end}}
      </div>
      {{end}}
      {{.Body}}
      {{if or .Prev .Next}}
      <nav class="doc-pager" aria-label="Навигация по разделам">
        {{if .Prev}}
        <a class="pager-link pager-prev" href="{{.Prev.Href}}">
          <span class="pager-label">&larr; Предыдущий раздел</span>
          <span class="pager-title">{{.Prev.Title}}</span>
        </a>
        {{end}}
        {{if .Next}}
        <a class="pager-link pager-next" href="{{.Next.Href}}">
          <span class="pager-label">Следующий раздел &rarr;</span>
          <span class="pager-title">{{.Next.Title}}</span>
        </a>
        {{end}}
      </nav>
      {{end}}
    </main>
    {{if .TOC}}
    <aside class="toc-aside" aria-label="На этой странице">
      <div class="toc-title">На этой странице</div>
      <div class="toc-list">
        {{range .TOC}}
        <a class="toc-link toc-l{{.Level}}" href="#{{.ID}}">{{.Text}}</a>
        {{end}}
      </div>
    </aside>
    {{end}}
  </div>` + searchModalHTML + `
  <div id="mermaid-modal" role="dialog" aria-modal="true" aria-label="Просмотр схемы">
    <div class="mm-bar">
      <span class="mm-hint">Перетаскивайте мышкой | Колесо -- масштаб | Esc -- закрыть</span>
      <div class="mm-actions">
        <button type="button" id="mm-out" title="Уменьшить"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="8"/><line x1="21" y1="21" x2="16.65" y2="16.65"/><line x1="8" y1="11" x2="14" y2="11"/></svg></button>
        <span class="mm-pct" id="mm-pct">100%</span>
        <button type="button" id="mm-in" title="Увеличить"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="8"/><line x1="21" y1="21" x2="16.65" y2="16.65"/><line x1="11" y1="8" x2="11" y2="14"/><line x1="8" y1="11" x2="14" y2="11"/></svg></button>
        <button type="button" id="mm-reset" title="Вписать в экран"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><polyline points="15 3 21 3 21 9"/><polyline points="9 21 3 21 3 15"/><line x1="21" y1="3" x2="14" y2="10"/><line x1="3" y1="21" x2="10" y2="14"/></svg><span>Вписать</span></button>
        <button type="button" id="mm-close" title="Закрыть"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/></svg></button>
      </div>
    </div>
    <div class="mm-stage" id="mm-stage"></div>
  </div>` + sharedScript + `
  <script type="module">
    const blocks = document.querySelectorAll('pre > code.language-mermaid');
    if (blocks.length > 0) {
      const { default: mermaid } = await import('https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.esm.min.mjs');

      function resolveDarkMode() {
        const explicit = document.documentElement.dataset.theme;
        if (explicit === 'dark') return true;
        if (explicit === 'light') return false;
        return window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches;
      }

      blocks.forEach((code) => {
        const div = document.createElement('div');
        div.className = 'mermaid';
        const src = code.textContent || '';
        div.setAttribute('data-mermaid-src', src);
        div.textContent = src;
        code.parentElement.replaceWith(div);
      });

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

      async function renderMermaidDiagrams() {
        const isDark = resolveDarkMode();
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
        document.querySelectorAll('.mermaid[data-mermaid-src]').forEach((el) => {
          el.removeAttribute('data-processed');
          el.textContent = el.getAttribute('data-mermaid-src') || '';
        });
        await mermaid.run({ querySelector: '.mermaid' });
      }

      await renderMermaidDiagrams();
      window.addEventListener('ctx-theme-change', () => { renderMermaidDiagrams(); });
      if (window.matchMedia) {
        window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
          if (!document.documentElement.dataset.theme) renderMermaidDiagrams();
        });
      }

      document.querySelectorAll('.mermaid').forEach((el) => {
        el.addEventListener('click', () => {
          const svg = el.querySelector('svg');
          if (!svg) return;
          stage.textContent = '';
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
  ` + themeBootScript + `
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
    .step-label { font-size: 12px; font-weight: 600; color: var(--muted); margin: 14px 0 6px; }
  </style>
</head>
<body data-root-prefix="{{.RootPrefix}}">` + mobileBarHTML + `
  <div class="layout">` + sidebarHTML + `
    <main>
      <div class="hero">
        <div class="hero-pills">
          <span class="hero-pill">v0.4.0</span>
          <span class="hero-pill">1 клиентский + 1 серверный бинарник</span>
          <span class="hero-pill">Pure Go | Zero Node.js / Python</span>
          <span class="hero-pill">agy | Codex | pi-go</span>
        </div>
        <h1>CTX -- Spec-Driven Control Plane</h1>
        <p>Вся платформа -- это <strong>один бинарник <code>ctx</code></strong> на ноутбуке разработчика (CLI, демон, хуки, TUI и навык) и <strong>один бинарник <code>ctx-serve</code></strong> на сервере команды (Web UI, API, MCP и раздача обновлений). Без Node.js, Python, Docker и боли с зависимостями на рабочих машинах.</p>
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
ctx init --arch
ctx agent discover --dir .</code></pre>
          <button type="button" class="copy-btn" data-copy="cmd-setup">Копировать</button>
        </div>
      </section>

      <section class="docs-section">
        <div class="docs-section-head">
          <h2>Документация</h2>
          <span>{{.DocsCountStr}}</span>
        </div>
        <div class="docs-grid">
          {{range .Docs}}
          <a class="doc-link" href="./docs/{{.OutRelPath}}">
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

      {{if .ADRDocs}}
      <section class="docs-section" data-home-group="adr">
        <div class="docs-section-head">
          <h2>Архитектурные решения (ADR)</h2>
          <span>{{.ADRCountStr}}</span>
        </div>
        <div class="docs-grid">
          {{range .ADRDocs}}
          <a class="doc-link" href="./docs/{{.OutRelPath}}">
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
      {{end}}
    </main>
  </div>` + searchModalHTML + sharedScript + `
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
