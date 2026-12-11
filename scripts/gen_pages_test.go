//go:build pagesgen

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func createMinimalFixtureRepo(t *testing.T, withADRs bool) string {
	t.Helper()
	root := t.TempDir()

	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}

	write("scripts/install.sh", "#!/bin/sh\necho install\n")
	write("scripts/install.ps1", "Write-Host 'install'\n")
	write("docs/assets/sample.png", "pngdata")
	write("openspec/architecture.yaml", "schema_version: v1\n")

	for _, d := range docsList {
		body := "# " + d.Title + "\n\n## Раздел один\n\nТекст раздела.\n\n### Подраздел\n\n| Колонка | Значение |\n| --- | --- |\n| A | 1 |\n\n```bash\necho hello\n```\n"
		if d.Slug == "architecture" {
			body += "\nСм. [ADR-0001](./adr/ADR-0001-service-layer-and-narrow-store-ports.md) и [C4](../openspec/architecture.yaml).\n\n```mermaid\nflowchart LR\n  A --> B\n```\n"
		}
		write(d.Src, body)
	}

	if withADRs {
		write("docs/adr/ADR-0001-service-layer-and-narrow-store-ports.md", `---
title: Сервисный слой и узкие порты
status: accepted
scope: service
affects_c4:
  - service
  - store
---
# ADR-0001: Сервисный слой и узкие порты

## Контекст

Описание контекста и ссылка на [Архитектуру](../architecture.md#раздел-один) и [Обзор](../README.md).

> [!NOTE]
> Примечание к ADR.

> [!TIP]
> Совет по реализации.

> [!IMPORTANT]
> Важное ограничение.

> [!WARNING]
> Предупреждение о миграции.

> [!CAUTION]
> Критическое предупреждение.

### Последствия

Список последствий.
`)
		write("docs/adr/ADR-0002-pure-go-templ-ssr-and-doc-switcher.md", `---
title: Чистый Go templ SSR
status: accepted
scope: ui
---
# ADR-0002: Чистый Go templ SSR

## Решение

Все шаблоны переведены на templ.
`)
	}

	return root
}

func TestGenerateSite_IncludesRoadmapADRsAndDynamicCounter(t *testing.T) {
	t.Parallel()

	// Verify real repository docs generate cleanly into a hermetic temp dir.
	repoRoot := ".."
	outDir := t.TempDir()
	var warnBuf bytes.Buffer

	stats, err := generateSite(generateConfig{
		RootDir:      repoRoot,
		OutDir:       outDir,
		RepoBlobBase: defaultRepoBlobBase,
		WarnWriter:   &warnBuf,
	})
	if err != nil {
		t.Fatalf("generateSite(repoRoot) error: %v", err)
	}

	if stats.DocCount != len(docsList) {
		t.Fatalf("expected DocCount=%d, got %d", len(docsList), stats.DocCount)
	}
	if stats.ADRCount < 3 {
		t.Fatalf("expected at least 3 ADR docs in repo, got %d", stats.ADRCount)
	}

	// ROADMAP.md must be generated.
	roadmapHTML, err := os.ReadFile(filepath.Join(outDir, "docs", "roadmap.html"))
	if err != nil {
		t.Fatalf("expected docs/roadmap.html to exist: %v", err)
	}
	if !strings.Contains(string(roadmapHTML), "Дорожная карта") {
		t.Fatalf("docs/roadmap.html missing roadmap title")
	}

	// ADR pages must be generated under docs/adr/.
	adr1Path := filepath.Join(outDir, "docs", "adr", "ADR-0001-service-layer-and-narrow-store-ports.html")
	adr1Bytes, err := os.ReadFile(adr1Path)
	if err != nil {
		t.Fatalf("expected ADR-0001 HTML to exist: %v", err)
	}
	if !strings.Contains(string(adr1Bytes), `data-adr-badges`) {
		t.Fatalf("ADR-0001 HTML missing data-adr-badges")
	}

	// index.html must include separate ADR group and dynamic counter (not hardcoded 9).
	idxBytes, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	idxHTML := string(idxBytes)
	if !strings.Contains(idxHTML, `data-nav-group="adr"`) {
		t.Fatalf("index.html sidebar missing separate ADR group")
	}
	if !strings.Contains(idxHTML, `data-home-group="adr"`) {
		t.Fatalf("index.html main content missing separate ADR group")
	}
	expectedCountText := formatSectionCount(len(docsList))
	if !strings.Contains(idxHTML, expectedCountText) {
		t.Fatalf("index.html missing dynamic section counter %q", expectedCountText)
	}
	if strings.Contains(idxHTML, "9 разделов") {
		t.Fatalf("index.html still contains hardcoded '9 разделов'")
	}

	// Legacy docs/site/index.html must be removed from the repository.
	if _, err := os.Stat(filepath.Join(repoRoot, "docs", "site", "index.html")); !os.IsNotExist(err) {
		t.Fatalf("legacy docs/site/index.html must be removed, stat err=%v", err)
	}
}

func TestGenerateSite_MissingADRDirSucceeds(t *testing.T) {
	t.Parallel()

	root := createMinimalFixtureRepo(t, false)
	outDir := t.TempDir()
	var warnBuf bytes.Buffer

	stats, err := generateSite(generateConfig{
		RootDir:      root,
		OutDir:       outDir,
		RepoBlobBase: defaultRepoBlobBase,
		WarnWriter:   &warnBuf,
	})
	if err != nil {
		t.Fatalf("generateSite without docs/adr failed: %v", err)
	}
	if stats.ADRCount != 0 {
		t.Fatalf("expected ADRCount=0, got %d", stats.ADRCount)
	}

	idxBytes, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	idxHTML := string(idxBytes)
	if strings.Contains(idxHTML, `data-nav-group="adr"`) || strings.Contains(idxHTML, `data-home-group="adr"`) {
		t.Fatalf("empty ADR group must not render when docs/adr is absent")
	}

	// search-index.json must still be valid JSON.
	searchBytes, err := os.ReadFile(filepath.Join(outDir, "search-index.json"))
	if err != nil {
		t.Fatalf("read search-index.json: %v", err)
	}
	var entries []searchEntry
	if err := json.Unmarshal(searchBytes, &entries); err != nil {
		t.Fatalf("invalid search-index.json: %v", err)
	}
	if len(entries) != len(docsList) {
		t.Fatalf("expected %d search entries, got %d", len(docsList), len(entries))
	}
}

func TestRenderMarkdown_AutoHeadingIDFrontmatterAndAlerts(t *testing.T) {
	t.Parallel()

	root := createMinimalFixtureRepo(t, true)
	outDir := t.TempDir()
	var warnBuf bytes.Buffer

	if _, err := generateSite(generateConfig{
		RootDir:      root,
		OutDir:       outDir,
		RepoBlobBase: defaultRepoBlobBase,
		WarnWriter:   &warnBuf,
	}); err != nil {
		t.Fatalf("generateSite failed: %v", err)
	}

	adrBytes, err := os.ReadFile(filepath.Join(outDir, "docs", "adr", "ADR-0001-service-layer-and-narrow-store-ports.html"))
	if err != nil {
		t.Fatalf("read ADR-0001 HTML: %v", err)
	}
	htmlStr := string(adrBytes)

	// Heading IDs must be auto-generated.
	headingIDRe := regexp.MustCompile(`<h[23]\s+id="[^"]+">`)
	if !headingIDRe.MatchString(htmlStr) {
		t.Fatalf("expected h2/h3 with auto-generated id attribute")
	}

	// Raw frontmatter must be stripped; status/scope badges must be rendered.
	if strings.Contains(htmlStr, "affects_c4:") || strings.Contains(htmlStr, "title: Сервисный слой") {
		t.Fatalf("raw YAML frontmatter leaked into rendered HTML")
	}
	if !strings.Contains(htmlStr, `data-adr-badges`) || !strings.Contains(htmlStr, `<span class="adr-badge adr-badge-status">status: accepted</span>`) || !strings.Contains(htmlStr, `<span class="adr-badge adr-badge-scope">scope: service</span>`) {
		t.Fatalf("expected ADR status/scope badges in rendered HTML")
	}

	// All 5 GitHub Alerts must transform into styled callouts without raw markers.
	for _, kind := range []string{"note", "tip", "important", "warning", "caution"} {
		cls := "callout-" + kind
		if !strings.Contains(htmlStr, cls) {
			t.Fatalf("missing styled callout class %q", cls)
		}
		rawTag := "[!" + strings.ToUpper(kind) + "]"
		if strings.Contains(htmlStr, rawTag) {
			t.Fatalf("raw GitHub Alert marker %q leaked into HTML", rawTag)
		}
	}
}

func TestSplitFrontmatter_MissingAndMalformedYAML(t *testing.T) {
	t.Parallel()

	// 1. Missing frontmatter
	noFM := []byte("# Title\n\nBody text.\n")
	meta, body, err := splitFrontmatter(noFM)
	if err != nil {
		t.Fatalf("unexpected err for missing frontmatter: %v", err)
	}
	if meta.Title != "" || meta.Status != "" {
		t.Fatalf("expected empty meta, got %+v", meta)
	}
	if string(body) != string(noFM) {
		t.Fatalf("body modified when no frontmatter present")
	}

	// 2. Unclosed frontmatter delimiter
	unclosed := []byte("---\ntitle: Broken\nstatus: draft\n# Heading\nBody.\n")
	_, bodyUnclosed, errUnclosed := splitFrontmatter(unclosed)
	if errUnclosed == nil {
		t.Fatalf("expected diagnostic error for unclosed frontmatter")
	}
	if !strings.Contains(string(bodyUnclosed), "Body.") {
		t.Fatalf("expected body fallback to retain document content")
	}

	// 3. Malformed YAML inside closed delimiters + full generateSite resilience
	root := createMinimalFixtureRepo(t, true)
	badADR := filepath.Join(root, "docs", "adr", "ADR-0099-malformed.md")
	if err := os.WriteFile(badADR, []byte("---\ntitle: [unclosed\nstatus: : :\n---\n# ADR-0099\n\nValid body paragraph.\n"), 0o644); err != nil {
		t.Fatalf("write bad ADR: %v", err)
	}

	outDir := t.TempDir()
	var warnBuf bytes.Buffer
	if _, err := generateSite(generateConfig{
		RootDir:      root,
		OutDir:       outDir,
		RepoBlobBase: defaultRepoBlobBase,
		WarnWriter:   &warnBuf,
	}); err != nil {
		t.Fatalf("generateSite must not fail on malformed frontmatter: %v", err)
	}
	if warnBuf.Len() == 0 {
		t.Fatalf("expected diagnostic warning for malformed YAML frontmatter")
	}
	rendered, err := os.ReadFile(filepath.Join(outDir, "docs", "adr", "ADR-0099-malformed.html"))
	if err != nil {
		t.Fatalf("expected malformed ADR HTML to still be written: %v", err)
	}
	if !strings.Contains(string(rendered), "Valid body paragraph.") {
		t.Fatalf("expected valid body paragraph to render despite malformed frontmatter")
	}
}

func TestRewriteLinks_SubdirectoriesAndRepoBlobURLs(t *testing.T) {
	t.Parallel()

	root := createMinimalFixtureRepo(t, true)
	outDir := t.TempDir()
	var warnBuf bytes.Buffer

	if _, err := generateSite(generateConfig{
		RootDir:      root,
		OutDir:       outDir,
		RepoBlobBase: "https://github.com/semyenov/sdd-harness/blob/main",
		WarnWriter:   &warnBuf,
	}); err != nil {
		t.Fatalf("generateSite failed: %v", err)
	}

	archBytes, err := os.ReadFile(filepath.Join(outDir, "docs", "architecture.html"))
	if err != nil {
		t.Fatalf("read architecture.html: %v", err)
	}
	archHTML := string(archBytes)
	if !strings.Contains(archHTML, `href="adr/ADR-0001-service-layer-and-narrow-store-ports.html"`) {
		t.Fatalf("architecture.html did not rewrite ./adr/ADR-0001...md link")
	}
	if !strings.Contains(archHTML, `href="https://github.com/semyenov/sdd-harness/blob/main/openspec/architecture.yaml"`) {
		t.Fatalf("architecture.html did not rewrite ../openspec/architecture.yaml to GitHub blob URL")
	}

	adrBytes, err := os.ReadFile(filepath.Join(outDir, "docs", "adr", "ADR-0001-service-layer-and-narrow-store-ports.html"))
	if err != nil {
		t.Fatalf("read ADR-0001 HTML: %v", err)
	}
	adrHTML := string(adrBytes)
	if !strings.Contains(adrHTML, `href="../architecture.html#`) {
		t.Fatalf("ADR HTML did not rewrite ../architecture.md#... link")
	}
	if !strings.Contains(adrHTML, `href="../../index.html"`) {
		t.Fatalf("ADR HTML did not rewrite ../README.md to ../../index.html")
	}

	// Verify real repo has zero broken local links in generated _site.
	realOut := t.TempDir()
	if _, err := generateSite(generateConfig{
		RootDir:      "..",
		OutDir:       realOut,
		RepoBlobBase: defaultRepoBlobBase,
		WarnWriter:   &warnBuf,
	}); err != nil {
		t.Fatalf("generateSite(real repo) failed: %v", err)
	}

	hrefRe := regexp.MustCompile(`href="([^"]+)"`)
	err = filepath.Walk(realOut, func(p string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info.IsDir() || filepath.Ext(p) != ".html" {
			return walkErr
		}
		b, readErr := os.ReadFile(p)
		if readErr != nil {
			return readErr
		}
		for _, m := range hrefRe.FindAllStringSubmatch(string(b), -1) {
			href := m[1]
			if strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://") || strings.HasPrefix(href, "#") || strings.HasPrefix(href, "mailto:") {
				continue
			}
			cleanHref := strings.SplitN(href, "#", 2)[0]
			if cleanHref == "" {
				continue
			}
			if strings.HasSuffix(cleanHref, ".md") {
				t.Errorf("unrewritten local .md link %q in %s", href, p)
			}
			target := filepath.Join(filepath.Dir(p), filepath.FromSlash(cleanHref))
			if _, statErr := os.Stat(target); statErr != nil {
				t.Errorf("broken local link %q (resolved %s) in %s: %v", href, target, p, statErr)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk realOut: %v", err)
	}
}

func TestGenerateSite_NavigationUXControlsAndThemeSync(t *testing.T) {
	t.Parallel()

	root := createMinimalFixtureRepo(t, true)
	outDir := t.TempDir()
	if _, err := generateSite(generateConfig{
		RootDir:      root,
		OutDir:       outDir,
		RepoBlobBase: defaultRepoBlobBase,
	}); err != nil {
		t.Fatalf("generateSite failed: %v", err)
	}

	archBytes, err := os.ReadFile(filepath.Join(outDir, "docs", "architecture.html"))
	if err != nil {
		t.Fatalf("read architecture.html: %v", err)
	}
	htmlStr := string(archBytes)

	requiredMarkers := []string{
		"На этой странице",
		`class="toc-aside"`,
		`class="doc-pager"`,
		"Предыдущий раздел",
		"Следующий раздел",
		`<div class="table-wrap"><table>`,
		"overflow-x: auto",
		"code-copy-btn",
		"navigator.clipboard.writeText",
		"@media (max-width: 860px)",
		`id="mobile-nav-toggle"`,
		`aria-expanded="false"`,
		`aria-controls="site-sidebar"`,
		"ctx-docs-theme",
		`data-theme-choice="light"`,
		`data-theme-choice="dark"`,
		`data-theme-choice="system"`,
		"data-mermaid-src",
	}
	for _, marker := range requiredMarkers {
		if !strings.Contains(htmlStr, marker) {
			t.Errorf("generated doc page missing expected UX marker %q", marker)
		}
	}
}

func TestGenerateSite_SearchIndexAndEmptyQueryHandling(t *testing.T) {
	t.Parallel()

	root := createMinimalFixtureRepo(t, true)
	outDir := t.TempDir()
	if _, err := generateSite(generateConfig{
		RootDir:      root,
		OutDir:       outDir,
		RepoBlobBase: defaultRepoBlobBase,
	}); err != nil {
		t.Fatalf("generateSite failed: %v", err)
	}

	idxBytes, err := os.ReadFile(filepath.Join(outDir, "search-index.json"))
	if err != nil {
		t.Fatalf("read search-index.json: %v", err)
	}
	var entries []searchEntry
	if err := json.Unmarshal(idxBytes, &entries); err != nil {
		t.Fatalf("unmarshal search-index.json: %v", err)
	}
	if len(entries) != len(docsList)+2 {
		t.Fatalf("expected %d entries (docs+adrs), got %d", len(docsList)+2, len(entries))
	}

	foundRoadmap := false
	foundADR := false
	for _, e := range entries {
		if e.Slug == "roadmap" && e.URL == "docs/roadmap.html" {
			foundRoadmap = true
		}
		if e.Group == "adr" && strings.HasPrefix(e.URL, "docs/adr/ADR-0001") {
			foundADR = true
		}
	}
	if !foundRoadmap {
		t.Fatalf("search-index.json missing roadmap entry")
	}
	if !foundADR {
		t.Fatalf("search-index.json missing ADR entry")
	}

	pageBytes, err := os.ReadFile(filepath.Join(outDir, "docs", "architecture.html"))
	if err != nil {
		t.Fatalf("read architecture.html: %v", err)
	}
	pageHTML := string(pageBytes)
	for _, token := range []string{
		"search-index.json",
		`id="search-modal"`,
		`id="search-input"`,
		"e.metaKey",
		"e.key === '/'",
		"const q = (input.value || '').trim().toLowerCase()",
		"if (!q)",
	} {
		if !strings.Contains(pageHTML, token) {
			t.Errorf("page missing search implementation marker %q", token)
		}
	}
}

func TestGenerateSite_SearchXSSEscaping(t *testing.T) {
	t.Parallel()

	root := createMinimalFixtureRepo(t, true)
	xssADR := filepath.Join(root, "docs", "adr", "ADR-0003-xss-test.md")
	if err := os.WriteFile(xssADR, []byte(`---
title: XSS <img src=x onerror=alert(1)> Title
status: accepted
scope: security
---
# ADR-0003

## Заголовок <script>alert(1)</script>

Текст с payload <img src=x onerror=alert(1)> и <svg onload=alert(2)>.
`), 0o644); err != nil {
		t.Fatalf("write xss ADR: %v", err)
	}

	outDir := t.TempDir()
	if _, err := generateSite(generateConfig{
		RootDir:      root,
		OutDir:       outDir,
		RepoBlobBase: defaultRepoBlobBase,
	}); err != nil {
		t.Fatalf("generateSite failed: %v", err)
	}

	// Verify HTML page escapes title/badges via html/template and search renderer uses escapeHTML / textContent.
	adrPage, err := os.ReadFile(filepath.Join(outDir, "docs", "adr", "ADR-0003-xss-test.html"))
	if err != nil {
		t.Fatalf("read xss ADR page: %v", err)
	}
	pageHTML := string(adrPage)
	if strings.Contains(pageHTML, `<title>XSS <img`) {
		t.Fatalf("unescaped HTML in page title")
	}
	if !strings.Contains(pageHTML, "function escapeHTML(") {
		t.Fatalf("search script missing escapeHTML helper")
	}
	if !strings.Contains(pageHTML, "textContent") {
		t.Fatalf("search script must use safe textContent / escapeHTML rendering")
	}

	// Verify search-index.json encodes safely and strips raw HTML tags from excerpt.
	rawIdx, err := os.ReadFile(filepath.Join(outDir, "search-index.json"))
	if err != nil {
		t.Fatalf("read search-index.json: %v", err)
	}
	if strings.Contains(string(rawIdx), "<script>") {
		t.Fatalf("search-index.json should not contain unescaped <script> tag")
	}
}
