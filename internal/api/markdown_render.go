package api

import (
	"html/template"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/web"
)

type tocHeadingView = web.TOCHeading

var safeMarkdown = web.DefaultMarkdown()

func renderSafeMarkdown(src string) (template.HTML, error) {
	return web.RenderMarkdown(src)
}

func renderEditorialMarkdown(src string) (template.HTML, []tocHeadingView, error) {
	return web.RenderEditorialMarkdown(src)
}

func renderEditorialMarkdownWithSeen(src string, seenIDs map[string]bool) (template.HTML, []tocHeadingView, error) {
	return web.RenderEditorialMarkdownWithSeen(src, seenIDs)
}

func uniqueHeadingID(label string, seen map[string]bool) string {
	return web.UniqueHeadingID(label, seen)
}

func stripMarkdownSnippetNoise(src string) string {
	return web.StripMarkdownSnippetNoise(src)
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
