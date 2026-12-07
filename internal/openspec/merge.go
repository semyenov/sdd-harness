package openspec

import (
	"fmt"
	"path"
	"strings"
)

// MergeSpecResult описывает результат семантического 3-way слияния базовой спецификации OpenSpec.
type MergeSpecResult struct {
	Merged          string   `json:"merged"`
	Clean           bool     `json:"clean"`
	Conflicts       []string `json:"conflicts,omitempty"`
	AddedFromOurs   []string `json:"added_from_ours,omitempty"`
	AddedFromTheirs []string `json:"added_from_theirs,omitempty"`
}

type parsedBaselineSpec struct {
	heading  string
	preamble string
	reqs     []reqBlock
	byKey    map[string]reqBlock
}

// ParseBaselineSpecCapability проверяет, что относительный путь имеет строгий вид
// openspec/specs/<capability>/spec.md, и возвращает имя capability.
func ParseBaselineSpecCapability(relSlash string) (string, bool) {
	p := strings.TrimPrefix(path.Clean(strings.ReplaceAll(strings.TrimSpace(relSlash), "\\", "/")), "./")
	const prefix = "openspec/specs/"
	const suffix = "/spec.md"
	if !strings.HasPrefix(p, prefix) || !strings.HasSuffix(p, suffix) {
		return "", false
	}
	capName := strings.TrimSuffix(strings.TrimPrefix(p, prefix), suffix)
	if capName == "" || strings.Contains(capName, "/") || capName == "." || capName == ".." {
		return "", false
	}
	return capName, true
}

func parseBaselineSpecDoc(content string) parsedBaselineSpec {
	var heading string
	hasHeading := false
	var preambleLines []string
	var reqs []reqBlock
	if strings.TrimSpace(content) != "" {
		applySpecSections(&heading, &hasHeading, &preambleLines, &reqs, content, true)
	}
	byKey := make(map[string]reqBlock, len(reqs))
	for _, r := range reqs {
		byKey[r.Key] = r
	}
	return parsedBaselineSpec{
		heading:  strings.TrimSpace(heading),
		preamble: normalizeSpecBlock(strings.Join(preambleLines, "\n")),
		reqs:     reqs,
		byKey:    byKey,
	}
}

func normalizeSpecBlock(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
}

func mergeThreeWayText(base, ours, theirs string) (string, bool) {
	if ours == theirs {
		return ours, true
	}
	if ours == base {
		return theirs, true
	}
	if theirs == base {
		return ours, true
	}
	return "", false
}

// MergeBaselineSpec3Way выполняет детерминированное семантическое 3-way слияние
// базовой спецификации openspec/specs/<capName>/spec.md по блокам `### Requirement:`.
func MergeBaselineSpec3Way(base, ours, theirs, capName string) (MergeSpecResult, error) {
	capName = strings.TrimSpace(capName)
	if capName == "" {
		return MergeSpecResult{}, fmt.Errorf("capability name is required")
	}

	baseNorm := normalizeSpecBlock(base)
	oursNorm := normalizeSpecBlock(ours)
	theirsNorm := normalizeSpecBlock(theirs)
	if baseNorm != "" && (oursNorm == "" || theirsNorm == "") {
		switch {
		case oursNorm == "" && theirsNorm != "" && theirsNorm != baseNorm:
			return MergeSpecResult{
				Clean:     false,
				Conflicts: []string{"file deleted in ours vs modified in theirs"},
			}, nil
		case theirsNorm == "" && oursNorm != "" && oursNorm != baseNorm:
			return MergeSpecResult{
				Clean:     false,
				Conflicts: []string{"file deleted in theirs vs modified in ours"},
			}, nil
		default:
			return MergeSpecResult{
				Clean:     false,
				Conflicts: []string{"file deleted"},
			}, nil
		}
	}

	baseDoc := parseBaselineSpecDoc(base)
	oursDoc := parseBaselineSpecDoc(ours)
	theirsDoc := parseBaselineSpecDoc(theirs)

	var conflicts []string
	var addedOurs []string
	var addedTheirs []string

	mergedHeading, ok := mergeThreeWayText(baseDoc.heading, oursDoc.heading, theirsDoc.heading)
	if !ok {
		conflicts = append(conflicts, "heading")
	}
	if mergedHeading == "" {
		mergedHeading = fmt.Sprintf("# Capability: %s", capName)
	}

	mergedPreamble, ok := mergeThreeWayText(baseDoc.preamble, oursDoc.preamble, theirsDoc.preamble)
	if !ok {
		conflicts = append(conflicts, "preamble")
	}

	var mergedReqs []reqBlock
	seen := make(map[string]bool, len(oursDoc.reqs)+len(theirsDoc.reqs)+len(baseDoc.reqs))

	// 1. Уцелевшие и добавленные требования в порядке ours.
	for _, oReq := range oursDoc.reqs {
		seen[oReq.Key] = true
		bReq, inBase := baseDoc.byKey[oReq.Key]
		tReq, inTheirs := theirsDoc.byKey[oReq.Key]

		oBody := normalizeSpecBlock(oReq.Body)
		if inBase {
			bBody := normalizeSpecBlock(bReq.Body)
			if !inTheirs {
				// Удалено в theirs: допускаем удаление, только если ours не менял блок.
				if oBody != bBody {
					conflicts = append(conflicts, oReq.Title)
				}
				continue
			}
			tBody := normalizeSpecBlock(tReq.Body)
			switch {
			case oBody == tBody:
				mergedReqs = append(mergedReqs, oReq)
			case oBody == bBody:
				mergedReqs = append(mergedReqs, tReq)
			case tBody == bBody:
				mergedReqs = append(mergedReqs, oReq)
			default:
				conflicts = append(conflicts, oReq.Title)
			}
			continue
		}

		// Отсутствует в base: добавлено в ours (и, возможно, в theirs).
		if !inTheirs {
			mergedReqs = append(mergedReqs, oReq)
			addedOurs = append(addedOurs, oReq.Title)
			continue
		}
		tBody := normalizeSpecBlock(tReq.Body)
		if oBody == tBody {
			mergedReqs = append(mergedReqs, oReq)
		} else {
			conflicts = append(conflicts, oReq.Title)
		}
	}

	// 2. Требования из base, удаленные в ours.
	for _, bReq := range baseDoc.reqs {
		if seen[bReq.Key] {
			continue
		}
		seen[bReq.Key] = true
		tReq, inTheirs := theirsDoc.byKey[bReq.Key]
		if !inTheirs {
			// Удалено обеими сторонами.
			continue
		}
		if normalizeSpecBlock(tReq.Body) != normalizeSpecBlock(bReq.Body) {
			conflicts = append(conflicts, bReq.Title)
		}
	}

	// 3. Требования, добавленные только в theirs (в их порядке из theirs).
	for _, tReq := range theirsDoc.reqs {
		if seen[tReq.Key] {
			continue
		}
		seen[tReq.Key] = true
		mergedReqs = append(mergedReqs, tReq)
		addedTheirs = append(addedTheirs, tReq.Title)
	}

	if len(conflicts) > 0 {
		return MergeSpecResult{
			Clean:           false,
			Conflicts:       conflicts,
			AddedFromOurs:   addedOurs,
			AddedFromTheirs: addedTheirs,
		}, nil
	}

	var out strings.Builder
	out.WriteString(strings.TrimSpace(mergedHeading))
	if mergedPreamble != "" {
		out.WriteString("\n\n")
		out.WriteString(mergedPreamble)
	}
	out.WriteString("\n\n## Requirements\n")
	for _, r := range mergedReqs {
		out.WriteString("\n")
		out.WriteString(strings.TrimSpace(r.Body))
		out.WriteString("\n")
	}
	merged := out.String()

	specPath := "openspec/specs/" + capName + "/spec.md"
	if issues := ValidateSpecMarkdown(specPath, merged, false); len(issues) > 0 {
		return MergeSpecResult{
			Merged:          merged,
			Clean:           false,
			Conflicts:       []string{fmt.Sprintf("openspec validation: %s", issues[0].Message)},
			AddedFromOurs:   addedOurs,
			AddedFromTheirs: addedTheirs,
		}, nil
	}

	return MergeSpecResult{
		Merged:          merged,
		Clean:           true,
		AddedFromOurs:   addedOurs,
		AddedFromTheirs: addedTheirs,
	}, nil
}
