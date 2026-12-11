// Package web реализует безопасный рендер Markdown (Goldmark + Chroma)
// и реестр встроенных статических ресурсов UI с content-hashed URLs и ETag.
package web

import (
	"bytes"
	stdhtml "html"
	"html/template"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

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

// TOCHeading описывает элемент оглавления (h2/h3) отрендеренного Markdown-документа.
type TOCHeading struct {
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
	rawInfo := ""
	if n.Info != nil {
		rawInfo = strings.TrimSpace(string(n.Info.Value(source)))
	}
	lang := strings.TrimSpace(string(n.Language(source)))
	// Берем только первое слово info-string (например "go title=..." -> "go").
	if idx := strings.IndexAny(lang, " \t"); idx >= 0 {
		lang = lang[:idx]
	}
	if _, isPathTok := parseFilePathInfoToken(lang); isPathTok {
		lang = ""
	}
	filePath := extractFencedCodeFilePath(rawInfo)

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
	escapedFilePath := stdhtml.EscapeString(filePath)
	displayLang := escapedLang
	if displayLang == "" {
		displayLang = "text"
	}

	_, _ = w.WriteString(`<div class="ctx-codeblock"`)
	if escapedLang != "" {
		_, _ = w.WriteString(` data-lang="`)
		_, _ = w.WriteString(escapedLang)
		_, _ = w.WriteString(`"`)
	}
	if escapedFilePath != "" {
		_, _ = w.WriteString(` data-file-path="`)
		_, _ = w.WriteString(escapedFilePath)
		_, _ = w.WriteString(`"`)
	}
	_, _ = w.WriteString(`><div class="ctx-codehead"><div class="ctx-codehead-meta"><span class="ctx-codelang">`)
	_, _ = w.WriteString(displayLang)
	_, _ = w.WriteString(`</span>`)
	if escapedFilePath != "" {
		_, _ = w.WriteString(`<span class="ctx-codefile">`)
		_, _ = w.WriteString(escapedFilePath)
		_, _ = w.WriteString(`</span>`)
	}
	_, _ = w.WriteString(`</div><div class="ctx-codehead-actions"><button type="button" class="ctx-copy-btn" data-copy-code>Копировать</button></div></div><pre class="chroma"><code>`)
	_, _ = w.WriteString(highlighted)
	_, _ = w.WriteString("</code></pre></div>\n")
	return ast.WalkSkipChildren, nil
}

func tokenizeInfoString(info string) []string {
	var tokens []string
	var cur strings.Builder
	var quote byte
	inToken := false
	for i := 0; i < len(info); i++ {
		ch := info[i]
		if quote != 0 {
			cur.WriteByte(ch)
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == ' ' || ch == '\t' {
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
		}
		cur.WriteByte(ch)
		inToken = true
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func unquoteInfoValue(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 {
		if (v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'') {
			return strings.TrimSpace(v[1 : len(v)-1])
		}
	}
	return v
}

func parseFilePathInfoToken(tok string) (string, bool) {
	eq := strings.IndexByte(tok, '=')
	if eq <= 0 {
		return "", false
	}
	key := strings.ToLower(strings.TrimSpace(tok[:eq]))
	if key != "title" && key != "file" && key != "path" {
		return "", false
	}
	return unquoteInfoValue(tok[eq+1:]), true
}

func extractFencedCodeFilePath(info string) string {
	tokens := tokenizeInfoString(strings.TrimSpace(info))
	if len(tokens) == 0 {
		return ""
	}
	if val, ok := parseFilePathInfoToken(tokens[0]); ok {
		if isSafeAnnotationFilePath(val) {
			return val
		}
		return ""
	}
	if len(tokens) < 2 {
		return ""
	}
	rest := tokens[1:]
	for _, tok := range rest {
		val, ok := parseFilePathInfoToken(tok)
		if !ok {
			continue
		}
		if isSafeAnnotationFilePath(val) {
			return val
		}
		return ""
	}
	second := rest[0]
	if !strings.Contains(second, "=") {
		val := unquoteInfoValue(second)
		if (strings.Contains(val, "/") || strings.Contains(val, ".")) && isSafeAnnotationFilePath(val) {
			return val
		}
	}
	return ""
}

func isSafeAnnotationFilePath(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" || utf8.RuneCountInString(p) > 240 {
		return false
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") {
		return false
	}
	if strings.Contains(p, "..") || strings.Contains(p, "\\") || strings.Contains(p, ":") {
		return false
	}
	for _, r := range p {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

func (r *editorialNodeRenderer) renderTable(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString(`<div class="ctx-table-wrap"><table`)
		if n.Attributes() != nil {
			gmhtml.RenderAttributes(w, n, gmhtml.GlobalAttributeFilter)
		}
		_, _ = w.WriteString(">\n")
	} else {
		_, _ = w.WriteString("</table></div>\n")
	}
	return ast.WalkContinue, nil
}

// DefaultMarkdown возвращает настроенный экземпляр goldmark (GFM + Chroma + таблицы).
func DefaultMarkdown() goldmark.Markdown {
	return editorialMarkdown
}

// RenderMarkdown рендерит Markdown без назначения sec-* ID (для фрагментов и карточек,
// чтобы несколько блоков на одной странице не создавали дублирующиеся id).
func RenderMarkdown(src string) (template.HTML, error) {
	srcBytes := []byte(src)
	var buf bytes.Buffer
	if err := editorialMarkdown.Convert(srcBytes, &buf); err != nil {
		return "", err
	}
	return template.HTML(buf.String()), nil
}

// RenderEditorialMarkdown рендерит Markdown, назначая уникальные id="sec-..." заголовкам h2/h3/h4
// (без изменения h1) и извлекая оглавление исключительно по h2/h3.
func RenderEditorialMarkdown(src string) (template.HTML, []TOCHeading, error) {
	return RenderEditorialMarkdownWithSeen(src, make(map[string]bool))
}

// RenderEditorialMarkdownWithSeen рендерит Markdown с учетом уже использованных идентификаторов заголовков.
func RenderEditorialMarkdownWithSeen(src string, seenIDs map[string]bool) (template.HTML, []TOCHeading, error) {
	return RenderEditorialDocument(src, seenIDs, "")
}

// RenderEditorialDocument omits a leading H1 already displayed by the page.
func RenderEditorialDocument(src string, seenIDs map[string]bool, pageTitle string) (template.HTML, []TOCHeading, error) {
	title := strings.Join(strings.Fields(pageTitle), " ")
	if title == "" {
		return RenderEditorialDocumentMatchingTitle(src, seenIDs, nil)
	}
	return RenderEditorialDocumentMatchingTitle(src, seenIDs, func(heading string) bool {
		return heading == title
	})
}

// RenderEditorialDocumentMatchingTitle omits the first visible block when it is an H1 matching the predicate.
func RenderEditorialDocumentMatchingTitle(src string, seenIDs map[string]bool, matchesTitle func(string) bool) (template.HTML, []TOCHeading, error) {
	srcBytes := []byte(src)
	doc := editorialMarkdown.Parser().Parse(text.NewReader(srcBytes))
	if matchesTitle != nil {
		first := doc.FirstChild()
		for first != nil && first.Kind() == ast.KindLinkReferenceDefinition {
			first = first.NextSibling()
		}
		if h, ok := first.(*ast.Heading); ok && h.Level == 1 && matchesTitle(extractMarkdownNodeText(h, srcBytes)) {
			doc.RemoveChild(doc, h)
		}
	}

	var toc []TOCHeading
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
		id := UniqueHeadingID(label, seenIDs)
		h.SetAttributeString("id", []byte(id))
		if h.Level == 2 || h.Level == 3 {
			toc = append(toc, TOCHeading{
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

// UniqueHeadingID формирует уникальный slug-идентификатор sec-... для заголовка.
func UniqueHeadingID(label string, seen map[string]bool) string {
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

// StripMarkdownSnippetNoise убирает маркеры заголовков/списков/бэктиков из короткого превью.
func StripMarkdownSnippetNoise(src string) string {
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
