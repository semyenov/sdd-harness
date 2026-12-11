package contextpack

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/sdd-harness/sdd-harness/internal/openviking"
)

const (
	Layer0MaxRatio          = 0.15
	Layer1MaxRatio          = 0.20
	Layer2MaxRatio          = 0.45
	Layer3MaxRatio          = 0.20
	minLayeredTruncateBytes = 128
)

// LayerBudgets holds hard upper bounds (in bytes/tokens) for the 4-layer ContextPack.
type LayerBudgets struct {
	Total int
	L0    int
	L1    int
	L2    int
	L3    int
}

// ComputeLayerBudgets computes the 4-layer quotas: L0 <= 15%, L1 <= 20%, L2 <= 45%, L3 <= 20%.
func ComputeLayerBudgets(total int) LayerBudgets {
	if total <= 0 {
		return LayerBudgets{}
	}
	return LayerBudgets{
		Total: total,
		L0:    int(float64(total) * Layer0MaxRatio),
		L1:    int(float64(total) * Layer1MaxRatio),
		L2:    int(float64(total) * Layer2MaxRatio),
		L3:    int(float64(total) * Layer3MaxRatio),
	}
}

// GraphNode represents a node in the L1 dependency graph.
type GraphNode struct {
	ID        string
	ProjectID string
	URI       string
}

// ExpandL1Neighbors traverses 1-hop (depth=1) neighbors strictly within projectID using a visited set.
func ExpandL1Neighbors(projectID, startID string, adjacency map[string][]GraphNode) []GraphNode {
	normProj := strings.ToLower(strings.TrimSpace(projectID))
	if normProj == "" || strings.TrimSpace(startID) == "" {
		return nil
	}
	visited := map[string]bool{
		startID: true,
	}
	var out []GraphNode
	for _, neighbor := range adjacency[startID] {
		if neighbor.ID == "" || visited[neighbor.ID] {
			continue
		}
		if strings.ToLower(strings.TrimSpace(neighbor.ProjectID)) != normProj {
			continue
		}
		visited[neighbor.ID] = true
		out = append(out, neighbor)
	}
	return out
}

func hasASCIIControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// ProjectScopedTargetURIs validates every TargetURI via openviking.ValidateResourceURI
// and ensures it is strictly scoped under viking://resources/projects/<project_id>/.
func ProjectScopedTargetURIs(projectID string, requested []string) []string {
	trimmedProj := strings.Trim(strings.TrimSpace(projectID), "/")
	prefix := openviking.ProjectPrefixURI(projectID)
	if strings.Contains(trimmedProj, "/") || hasASCIIControl(trimmedProj) {
		prefix = openviking.ProjectPrefixURI("default")
	} else if _, err := openviking.ValidateResourceURI(prefix); err != nil {
		prefix = openviking.ProjectPrefixURI("default")
	}
	prefixTrimmed := strings.TrimRight(prefix, "/")
	var out []string
	seen := make(map[string]bool)
	for _, raw := range requested {
		u := strings.Trim(raw, " ")
		if u == "" || hasASCIIControl(u) || strings.HasSuffix(u, "//") {
			continue
		}
		clean, err := openviking.ValidateResourceURI(u)
		if err != nil {
			continue
		}
		if clean != prefixTrimmed && !strings.HasPrefix(clean, prefix) {
			continue
		}
		normalized := clean
		if strings.HasSuffix(u, "/") {
			normalized += "/"
		}
		if !seen[normalized] {
			seen[normalized] = true
			out = append(out, normalized)
		}
	}
	if len(out) == 0 {
		return []string{prefix}
	}
	return out
}

// LayeredPackResult holds the assembled 4-layer ContextPack output with per-layer usage.
type LayeredPackResult struct {
	ArchitectureOverview string
	L0                   []MaterialItem
	L1                   []MaterialItem
	L2                   []MaterialItem
	L3                   []MaterialItem
	UsedL0               int
	UsedL1               int
	UsedL2               int
	UsedL3               int
}

// ApplyLayeredBudget enforces L0 <= 15% (reserving ArchitectureOverview first),
// L1 <= 20%, L2 <= 45%, and L3 <= 20% while ordering candidates by uShapePriority.
func ApplyLayeredBudget(totalBudget int, archOverview string, l0, l1, l2, l3 []MaterialItem) LayeredPackResult {
	budgets := ComputeLayerBudgets(totalBudget)
	res := LayeredPackResult{}

	// Reserve ArchitectureOverview inside L0 first.
	if archOverview != "" && budgets.L0 > 0 {
		if len(archOverview) <= budgets.L0 {
			res.ArchitectureOverview = archOverview
		} else {
			cut := budgets.L0
			for cut > 0 && !utf8.RuneStart(archOverview[cut]) {
				cut--
			}
			res.ArchitectureOverview = archOverview[:cut]
		}
		res.UsedL0 += len(res.ArchitectureOverview)
	}

	res.L0, res.UsedL0 = fillLayer(l0, budgets.L0-res.UsedL0, res.UsedL0)
	res.L1, res.UsedL1 = fillLayer(l1, budgets.L1, 0)
	res.L2, res.UsedL2 = fillLayer(l2, budgets.L2, 0)
	res.L3, res.UsedL3 = fillLayer(l3, budgets.L3, 0)
	return res
}

func fillLayer(items []MaterialItem, remaining, alreadyUsed int) ([]MaterialItem, int) {
	if remaining <= 0 || len(items) == 0 {
		return nil, alreadyUsed
	}
	ranked := make([]MaterialItem, len(items))
	copy(ranked, items)
	sort.SliceStable(ranked, func(i, j int) bool {
		pi, pj := uShapePriority(ranked[i]), uShapePriority(ranked[j])
		if pi != pj {
			return pi > pj
		}
		return ranked[i].Score > ranked[j].Score
	})
	var out []MaterialItem
	used := alreadyUsed
	for _, it := range ranked {
		fitted, sz, ok := fitMaterialToLayer(it, remaining)
		if !ok {
			continue
		}
		out = append(out, fitted)
		remaining -= sz
		used += sz
	}
	return out, used
}

func fitMaterialToLayer(it MaterialItem, remaining int) (MaterialItem, int, bool) {
	if remaining <= 0 {
		return MaterialItem{}, 0, false
	}
	if it.BodyText != "" && len(it.BodyText) <= remaining {
		return it, len(it.BodyText), true
	}
	isL0 := strings.EqualFold(strings.TrimSpace(it.Tier), "l0")
	if !isL0 && it.Overview != "" && len(it.Overview) <= remaining {
		it.BodyText = it.Overview
		it.Tier = "l1"
		it.Truncated = false
		return it, len(it.BodyText), true
	}
	if it.Abstract != "" && len(it.Abstract) <= remaining {
		it.BodyText = it.Abstract
		it.Tier = "l0"
		it.Truncated = false
		return it, len(it.BodyText), true
	}
	if remaining < minLayeredTruncateBytes {
		return MaterialItem{}, 0, false
	}
	switch {
	case it.Abstract != "":
		it.BodyText = truncateUTF8(it.Abstract, remaining)
		it.Tier = "l0"
	case !isL0 && it.Overview != "":
		it.BodyText = truncateUTF8(it.Overview, remaining)
		it.Tier = "l1"
	case it.BodyText != "":
		it.BodyText = truncateUTF8(it.BodyText, remaining)
		if it.Tier == "" {
			it.Tier = "l2"
		}
	default:
		return MaterialItem{}, 0, false
	}
	it.Truncated = true
	return it, len(it.BodyText), true
}
