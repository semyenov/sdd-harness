package contextpack

import (
	"context"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func OrderUShaped(items []MaterialItem) []MaterialItem {
	n := len(items)
	if n == 0 {
		return nil
	}
	ranked := make([]MaterialItem, n)
	copy(ranked, items)
	if n <= 2 {
		return ranked
	}

	sort.SliceStable(ranked, func(i, j int) bool {
		pi, pj := uShapePriority(ranked[i]), uShapePriority(ranked[j])
		if pi != pj {
			return pi > pj
		}
		if ranked[i].Score != ranked[j].Score {
			return ranked[i].Score > ranked[j].Score
		}
		return false
	})

	out := make([]MaterialItem, n)
	left, right := 0, n-1
	for i, item := range ranked {
		if i%2 == 0 {
			out[left] = item
			left++
		} else {
			out[right] = item
			right--
		}
	}
	return out
}

func trustLevelWeight(trustLevel string) int {
	switch strings.ToLower(strings.TrimSpace(trustLevel)) {
	case "canonical":
		return 300
	case "task_evidence":
		return 200
	case "external_evidence":
		return 100
	default:
		return 0
	}
}

func uShapePriority(item MaterialItem) int {
	trustW := trustLevelWeight(item.TrustLevel)
	tierW := 0
	switch strings.ToLower(strings.TrimSpace(item.Tier)) {
	case "l2":
		tierW = 3
	case "l1":
		tierW = 2
	case "l0":
		tierW = 1
	}

	reason := strings.ToLower(strings.TrimSpace(item.Reason))
	if reason == "pinned" {
		return trustW + 40 + tierW
	}
	if tierW == 1 {
		// Lower-priority L0 summaries are grouped at the bottom of the ranked list
		// so they land in the middle of the U-shaped output.
		switch reason {
		case "team_decision":
			return trustW + 13
		case "hybrid", "fts", "semantic":
			return trustW + 12
		case "related":
			return trustW + 11
		default:
			return trustW + 10
		}
	}

	switch reason {
	case "team_decision":
		return trustW + 30 + tierW
	case "hybrid", "fts", "semantic":
		return trustW + 20 + tierW
	case "related":
		return trustW + 15 + tierW
	default:
		return trustW + tierW
	}
}

func normalizeTier(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "l0", "l1", "l2":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "auto"
	}
}

func preferMaterial(cur, prev store.MaterialRecord) bool {
	curCanonical := strings.Contains(cur.ExternalKey, ":openspec/specs/")
	prevCanonical := strings.Contains(prev.ExternalKey, ":openspec/specs/")
	if curCanonical != prevCanonical {
		return curCanonical
	}
	if !cur.UpdatedAt.Equal(prev.UpdatedAt) {
		return cur.UpdatedAt.After(prev.UpdatedAt)
	}
	return cur.VikingURI < prev.VikingURI
}

func sortMaterialsDeterministic(list []store.MaterialRecord) {
	sort.Slice(list, func(i, j int) bool {
		return preferMaterial(list[i], list[j])
	})
}

func matchesTargetURIs(uri string, targets []string) bool {
	if len(targets) == 0 {
		return true
	}
	for _, t := range targets {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if uri == t || strings.HasPrefix(uri, strings.TrimRight(t, "/")+"/") {
			return true
		}
	}
	return false
}

func selectTieredBody(
	ctx context.Context,
	m store.MaterialRecord,
	ov openviking.Publisher,
	requestedTier string,
	remaining int,
	maxBytes int,
	existingCount int,
	isPinned bool,
	historicalPin bool,
) (body, actualTier, l0, l1 string, truncated, ok bool) {
	// Для закрепленной старой ревизии сохраняем точный текст этой ревизии без подмены live-L0/L1.
	if historicalPin {
		b := m.BodyText
		if len(b) > remaining {
			if remaining < 128 {
				return "", "", "", "", false, false
			}
			return truncateUTF8(b, remaining), "l2", "", "", true, true
		}
		return b, "l2", "", "", false, true
	}

	l0 = strings.TrimSpace(m.AbstractL0)
	l1 = strings.TrimSpace(m.OverviewL1)
	if l0 == "" || l1 == "" {
		detL0, detL1 := store.ExtractDeterministicTiers(m.Title, m.BodyText, m.TOC)
		if l0 == "" {
			l0 = detL0
		}
		if l1 == "" {
			l1 = detL1
		}
	}
	// Best-effort догрузка L0/L1 из OpenViking только если кэш пуст.
	if ov != nil && (m.AbstractL0 == "" || m.OverviewL1 == "") {
		if reader, okReader := ov.(openviking.TieredReader); okReader {
			if m.AbstractL0 == "" {
				tCtx, cancel := context.WithTimeout(ctx, tierLookupTimeout)
				if ovL0, err := reader.Abstract(tCtx, m.VikingURI); err == nil && strings.TrimSpace(ovL0) != "" {
					l0 = strings.TrimSpace(ovL0)
				}
				cancel()
			}
			if m.OverviewL1 == "" && (requestedTier == "l1" || requestedTier == "auto") {
				tCtx, cancel := context.WithTimeout(ctx, tierLookupTimeout)
				if ovL1, err := reader.Overview(tCtx, m.VikingURI); err == nil && strings.TrimSpace(ovL1) != "" {
					l1 = strings.TrimSpace(ovL1)
				}
				cancel()
			}
		}
	}

	l2 := m.BodyText
	switch requestedTier {
	case "l0":
		if l0 == "" {
			l0 = truncateUTF8(l2, min(remaining, 240))
		}
		if len(l0) <= remaining {
			return l0, "l0", l0, l1, false, true
		}
		if remaining < 128 {
			return "", "", l0, l1, false, false
		}
		return truncateUTF8(l0, remaining), "l0", l0, l1, true, true
	case "l1":
		if l1 != "" && len(l1) <= remaining {
			return l1, "l1", l0, l1, false, true
		}
		if l0 != "" && len(l0) <= remaining {
			return l0, "l0", l0, l1, false, true
		}
		if remaining < 128 {
			return "", "", l0, l1, false, false
		}
		return truncateUTF8(l1, remaining), "l1", l0, l1, true, true
	case "l2":
		if len(l2) <= remaining {
			return l2, "l2", l0, l1, false, true
		}
		if remaining < 128 {
			return "", "", l0, l1, false, false
		}
		return truncateUTF8(l2, remaining), "l2", l0, l1, true, true
	default: // auto: L2 -> L1 -> L0
		// Не-pinned документ не должен единолично сжирать >40% общего бюджета (кроме первого элемента),
		// если доступен компактный L1/L0.
		softCap := remaining
		if !isPinned && existingCount > 0 && maxBytes > 2048 {
			if cap40 := (maxBytes * 2) / 5; cap40 < softCap {
				softCap = cap40
			}
		}
		if len(l2) <= softCap {
			return l2, "l2", l0, l1, false, true
		}
		if l1 != "" && len(l1) <= remaining {
			return l1, "l1", l0, l1, false, true
		}
		if l0 != "" && len(l0) <= remaining {
			return l0, "l0", l0, l1, false, true
		}
		if isPinned && remaining >= 128 {
			return truncateUTF8(l2, remaining), "l2", l0, l1, true, true
		}
		if remaining >= 128 && l0 != "" {
			return truncateUTF8(l0, remaining), "l0", l0, l1, true, true
		}
		return "", "", l0, l1, false, false
	}
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	const suffix = "\n\n... (truncated to context budget)\n"
	limit := maxBytes - len(suffix)
	withSuffix := true
	if limit <= 0 {
		limit = maxBytes
		withSuffix = false
	}
	if limit > len(s) {
		limit = len(s)
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	if withSuffix {
		return s[:limit] + suffix
	}
	return s[:limit]
}

func classifyTrustLevel(m store.MaterialRecord, reason string) string {
	uriLower := strings.ToLower(strings.TrimSpace(m.VikingURI))
	keyLower := strings.ToLower(strings.TrimSpace(m.ExternalKey))

	if strings.Contains(keyLower, ":openspec/specs/") ||
		strings.Contains(uriLower, "/specs/") ||
		strings.Contains(uriLower, "/platform/") ||
		strings.Contains(uriLower, "/adr/") {
		return "canonical"
	}

	if strings.Contains(uriLower, "/external/") || strings.HasPrefix(keyLower, "external:") {
		return "external_evidence"
	}
	if m.Provenance != nil {
		if rawKind, ok := m.Provenance["kind"]; ok {
			if kind, ok := rawKind.(string); ok {
				switch strings.ToLower(strings.TrimSpace(kind)) {
				case "confluence", "jira", "owa", "achat", "external":
					return "external_evidence"
				}
			}
		}
	}

	_ = reason
	return "task_evidence"
}

func materialRepoName(m store.MaterialRecord) string {
	if m.Provenance != nil {
		for _, key := range []string{"repo_name", "repo_id", "repo"} {
			if raw, ok := m.Provenance[key]; ok {
				if s, ok := raw.(string); ok {
					if trimmed := strings.TrimSpace(s); trimmed != "" {
						return trimmed
					}
				}
			}
		}
	}
	return openviking.ExtractRepoFromPath(m.VikingURI)
}

func materialMatchesProject(m store.MaterialRecord, projectID string) bool {
	want := strings.TrimSpace(projectID)
	if want == "" {
		return true
	}
	if m.Provenance != nil {
		if raw, ok := m.Provenance["project_id"]; ok {
			if s, ok := raw.(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					return strings.EqualFold(trimmed, want)
				}
			}
		}
	}
	prefix := strings.ToLower(openviking.ProjectPrefixURI(want))
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(m.VikingURI)), prefix)
}

// materialMatchesRepo проверяет, допустим ли материал в скоупе указанного repoName.
// При пустом repoName допускаются все материалы; при заданном repoName допускаются
// материалы этого репозитория и общие материалы без привязки к чужому репозиторию.
func materialMatchesRepo(m store.MaterialRecord, repoName string) bool {
	want := strings.TrimSpace(repoName)
	if want == "" {
		return true
	}
	owner := materialRepoName(m)
	if owner == "" {
		return true
	}
	return strings.EqualFold(owner, want)
}
