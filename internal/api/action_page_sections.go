package api

import (
	"github.com/sdd-harness/sdd-harness/internal/web"

	"fmt"
	stdhtml "html"
	"html/template"
	"strings"
)

type actionPageDocSectionView struct {
	ID       string
	Label    string
	BodyHTML template.HTML
}

type docSectionBoundary struct {
	lineIdx   int
	hrLineIdx int
	label     string
}

// splitActionPageDocumentSections разбивает многодокументный Markdown чекпоинта OpenSpec
// на вводный блок и >= 2 структурных секций с общим реестром якорей TOC.
// Если найдено меньше 2 секций, возвращает пустой срез без изменения исходного Markdown.
func splitActionPageDocumentSections(bodyMarkdown, title string) (template.HTML, []actionPageDocSectionView, []tocHeadingView, error) {
	normalized := strings.ReplaceAll(bodyMarkdown, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	var (
		inFence          bool
		fenceChar        byte
		fenceLen         int
		pendingHRLineIdx = -1
		boundaries       []docSectionBoundary
	)

	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if !inFence {
			if ch, n, ok := parseFenceOpen(trimmed); ok {
				inFence = true
				fenceChar = ch
				fenceLen = n
				pendingHRLineIdx = -1
				continue
			}
		} else {
			if isFenceClose(trimmed, fenceChar, fenceLen) {
				inFence = false
				fenceChar = 0
				fenceLen = 0
			}
			continue
		}

		if trimmed == "" {
			continue
		}
		if isDocHorizontalRule(trimmed) {
			pendingHRLineIdx = i
			continue
		}
		if heading, ok := parseLevel2Heading(trimmed); ok {
			if isNamedDocSectionHeading(heading) || pendingHRLineIdx >= 0 {
				boundaries = append(boundaries, docSectionBoundary{
					lineIdx:   i,
					hrLineIdx: pendingHRLineIdx,
					label:     formatDocSectionLabel(heading),
				})
				pendingHRLineIdx = -1
				continue
			}
		}
		pendingHRLineIdx = -1
	}

	if len(boundaries) < 2 {
		return "", nil, nil, nil
	}

	seenIDs := make(map[string]bool)
	var (
		introHTML template.HTML
		toc       []tocHeadingView
	)

	introEnd := boundaries[0].lineIdx
	if boundaries[0].hrLineIdx >= 0 {
		introEnd = boundaries[0].hrLineIdx
	}
	introRaw := strings.Join(lines[:introEnd], "\n")
	if introRaw != "" {
		rendered, introTOC, err := web.RenderEditorialDocument(introRaw, seenIDs, title)
		if err != nil {
			return "", nil, nil, err
		}
		introHTML = rendered
		toc = append(toc, introTOC...)
	}

	sections := make([]actionPageDocSectionView, 0, len(boundaries))
	for i, b := range boundaries {
		end := len(lines)
		if i+1 < len(boundaries) {
			end = boundaries[i+1].lineIdx
			if boundaries[i+1].hrLineIdx >= 0 {
				end = boundaries[i+1].hrLineIdx
			}
		}
		secRaw := strings.TrimSpace(strings.Join(lines[b.lineIdx:end], "\n"))
		metaHTML, cleanRaw := stripProposalFrontmatterForDisplay(secRaw)
		rendered, secTOC, err := renderEditorialMarkdownWithSeen(cleanRaw, seenIDs)
		if err != nil {
			return "", nil, nil, err
		}
		if metaHTML != "" {
			rendered = injectMetaStripAfterHeading(rendered, metaHTML)
		}
		toc = append(toc, secTOC...)
		sections = append(sections, actionPageDocSectionView{
			ID:       fmt.Sprintf("doc-sec-%d", i+1),
			Label:    b.label,
			BodyHTML: rendered,
		})
	}

	return introHTML, sections, toc, nil
}

func parseFenceOpen(trimmed string) (byte, int, bool) {
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	if ch == '`' && strings.ContainsRune(trimmed[n:], '`') {
		return 0, 0, false
	}
	return ch, n, true
}

func isFenceClose(trimmed string, fenceChar byte, fenceLen int) bool {
	if len(trimmed) < fenceLen {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != fenceChar {
			return false
		}
	}
	return true
}

func isDocHorizontalRule(trimmed string) bool {
	if len(trimmed) < 3 {
		return false
	}
	dashes := 0
	for i := 0; i < len(trimmed); i++ {
		switch trimmed[i] {
		case '-':
			dashes++
		case ' ', '\t':
		default:
			return false
		}
	}
	return dashes >= 3
}

func parseLevel2Heading(trimmed string) (string, bool) {
	if !strings.HasPrefix(trimmed, "## ") {
		return "", false
	}
	heading := strings.TrimSpace(trimmed[3:])
	heading = strings.TrimSpace(strings.TrimRight(heading, "#"))
	if heading == "" {
		return "", false
	}
	return heading, true
}

func isNamedDocSectionHeading(heading string) bool {
	lower := strings.ToLower(strings.TrimSpace(heading))
	if strings.HasPrefix(lower, "документ:") {
		return true
	}
	switch lower {
	case "сводка изменений и верификации", "proposal", "design", "tasks", "spec", "specs":
		return true
	default:
		return false
	}
}

func formatDocSectionLabel(heading string) string {
	clean := strings.TrimSpace(heading)
	lower := strings.ToLower(clean)
	if strings.HasPrefix(lower, "документ:") {
		if _, after, ok := strings.Cut(clean, ":"); ok {
			rel := strings.TrimSpace(after)
			rel = strings.Trim(rel, "`\"' ")
			rel = strings.ReplaceAll(rel, "\\", "/")
			relLower := strings.ToLower(rel)
			switch {
			case relLower == "proposal.md" || strings.HasSuffix(relLower, "/proposal.md"):
				return "Proposal"
			case relLower == "design.md" || strings.HasSuffix(relLower, "/design.md"):
				return "Design"
			case relLower == "tasks.md" || strings.HasSuffix(relLower, "/tasks.md"):
				return "Tasks"
			case relLower == "spec.md":
				return "Spec"
			case strings.HasSuffix(relLower, "/spec.md"):
				parts := strings.Split(rel, "/")
				if len(parts) >= 2 {
					capName := strings.TrimSpace(parts[len(parts)-2])
					if capName != "" {
						return "Spec: " + capName
					}
				}
				return "Spec"
			case rel != "":
				return rel
			}
		}
	}
	switch lower {
	case "сводка изменений и верификации":
		return "Сводка"
	case "proposal":
		return "Proposal"
	case "design":
		return "Design"
	case "tasks":
		return "Tasks"
	case "spec":
		return "Spec"
	case "specs":
		return "Specs"
	default:
		return strings.Trim(clean, "` ")
	}
}

type proposalFrontmatterSummary struct {
	Wave       string
	DependsOn  []string
	OwnedPaths []string
}

// stripProposalFrontmatterForDisplay вырезает ведущий YAML frontmatter (fenced ```yaml или сырой ---)
// с полями wave/depends_on/owned_paths из Markdown на этапе рендера, не изменяя исходный BodyMarkdown/SHA-256.
func stripProposalFrontmatterForDisplay(markdown string) (template.HTML, string) {
	normalized := strings.ReplaceAll(markdown, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	idx := 0
	for idx < len(lines) && strings.TrimSpace(lines[idx]) == "" {
		idx++
	}
	// Пропускаем заголовок секции "## Документ: ..." если он идет первой строкой.
	if idx < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[idx]), "## ") {
		idx++
		for idx < len(lines) && strings.TrimSpace(lines[idx]) == "" {
			idx++
		}
	}
	if idx >= len(lines) {
		return "", markdown
	}

	startIdx := idx
	endIdx := -1
	var yamlLines []string

	firstTrimmed := strings.TrimSpace(lines[idx])
	firstLower := strings.ToLower(firstTrimmed)
	if firstLower == "```yaml" || firstLower == "```yml" {
		// Fenced YAML block: ```yaml\n---\n...\n---\n```
		j := idx + 1
		for j < len(lines) && strings.TrimSpace(lines[j]) != "```" {
			j++
		}
		if j < len(lines) {
			inner := lines[idx+1 : j]
			if len(inner) >= 2 && strings.TrimSpace(inner[0]) == "---" && strings.TrimSpace(inner[len(inner)-1]) == "---" {
				yamlLines = inner[1 : len(inner)-1]
				endIdx = j + 1
			}
		}
	} else if firstTrimmed == "---" {
		// Raw YAML frontmatter: ---\n...\n---
		j := idx + 1
		for j < len(lines) && strings.TrimSpace(lines[j]) != "---" {
			j++
		}
		if j < len(lines) && j > idx+1 {
			yamlLines = lines[idx+1 : j]
			endIdx = j + 1
		}
	}

	if endIdx < 0 || len(yamlLines) == 0 {
		return "", markdown
	}

	meta, ok := parseProposalFrontmatterLines(yamlLines)
	if !ok {
		return "", markdown
	}

	var kept []string
	kept = append(kept, lines[:startIdx]...)
	for endIdx < len(lines) && strings.TrimSpace(lines[endIdx]) == "" {
		endIdx++
	}
	kept = append(kept, lines[endIdx:]...)
	return renderProposalMetaStripHTML(meta), strings.TrimSpace(strings.Join(kept, "\n"))
}

// stripAllProposalFrontmatterMarkdown удаляет fenced/raw YAML frontmatter в многодокументном Markdown (например, в треде задачи).
func stripAllProposalFrontmatterMarkdown(markdown string) string {
	normalized := strings.ReplaceAll(markdown, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	out := make([]string, 0, len(lines))
	for i := 0; i < len(lines); {
		trimmed := strings.TrimSpace(lines[i])
		lower := strings.ToLower(trimmed)
		if lower == "```yaml" || lower == "```yml" {
			j := i + 1
			for j < len(lines) && strings.TrimSpace(lines[j]) != "```" {
				j++
			}
			if j < len(lines) {
				inner := lines[i+1 : j]
				if len(inner) >= 2 && strings.TrimSpace(inner[0]) == "---" && strings.TrimSpace(inner[len(inner)-1]) == "---" {
					if _, ok := parseProposalFrontmatterLines(inner[1 : len(inner)-1]); ok {
						i = j + 1
						continue
					}
				}
			}
		}
		out = append(out, lines[i])
		i++
	}
	return strings.Join(out, "\n")
}

func parseProposalFrontmatterLines(lines []string) (proposalFrontmatterSummary, bool) {
	var meta proposalFrontmatterSummary
	var currentList string
	matched := false
	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") && currentList != "" {
			val := strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "- ")), `"'`)
			if val != "" {
				if currentList == "depends_on" {
					meta.DependsOn = append(meta.DependsOn, val)
				} else if currentList == "owned_paths" {
					meta.OwnedPaths = append(meta.OwnedPaths, val)
				}
			}
			continue
		}
		currentList = ""
		colon := strings.Index(trimmed, ":")
		if colon <= 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:colon])
		val := strings.TrimSpace(trimmed[colon+1:])
		switch key {
		case "wave":
			matched = true
			meta.Wave = strings.Trim(val, `"'`)
		case "depends_on":
			matched = true
			if val == "" {
				currentList = "depends_on"
			} else if val != "[]" {
				for item := range strings.SplitSeq(strings.Trim(val, "[]"), ",") {
					item = strings.Trim(strings.TrimSpace(item), `"'`)
					if item != "" {
						meta.DependsOn = append(meta.DependsOn, item)
					}
				}
			}
		case "owned_paths":
			matched = true
			if val == "" {
				currentList = "owned_paths"
			} else if val != "[]" {
				for item := range strings.SplitSeq(strings.Trim(val, "[]"), ",") {
					item = strings.Trim(strings.TrimSpace(item), `"'`)
					if item != "" {
						meta.OwnedPaths = append(meta.OwnedPaths, item)
					}
				}
			}
		}
	}
	return meta, matched
}

func renderProposalMetaStripHTML(meta proposalFrontmatterSummary) template.HTML {
	var parts []string
	if meta.Wave != "" {
		parts = append(parts, `<span><strong>Волна `+stdhtml.EscapeString(meta.Wave)+`</strong></span>`)
	}
	if len(meta.DependsOn) > 0 {
		escaped := make([]string, 0, len(meta.DependsOn))
		for _, d := range meta.DependsOn {
			escaped = append(escaped, `<code>`+stdhtml.EscapeString(d)+`</code>`)
		}
		parts = append(parts, `<span>Зависит от: `+strings.Join(escaped, ", ")+`</span>`)
	}
	if len(meta.OwnedPaths) > 0 {
		var list strings.Builder
		list.WriteString(`<details class="tg-doc-meta-paths"><summary>`)
		list.WriteString(fmt.Sprintf("Затрагивает путей: %d", len(meta.OwnedPaths)))
		list.WriteString(`</summary><ul>`)
		for _, p := range meta.OwnedPaths {
			list.WriteString(`<li><code>` + stdhtml.EscapeString(p) + `</code></li>`)
		}
		list.WriteString(`</ul></details>`)
		parts = append(parts, list.String())
	}
	if len(parts) == 0 {
		return ""
	}
	return template.HTML(`<div class="tg-doc-meta-strip">` + strings.Join(parts, `<span class="tg-sep">·</span>`) + `</div>`)
}

func injectMetaStripAfterHeading(rendered, metaHTML template.HTML) template.HTML {
	s := string(rendered)
	if idx := strings.Index(s, "</h2>"); idx >= 0 {
		pos := idx + len("</h2>")
		return template.HTML(s[:pos] + "\n" + string(metaHTML) + s[pos:])
	}
	return template.HTML(string(metaHTML) + "\n" + s)
}
