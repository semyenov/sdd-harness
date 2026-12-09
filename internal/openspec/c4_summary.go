package openspec

import (
	"fmt"
	"sort"
	"strings"
)

// RenderC4L0Summary renders a compact deterministic C4 L0 summary (~80-120 tokens)
// covering C1 system context and the list of C2 containers with their exposed contracts.
func RenderC4L0Summary(m *ArchitectureManifest) string {
	if m == nil {
		return ""
	}
	sysName := firstNonEmpty(m.C1.System, m.DisplayName, m.RepoID)
	meta := formatKindStack(m.Kind, m.Stack)
	repoID := strings.TrimSpace(m.RepoID)

	var b strings.Builder
	b.WriteString("C4 L0: ")
	b.WriteString(sysName)
	var headerDetails []string
	if repoID != "" && !strings.EqualFold(repoID, sysName) {
		headerDetails = append(headerDetails, repoID)
	}
	if meta != "" {
		headerDetails = append(headerDetails, meta)
	}
	if len(headerDetails) > 0 {
		fmt.Fprintf(&b, " (%s)", strings.Join(headerDetails, ", "))
	}

	if actors := sortedUniqueTrimmed(m.C1.ExternalActors); len(actors) > 0 {
		fmt.Fprintf(&b, "\nActors: %s", strings.Join(actors, ", "))
	}
	if extSys := sortedUniqueTrimmed(m.C1.ExternalSystems); len(extSys) > 0 {
		fmt.Fprintf(&b, "\nExternal: %s", strings.Join(extSys, ", "))
	}
	if repoExposes := formatSortedExposes(m.Exposes); len(repoExposes) > 0 {
		fmt.Fprintf(&b, "\nExposes: %s", strings.Join(repoExposes, ", "))
	}
	if len(m.Containers) > 0 {
		containers := append([]C2Container(nil), m.Containers...)
		sort.Slice(containers, func(i, j int) bool {
			return strings.TrimSpace(containers[i].ID) < strings.TrimSpace(containers[j].ID)
		})
		b.WriteString("\nContainers:")
		for _, c2 := range containers {
			id := strings.TrimSpace(c2.ID)
			if id == "" {
				continue
			}
			cMeta := formatKindStack(c2.Kind, c2.Stack)
			if cMeta != "" {
				fmt.Fprintf(&b, "\n- %s (%s)", id, cMeta)
			} else {
				fmt.Fprintf(&b, "\n- %s", id)
			}
			if exposes := formatSortedExposes(c2.Exposes); len(exposes) > 0 {
				fmt.Fprintf(&b, " exposes: %s", strings.Join(exposes, ", "))
			}
		}
	}
	return b.String()
}

// RenderC4L1Overview renders a deterministic C4 L1 architectural overview (~300-500 tokens)
// covering C2 container contracts (exposes/depends_on) and C3 component import boundaries.
func RenderC4L1Overview(m *ArchitectureManifest) string {
	if m == nil {
		return ""
	}
	sysName := firstNonEmpty(m.C1.System, m.DisplayName, m.RepoID)
	meta := formatKindStack(m.Kind, m.Stack)
	repoID := strings.TrimSpace(m.RepoID)

	var b strings.Builder
	b.WriteString("C4 L1: ")
	b.WriteString(sysName)
	var headerDetails []string
	if repoID != "" && !strings.EqualFold(repoID, sysName) {
		headerDetails = append(headerDetails, repoID)
	}
	if meta != "" {
		headerDetails = append(headerDetails, meta)
	}
	if len(headerDetails) > 0 {
		fmt.Fprintf(&b, " (%s)", strings.Join(headerDetails, ", "))
	}

	repoExposes := formatSortedExposes(m.Exposes)
	repoDeps := formatSortedContractPins(m.DependsOn)
	if len(repoExposes) > 0 || len(repoDeps) > 0 {
		b.WriteString("\nRepo Contracts:")
		if len(repoExposes) > 0 {
			fmt.Fprintf(&b, " exposes=[%s]", strings.Join(repoExposes, ", "))
		}
		if len(repoDeps) > 0 {
			fmt.Fprintf(&b, " depends_on=[%s]", strings.Join(repoDeps, ", "))
		}
	}

	if len(m.Containers) > 0 {
		containers := append([]C2Container(nil), m.Containers...)
		sort.Slice(containers, func(i, j int) bool {
			return strings.TrimSpace(containers[i].ID) < strings.TrimSpace(containers[j].ID)
		})
		b.WriteString("\nC2 Containers:")
		for _, c2 := range containers {
			id := strings.TrimSpace(c2.ID)
			if id == "" {
				continue
			}
			cMeta := formatKindStack(c2.Kind, c2.Stack)
			if cMeta != "" {
				fmt.Fprintf(&b, "\n- %s (%s)", id, cMeta)
			} else {
				fmt.Fprintf(&b, "\n- %s", id)
			}
			if exposes := formatSortedExposes(c2.Exposes); len(exposes) > 0 {
				fmt.Fprintf(&b, " exposes=[%s]", strings.Join(exposes, ", "))
			}
			if deps := formatSortedContractPins(c2.DependsOn); len(deps) > 0 {
				fmt.Fprintf(&b, " depends_on=[%s]", strings.Join(deps, ", "))
			}
		}
	}

	if len(m.Components) > 0 {
		components := append([]C3Component(nil), m.Components...)
		sort.Slice(components, func(i, j int) bool {
			return strings.TrimSpace(components[i].ID) < strings.TrimSpace(components[j].ID)
		})
		b.WriteString("\nC3 Components:")
		for _, c3 := range components {
			id := strings.TrimSpace(c3.ID)
			if id == "" {
				continue
			}
			pkgs := sortedUniqueTrimmed(c3.Packages)
			allowed := sortedUniqueTrimmed(c3.AllowedImports)
			fmt.Fprintf(&b, "\n- %s: pkgs=[%s] allowed=[%s]", id, strings.Join(pkgs, ", "), strings.Join(allowed, ", "))
			if c3.StdlibOnly {
				b.WriteString(" stdlib_only")
			}
		}
	}

	return b.String()
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return "unknown"
}

func formatKindStack(kind, stack string) string {
	k := strings.TrimSpace(kind)
	s := strings.TrimSpace(stack)
	switch {
	case k != "" && s != "":
		return k + "/" + s
	case k != "":
		return k
	case s != "":
		return s
	default:
		return ""
	}
}

func sortedUniqueTrimmed(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func formatSortedExposes(exposes []ContractExpose) []string {
	if len(exposes) == 0 {
		return nil
	}
	cp := append([]ContractExpose(nil), exposes...)
	sort.Slice(cp, func(i, j int) bool {
		si, sj := strings.TrimSpace(cp[i].Slug), strings.TrimSpace(cp[j].Slug)
		if si != sj {
			return si < sj
		}
		return strings.TrimSpace(cp[i].Kind) < strings.TrimSpace(cp[j].Kind)
	})
	seen := make(map[string]struct{}, len(cp))
	out := make([]string, 0, len(cp))
	for _, ex := range cp {
		slug := strings.TrimSpace(ex.Slug)
		if slug == "" {
			continue
		}
		kind := strings.TrimSpace(ex.Kind)
		label := slug
		if kind != "" {
			label = fmt.Sprintf("%s (%s)", slug, kind)
		}
		if _, ok := seen[label]; ok {
			continue
		}
		seen[label] = struct{}{}
		out = append(out, label)
	}
	return out
}

func formatSortedContractPins(pins []ContractPin) []string {
	if len(pins) == 0 {
		return nil
	}
	cp := append([]ContractPin(nil), pins...)
	sort.Slice(cp, func(i, j int) bool {
		pi := strings.ToLower(strings.TrimSpace(cp[i].ProviderRepoID))
		pj := strings.ToLower(strings.TrimSpace(cp[j].ProviderRepoID))
		if pi != pj {
			return pi < pj
		}
		return strings.TrimSpace(cp[i].ContractSlug) < strings.TrimSpace(cp[j].ContractSlug)
	})
	seen := make(map[string]struct{}, len(cp))
	out := make([]string, 0, len(cp))
	for _, p := range cp {
		prov := strings.ToLower(strings.TrimSpace(p.ProviderRepoID))
		slug := strings.TrimSpace(p.ContractSlug)
		if prov == "" || slug == "" {
			continue
		}
		label := prov + ":" + slug
		if _, ok := seen[label]; ok {
			continue
		}
		seen[label] = struct{}{}
		out = append(out, label)
	}
	return out
}
