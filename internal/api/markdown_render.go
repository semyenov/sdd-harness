package api

import (
	"bytes"
	stdhtml "html"
	"html/template"
	"strconv"
	"strings"
	"unicode"

	"github.com/alecthomas/chroma/v2"
	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/renderer"
	gmhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

const maxChromaHighlightBytes = 64 * 1024

type tocHeadingView struct {
	ID    string
	Level int
	Text  string
}

var (
	chromaFormatter = chromahtml.New(
		chromahtml.WithClasses(true),
		chromahtml.PreventSurroundingPre(true),
	)
	editorialMarkdown = goldmark.New(
		goldmark.WithExtensions(
			extension.GFM,
			&editorialCodeAndTableExtender{},
		),
	)
	safeMarkdown = editorialMarkdown
)

type editorialCodeAndTableExtender struct{}

func (e *editorialCodeAndTableExtender) Extend(m goldmark.Markdown) {
	m.Renderer().AddOptions(
		renderer.WithNodeRenderers(
			util.Prioritized(&editorialNodeRenderer{}, 100),
		),
	)
}

type editorialNodeRenderer struct{}

func (r *editorialNodeRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindFencedCodeBlock, r.renderFencedCodeBlock)
	reg.Register(extast.KindTable, r.renderTable)
}

func (r *editorialNodeRenderer) renderFencedCodeBlock(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.FencedCodeBlock)
	lang := strings.TrimSpace(string(n.Language(source)))
	// Берем только первое слово info-string (например "go title=..." -> "go").
	if idx := strings.IndexAny(lang, " \t"); idx >= 0 {
		lang = lang[:idx]
	}

	var rawBuf bytes.Buffer
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		rawBuf.Write(seg.Value(source))
	}
	rawCode := rawBuf.String()

	var highlighted string
	if lang != "" && len(rawCode) <= maxChromaHighlightBytes {
		if lexer := lexers.Get(lang); lexer != nil {
			lexer = chroma.Coalesce(lexer)
			if iter, err := lexer.Tokenise(nil, rawCode); err == nil {
				var out bytes.Buffer
				if fmtErr := chromaFormatter.Format(&out, styles.Fallback, iter); fmtErr == nil {
					highlighted = out.String()
				}
			}
		}
	}
	if highlighted == "" {
		highlighted = stdhtml.EscapeString(rawCode)
	}

	escapedLang := stdhtml.EscapeString(lang)
	displayLang := escapedLang
	if displayLang == "" {
		displayLang = "text"
	}

	_, _ = w.WriteString(`<div class="tg-codeblock"`)
	if escapedLang != "" {
		_, _ = w.WriteString(` data-lang="`)
		_, _ = w.WriteString(escapedLang)
		_, _ = w.WriteString(`"`)
	}
	_, _ = w.WriteString(`><div class="tg-codehead"><span class="tg-codelang">`)
	_, _ = w.WriteString(displayLang)
	_, _ = w.WriteString(`</span><button type="button" class="tg-copy-btn" data-copy-code>Копировать</button></div><pre class="chroma"><code>`)
	_, _ = w.WriteString(highlighted)
	_, _ = w.WriteString("</code></pre></div>\n")
	return ast.WalkSkipChildren, nil
}

func (r *editorialNodeRenderer) renderTable(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString(`<div class="tg-table-wrap"><table`)
		if n.Attributes() != nil {
			gmhtml.RenderAttributes(w, n, gmhtml.GlobalAttributeFilter)
		}
		_, _ = w.WriteString(">\n")
	} else {
		_, _ = w.WriteString("</table></div>\n")
	}
	return ast.WalkContinue, nil
}

// renderSafeMarkdown рендерит Markdown без назначения sec-* ID (для фрагментов и карточек,
// чтобы несколько блоков на одной странице не создавали дублирующиеся id).
func renderSafeMarkdown(src string) (template.HTML, error) {
	srcBytes := []byte(src)
	var buf bytes.Buffer
	if err := editorialMarkdown.Convert(srcBytes, &buf); err != nil {
		return "", err
	}
	return template.HTML(buf.String()), nil
}

// renderEditorialMarkdown рендерит Markdown, назначая уникальные id="sec-..." заголовкам h2/h3/h4
// (без изменения h1) и извлекая оглавление исключительно по h2/h3.
func renderEditorialMarkdown(src string) (template.HTML, []tocHeadingView, error) {
	return renderEditorialMarkdownWithSeen(src, make(map[string]bool))
}

func renderEditorialMarkdownWithSeen(src string, seenIDs map[string]bool) (template.HTML, []tocHeadingView, error) {
	srcBytes := []byte(src)
	doc := editorialMarkdown.Parser().Parse(text.NewReader(srcBytes))

	var toc []tocHeadingView
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		h, ok := node.(*ast.Heading)
		if !ok || (h.Level != 2 && h.Level != 3 && h.Level != 4) {
			return ast.WalkContinue, nil
		}
		label := strings.TrimSpace(extractMarkdownNodeText(h, srcBytes))
		if label == "" {
			return ast.WalkContinue, nil
		}
		id := uniqueHeadingID(label, seenIDs)
		h.SetAttributeString("id", []byte(id))
		if h.Level == 2 || h.Level == 3 {
			toc = append(toc, tocHeadingView{
				ID:    id,
				Level: h.Level,
				Text:  label,
			})
		}
		return ast.WalkContinue, nil
	})

	var buf bytes.Buffer
	if err := editorialMarkdown.Renderer().Render(&buf, srcBytes, doc); err != nil {
		return "", nil, err
	}
	return template.HTML(buf.String()), toc, nil
}

func extractMarkdownNodeText(node ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(node, func(cur ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := cur.(type) {
		case *ast.Text:
			b.Write(n.Segment.Value(src))
			if n.SoftLineBreak() || n.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(n.Value)
		case *ast.AutoLink:
			b.Write(n.Label(src))
			return ast.WalkSkipChildren, nil
		case *ast.CodeSpan:
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				if t, ok := c.(*ast.Text); ok {
					b.Write(t.Segment.Value(src))
				}
			}
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	decoded := stdhtml.UnescapeString(b.String())
	return strings.Join(strings.Fields(decoded), " ")
}

func uniqueHeadingID(label string, seen map[string]bool) string {
	var b strings.Builder
	prevDash := false
	runes := 0
	for _, r := range strings.ToLower(label) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			prevDash = false
			runes++
		case r == ' ' || r == '-' || r == '_' || r == '/' || r == '.':
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
				runes++
			}
		}
		if runes >= 48 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		slug = "section"
	}
	base := "sec-" + slug
	candidate := base
	for n := 2; seen[candidate]; n++ {
		candidate = base + "-" + strconv.Itoa(n)
	}
	seen[candidate] = true
	return candidate
}

// stripMarkdownSnippetNoise убирает маркеры заголовков/списков/бэктиков из короткого превью.
func stripMarkdownSnippetNoise(src string) string {
	lines := strings.Split(src, "\n")
	parts := make([]string, 0, len(lines))
	for _, line := range lines {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "```") {
			continue
		}
		s = strings.TrimLeft(s, "#>* ")
		s = strings.ReplaceAll(s, "`", "")
		s = strings.ReplaceAll(s, "**", "")
		s = strings.TrimSpace(s)
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " ")
}

// extractSpecSummary извлекает короткий содержательный отрывок и число требований/сценариев из OpenSpec Markdown.
func extractSpecSummary(body, title string) (excerpt string, reqCount int, scenarioCount int) {
	lines := strings.Split(body, "\n")
	inFence := false
	titleNorm := strings.ToLower(strings.TrimSpace(title))
	excerptParts := make([]string, 0, 3)
	for _, raw := range lines {
		s := strings.TrimSpace(raw)
		if strings.HasPrefix(s, "```") {
			inFence = !inFence
			continue
		}
		if inFence || s == "" {
			continue
		}
		if strings.HasPrefix(s, "### Requirement:") {
			reqCount++
			if len(excerptParts) < 2 {
				clean := strings.TrimSpace(strings.TrimPrefix(s, "### Requirement:"))
				if clean != "" {
					excerptParts = append(excerptParts, clean)
				}
			}
			continue
		}
		if strings.HasPrefix(s, "#### Scenario:") {
			scenarioCount++
			continue
		}
		if strings.HasPrefix(s, "#") {
			hText := strings.ToLower(strings.TrimSpace(strings.TrimLeft(s, "# ")))
			if hText == titleNorm || hText == "requirements" || strings.HasSuffix(hText, "requirements") {
				continue
			}
		}
		if len(excerptParts) < 2 && !strings.HasPrefix(s, "- ") && !strings.HasPrefix(s, "* ") && !strings.HasPrefix(s, "|") {
			clean := stripMarkdownSnippetNoise(s)
			if clean != "" {
				excerptParts = append(excerptParts, clean)
			}
		}
	}
	return truncateSnippet(strings.Join(excerptParts, " — "), 190), reqCount, scenarioCount
}
