package api

import (
	"fmt"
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
func splitActionPageDocumentSections(bodyMarkdown string) (template.HTML, []actionPageDocSectionView, []tocHeadingView, error) {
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
	introRaw := strings.TrimSpace(strings.Join(lines[:introEnd], "\n"))
	if introRaw != "" {
		rendered, introTOC, err := renderEditorialMarkdownWithSeen(introRaw, seenIDs)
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
		rendered, secTOC, err := renderEditorialMarkdownWithSeen(secRaw, seenIDs)
		if err != nil {
			return "", nil, nil, err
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
		if idx := strings.Index(clean, ":"); idx >= 0 {
			rel := strings.TrimSpace(clean[idx+1:])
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
