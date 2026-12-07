package store

import (
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

// ExtractDeterministicTiers строит детерминированные уровни L0 (Abstract) и L1 (Overview)
// из заголовка, Markdown-тела и TOC, используемые при ингесте и как fallback при недоступности OpenViking.
func ExtractDeterministicTiers(title, body string, toc []contracts.TOCEntry) (abstractL0, overviewL1 string) {
	cleanTitle := strings.TrimSpace(title)
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")

	var firstPara strings.Builder
	var headings []string
	inCode := false
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "```") {
			inCode = !inCode
			continue
		}
		if inCode {
			continue
		}
		if strings.HasPrefix(line, "#") {
			h := strings.TrimSpace(strings.TrimLeft(line, "#"))
			if h != "" && !strings.EqualFold(h, cleanTitle) && len(headings) < 12 {
				headings = append(headings, h)
			}
			continue
		}
		if line == "" {
			if firstPara.Len() > 0 {
				break
			}
			continue
		}
		if strings.HasPrefix(line, "---") || strings.HasPrefix(line, "|") {
			continue
		}
		if firstPara.Len() > 0 {
			firstPara.WriteByte(' ')
		}
		firstPara.WriteString(strings.TrimLeft(line, "-* "))
		if len([]rune(firstPara.String())) >= 220 {
			break
		}
	}

	summary := strings.TrimSpace(firstPara.String())
	if summary == "" {
		summary = cleanTitle
	} else if cleanTitle != "" && !strings.HasPrefix(strings.ToLower(summary), strings.ToLower(cleanTitle)) {
		summary = cleanTitle + ": " + summary
	}
	abstractL0 = truncateRunes(summary, 240)

	var l1 strings.Builder
	if cleanTitle != "" {
		l1.WriteString("# ")
		l1.WriteString(cleanTitle)
		l1.WriteString("\n\n")
	}
	if abstractL0 != "" {
		l1.WriteString(abstractL0)
		l1.WriteString("\n")
	}
	if len(toc) > 0 {
		l1.WriteString("\n## Разделы\n")
		for i, entry := range toc {
			if i >= 12 {
				break
			}
			if h := strings.TrimSpace(entry.Title); h != "" {
				l1.WriteString("- ")
				l1.WriteString(h)
				l1.WriteByte('\n')
			}
		}
	} else if len(headings) > 0 {
		l1.WriteString("\n## Разделы\n")
		for _, h := range headings {
			l1.WriteString("- ")
			l1.WriteString(h)
			l1.WriteByte('\n')
		}
	}
	overviewL1 = truncateRunes(strings.TrimSpace(l1.String()), 1600)
	return abstractL0, overviewL1
}

func truncateRunes(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	if maxRunes <= 3 {
		return string(r[:maxRunes])
	}
	return strings.TrimSpace(string(r[:maxRunes-3])) + "..."
}
