package openspec

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

const (
	// ArchExportFormatStructurizr exports ArchitectureManifest to Structurizr DSL.
	ArchExportFormatStructurizr = "structurizr"
	// ArchExportFormatMermaid exports ArchitectureManifest to Mermaid C4Container diagram.
	ArchExportFormatMermaid = "mermaid"
)

// ExportArchitecture exports an ArchitectureManifest to the requested diagram format.
func ExportArchitecture(m *ArchitectureManifest, format string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case ArchExportFormatStructurizr:
		return ExportArchitectureStructurizr(m)
	case ArchExportFormatMermaid:
		return ExportArchitectureMermaid(m)
	default:
		return "", fmt.Errorf("unsupported export format %q (expected %q or %q)", format, ArchExportFormatStructurizr, ArchExportFormatMermaid)
	}
}

// ExportArchitectureStructurizr renders a deterministic Structurizr DSL workspace
// covering C1 external actors/systems, C2 containers, C3 components, relationships, and views.
func ExportArchitectureStructurizr(m *ArchitectureManifest) (string, error) {
	if m == nil {
		return "", errors.New("architecture manifest is nil")
	}

	sysName := firstNonEmpty(m.C1.System, m.DisplayName, m.RepoID)
	repoID := strings.TrimSpace(m.RepoID)
	sysID := "sys_" + sanitizeArchID(sysName)

	actors := sortedUniqueTrimmed(m.C1.ExternalActors)
	extSystems := sortedUniqueTrimmed(m.C1.ExternalSystems)

	containers := sortedContainers(m.Containers)
	components := sortedComponents(m.Components)

	var b strings.Builder
	fmt.Fprintf(&b, "workspace %q %q {\n", escapeDSLString(sysName), escapeDSLString(repoID))
	b.WriteString("    model {\n")

	for _, actor := range actors {
		fmt.Fprintf(&b, "        actor_%s = person %q\n", sanitizeArchID(actor), escapeDSLString(actor))
	}
	for _, ext := range extSystems {
		fmt.Fprintf(&b, "        ext_%s = softwareSystem %q {\n", sanitizeArchID(ext), escapeDSLString(ext))
		b.WriteString("            tags \"External\"\n")
		b.WriteString("        }\n")
	}

	// Collect external providers referenced via depends_on that are not already in extSystems.
	extProviders := collectExternalProviders(m, extSystems)
	for _, prov := range extProviders {
		fmt.Fprintf(&b, "        dep_%s = softwareSystem %q {\n", sanitizeArchID(prov), escapeDSLString(prov))
		b.WriteString("            tags \"External\"\n")
		b.WriteString("        }\n")
	}

	fmt.Fprintf(&b, "        %s = softwareSystem %q {\n", sysID, escapeDSLString(sysName))
	for _, c2 := range containers {
		tech := formatKindStack(c2.Kind, c2.Stack)
		desc := strings.TrimSpace(c2.Description)
		fmt.Fprintf(&b, "            c2_%s = container %q %q %q",
			sanitizeArchID(c2.ID), escapeDSLString(c2.ID), escapeDSLString(desc), escapeDSLString(tech))
		if len(c2.Exposes) > 0 {
			b.WriteString(" {\n")
			for _, exp := range formatSortedExposes(c2.Exposes) {
				fmt.Fprintf(&b, "                tags %q\n", escapeDSLString("exposes:"+exp))
			}
			b.WriteString("            }\n")
		} else {
			b.WriteString("\n")
		}
	}

	if len(components) > 0 {
		b.WriteString("            c2_components = container \"Components\" \"C3 component boundary container\" \"go\" {\n")
		for _, c3 := range components {
			desc := strings.TrimSpace(c3.Description)
			pkgs := strings.Join(sortedUniqueTrimmed(c3.Packages), ", ")
			fmt.Fprintf(&b, "                c3_%s = component %q %q %q\n",
				sanitizeArchID(c3.ID), escapeDSLString(c3.ID), escapeDSLString(desc), escapeDSLString(pkgs))
		}
		b.WriteString("            }\n")
	}
	b.WriteString("        }\n")

	// Relationships
	for _, actor := range actors {
		fmt.Fprintf(&b, "        actor_%s -> %s \"Uses\"\n", sanitizeArchID(actor), sysID)
	}
	for _, ext := range extSystems {
		fmt.Fprintf(&b, "        %s -> ext_%s \"Integrates with\"\n", sysID, sanitizeArchID(ext))
	}

	// Repo-level depends_on
	for _, pin := range sortedContractPins(m.DependsOn) {
		target := providerTargetID(pin.ProviderRepoID, extSystems)
		fmt.Fprintf(&b, "        %s -> %s %q\n", sysID, target, escapeDSLString("Depends on "+pin.ContractSlug))
	}
	// Container-level depends_on
	for _, c2 := range containers {
		for _, pin := range sortedContractPins(c2.DependsOn) {
			target := providerTargetID(pin.ProviderRepoID, extSystems)
			fmt.Fprintf(&b, "        c2_%s -> %s %q\n", sanitizeArchID(c2.ID), target, escapeDSLString("Depends on "+pin.ContractSlug))
		}
	}
	// Component allowed_imports
	compSet := make(map[string]bool, len(components))
	for _, c3 := range components {
		compSet[c3.ID] = true
	}
	for _, c3 := range components {
		for _, imp := range sortedUniqueTrimmed(c3.AllowedImports) {
			if compSet[imp] {
				fmt.Fprintf(&b, "        c3_%s -> c3_%s \"Imports\"\n", sanitizeArchID(c3.ID), sanitizeArchID(imp))
			}
		}
	}

	b.WriteString("    }\n")
	b.WriteString("    views {\n")
	fmt.Fprintf(&b, "        systemContext %s \"SystemContext\" {\n", sysID)
	b.WriteString("            include *\n")
	b.WriteString("            autoLayout\n")
	b.WriteString("        }\n")
	fmt.Fprintf(&b, "        container %s \"Containers\" {\n", sysID)
	b.WriteString("            include *\n")
	b.WriteString("            autoLayout\n")
	b.WriteString("        }\n")
	if len(components) > 0 {
		b.WriteString("        component c2_components \"Components\" {\n")
		b.WriteString("            include *\n")
		b.WriteString("            autoLayout\n")
		b.WriteString("        }\n")
	}
	b.WriteString("    }\n")
	b.WriteString("}\n")

	return b.String(), nil
}

// ExportArchitectureMermaid renders a deterministic Mermaid C4Container diagram
// covering C1 external actors, C1 external systems, C2 containers, and relationships.
func ExportArchitectureMermaid(m *ArchitectureManifest) (string, error) {
	if m == nil {
		return "", errors.New("architecture manifest is nil")
	}

	sysName := firstNonEmpty(m.C1.System, m.DisplayName, m.RepoID)
	repoID := strings.TrimSpace(m.RepoID)
	sysID := "sys_" + sanitizeArchID(sysName)

	actors := sortedUniqueTrimmed(m.C1.ExternalActors)
	extSystems := sortedUniqueTrimmed(m.C1.ExternalSystems)
	containers := sortedContainers(m.Containers)
	extProviders := collectExternalProviders(m, extSystems)

	var b strings.Builder
	b.WriteString("C4Container\n")
	if repoID != "" && !strings.EqualFold(repoID, sysName) {
		fmt.Fprintf(&b, "    title %s (%s)\n", escapeMermaidLabel(sysName), escapeMermaidLabel(repoID))
	} else {
		fmt.Fprintf(&b, "    title %s\n", escapeMermaidLabel(sysName))
	}

	for _, actor := range actors {
		fmt.Fprintf(&b, "    Person(actor_%s, %q)\n", sanitizeArchID(actor), escapeMermaidLabel(actor))
	}
	for _, ext := range extSystems {
		fmt.Fprintf(&b, "    System_Ext(ext_%s, %q)\n", sanitizeArchID(ext), escapeMermaidLabel(ext))
	}
	for _, prov := range extProviders {
		fmt.Fprintf(&b, "    System_Ext(dep_%s, %q)\n", sanitizeArchID(prov), escapeMermaidLabel(prov))
	}

	fmt.Fprintf(&b, "    System_Boundary(%s, %q) {\n", sysID, escapeMermaidLabel(sysName))
	for _, c2 := range containers {
		tech := formatKindStack(c2.Kind, c2.Stack)
		desc := strings.TrimSpace(c2.Description)
		fmt.Fprintf(&b, "        Container(c2_%s, %q, %q, %q)\n",
			sanitizeArchID(c2.ID), escapeMermaidLabel(c2.ID), escapeMermaidLabel(tech), escapeMermaidLabel(desc))
	}
	b.WriteString("    }\n")

	primaryTarget := sysID
	if len(containers) > 0 {
		primaryTarget = "c2_" + sanitizeArchID(containers[0].ID)
	}
	for _, actor := range actors {
		fmt.Fprintf(&b, "    Rel(actor_%s, %s, \"Uses\")\n", sanitizeArchID(actor), primaryTarget)
	}
	for _, ext := range extSystems {
		fmt.Fprintf(&b, "    Rel(%s, ext_%s, \"Integrates with\")\n", primaryTarget, sanitizeArchID(ext))
	}
	for _, pin := range sortedContractPins(m.DependsOn) {
		target := providerTargetID(pin.ProviderRepoID, extSystems)
		fmt.Fprintf(&b, "    Rel(%s, %s, %q)\n", primaryTarget, target, escapeMermaidLabel("Depends on "+pin.ContractSlug))
	}
	for _, c2 := range containers {
		for _, pin := range sortedContractPins(c2.DependsOn) {
			target := providerTargetID(pin.ProviderRepoID, extSystems)
			fmt.Fprintf(&b, "    Rel(c2_%s, %s, %q)\n", sanitizeArchID(c2.ID), target, escapeMermaidLabel("Depends on "+pin.ContractSlug))
		}
	}

	return b.String(), nil
}

func sanitizeArchID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "unknown"
	}
	var b strings.Builder
	b.Grow(len(s))
	lastUnderscore := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastUnderscore = false
		} else if !lastUnderscore {
			b.WriteByte('_')
			lastUnderscore = true
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "unknown"
	}
	return out
}

func escapeDSLString(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.TrimSpace(s)
}

func escapeMermaidLabel(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\"", "'")
	return strings.TrimSpace(s)
}

func sortedContainers(in []C2Container) []C2Container {
	out := make([]C2Container, 0, len(in))
	for _, c := range in {
		if strings.TrimSpace(c.ID) == "" {
			continue
		}
		c.ID = strings.TrimSpace(c.ID)
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ID < out[j].ID
	})
	return out
}

func sortedComponents(in []C3Component) []C3Component {
	out := make([]C3Component, 0, len(in))
	for _, c := range in {
		if strings.TrimSpace(c.ID) == "" {
			continue
		}
		c.ID = strings.TrimSpace(c.ID)
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ID < out[j].ID
	})
	return out
}

func sortedContractPins(in []ContractPin) []ContractPin {
	out := make([]ContractPin, 0, len(in))
	for _, p := range in {
		prov := strings.ToLower(strings.TrimSpace(p.ProviderRepoID))
		slug := strings.TrimSpace(p.ContractSlug)
		if prov == "" || slug == "" {
			continue
		}
		out = append(out, ContractPin{
			ProviderRepoID: prov,
			ContractSlug:   slug,
			PinnedSHA256:   strings.TrimSpace(p.PinnedSHA256),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ProviderRepoID != out[j].ProviderRepoID {
			return out[i].ProviderRepoID < out[j].ProviderRepoID
		}
		return out[i].ContractSlug < out[j].ContractSlug
	})
	return out
}

func collectExternalProviders(m *ArchitectureManifest, extSystems []string) []string {
	extSet := make(map[string]bool, len(extSystems))
	for _, e := range extSystems {
		extSet[strings.ToLower(strings.TrimSpace(e))] = true
	}
	seen := make(map[string]bool)
	var out []string
	addPins := func(pins []ContractPin) {
		for _, p := range pins {
			prov := strings.ToLower(strings.TrimSpace(p.ProviderRepoID))
			if prov == "" || extSet[prov] || seen[prov] {
				continue
			}
			seen[prov] = true
			out = append(out, prov)
		}
	}
	addPins(m.DependsOn)
	for _, c2 := range m.Containers {
		addPins(c2.DependsOn)
	}
	sort.Strings(out)
	return out
}

func providerTargetID(provider string, extSystems []string) string {
	prov := strings.ToLower(strings.TrimSpace(provider))
	for _, e := range extSystems {
		if strings.ToLower(strings.TrimSpace(e)) == prov {
			return "ext_" + sanitizeArchID(e)
		}
	}
	return "dep_" + sanitizeArchID(prov)
}
