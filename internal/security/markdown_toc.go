package security

import (
	"bytes"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

var nonSlugRe = regexp.MustCompile(`[^a-z0-9а-яё_-]+`)

// ExtractMarkdownTOC разбирает заголовки через goldmark для построения оглавления навигации уровня L1.
func ExtractMarkdownTOC(markdown string) []contracts.TOCEntry {
	src := []byte(markdown)
	doc := goldmark.DefaultParser().Parse(text.NewReader(src))
	var entries []contracts.TOCEntry
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		h, ok := n.(*ast.Heading)
		if !ok {
			return ast.WalkContinue, nil
		}
		var buf bytes.Buffer
		for c := h.FirstChild(); c != nil; c = c.NextSibling() {
			if seg, ok := c.(*ast.Text); ok {
				buf.Write(seg.Segment.Value(src))
			} else if code, ok := c.(*ast.CodeSpan); ok {
				for cc := code.FirstChild(); cc != nil; cc = cc.NextSibling() {
					if seg, ok := cc.(*ast.Text); ok {
						buf.Write(seg.Segment.Value(src))
					}
				}
			}
		}
		title := strings.TrimSpace(buf.String())
		if title == "" {
			return ast.WalkContinue, nil
		}
		lineNum := 1
		if h.Lines() != nil && h.Lines().Len() > 0 {
			offset := h.Lines().At(0).Start
			lineNum = bytes.Count(src[:offset], []byte("\n")) + 1
		}
		entries = append(entries, contracts.TOCEntry{
			Level: h.Level,
			Title: title,
			Slug:  slugify(title),
			Line:  lineNum,
		})
		return ast.WalkContinue, nil
	})
	return entries
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = nonSlugRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 48 {
		end := 48
		for end > 0 && !utf8.RuneStart(s[end]) {
			end--
		}
		s = strings.TrimRight(s[:end], "-")
	}
	if s == "" {
		return "item"
	}
	return s
}
