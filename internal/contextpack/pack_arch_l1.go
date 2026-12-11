package contextpack

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/store"
)

type archC1L1DTO struct {
	System          string   `json:"system"`
	ExternalActors  []string `json:"external_actors"`
	ExternalSystems []string `json:"external_systems"`
}

type archManifestL1DTO struct {
	RepoID      string               `json:"repo_id"`
	DisplayName string               `json:"display_name"`
	Kind        string               `json:"kind"`
	Stack       string               `json:"stack"`
	C1          archC1L1DTO          `json:"c1"`
	Containers  []archContainerL1DTO `json:"containers"`
	Components  []archComponentL1DTO `json:"components"`
	Exposes     []archExposeL1DTO    `json:"exposes"`
	DependsOn   []archPinL1DTO       `json:"depends_on"`
}

type archContainerL1DTO struct {
	ID          string            `json:"id"`
	Kind        string            `json:"kind"`
	Stack       string            `json:"stack"`
	Description string            `json:"description"`
	Exposes     []archExposeL1DTO `json:"exposes"`
	DependsOn   []archPinL1DTO    `json:"depends_on"`
}

type archExposeL1DTO struct {
	Slug string `json:"slug"`
	Kind string `json:"kind"`
}

type archPinL1DTO struct {
	ProviderRepoID string `json:"provider_repo_id"`
	ContractSlug   string `json:"contract_slug"`
}

type archComponentL1DTO struct {
	ID             string   `json:"id"`
	ContainerID    string   `json:"container_id"`
	Description    string   `json:"description"`
	Packages       []string `json:"packages"`
	Specs          []string `json:"specs"`
	AllowedImports []string `json:"allowed_imports"`
	StdlibOnly     bool     `json:"stdlib_only"`
}

func repoMatchesProject(rec store.RepositoryRecord, projectID string) bool {
	want := strings.TrimSpace(projectID)
	if want == "" {
		return true
	}
	if rp := strings.TrimSpace(rec.ProjectID); rp != "" {
		return strings.EqualFold(rp, want)
	}
	if ns, _, ok := strings.Cut(strings.TrimSpace(rec.RepoID), "/"); ok && ns != "" {
		return strings.EqualFold(ns, want)
	}
	return false
}

func buildC4L1ArchitectureOverview(ctx context.Context, repo store.Repository, projectID, repoName string) string {
	if repo == nil {
		return ""
	}
	repos, err := repo.ListRepositories(ctx)
	if err != nil || len(repos) == 0 {
		return ""
	}
	scopedProject := strings.TrimSpace(projectID)
	scopedRepo := strings.TrimSpace(repoName)
	sortedRepos := filterAndSortProjectRepos(repos, scopedProject)
	if len(sortedRepos) == 0 {
		return ""
	}
	neighborRepos := collectNeighborRepos(ctx, repo, sortedRepos, scopedRepo)

	var b strings.Builder
	b.WriteString("C4 L1 Architecture:")
	wroteAny := false
	for _, rec := range sortedRepos {
		repoID := strings.TrimSpace(rec.RepoID)
		if repoID == "" {
			continue
		}
		isTarget := scopedRepo == "" || strings.EqualFold(repoID, scopedRepo)
		isNeighbor := scopedRepo != "" && !isTarget && neighborRepos[strings.ToLower(repoID)]
		if scopedRepo != "" && !isTarget && !isNeighbor {
			continue
		}
		wroteAny = true
		appendArchRepoSection(ctx, repo, &b, rec, repoID, isNeighbor)
	}
	if !wroteAny {
		return ""
	}
	return b.String()
}

func filterAndSortProjectRepos(repos []store.RepositoryRecord, scopedProject string) []store.RepositoryRecord {
	sortedRepos := make([]store.RepositoryRecord, 0, len(repos))
	for _, rec := range repos {
		if !repoMatchesProject(rec, scopedProject) {
			continue
		}
		sortedRepos = append(sortedRepos, rec)
	}
	sort.Slice(sortedRepos, func(i, j int) bool {
		return strings.ToLower(strings.TrimSpace(sortedRepos[i].RepoID)) < strings.ToLower(strings.TrimSpace(sortedRepos[j].RepoID))
	})
	return sortedRepos
}

func collectNeighborRepos(ctx context.Context, repo store.Repository, sortedRepos []store.RepositoryRecord, scopedRepo string) map[string]bool {
	neighborRepos := make(map[string]bool)
	if scopedRepo == "" {
		return neighborRepos
	}
	allowedRepos := make(map[string]bool, len(sortedRepos))
	for _, rec := range sortedRepos {
		if rid := strings.ToLower(strings.TrimSpace(rec.RepoID)); rid != "" {
			allowedRepos[rid] = true
		}
	}
	for _, rec := range sortedRepos {
		rid := strings.TrimSpace(rec.RepoID)
		if rid == "" {
			continue
		}
		deps, _ := repo.ListRepoDependencies(ctx, rid)
		if strings.EqualFold(rid, scopedRepo) {
			for _, d := range deps {
				if p := strings.ToLower(strings.TrimSpace(d.ProviderRepoID)); p != "" && allowedRepos[p] {
					neighborRepos[p] = true
				}
			}
			continue
		}
		for _, d := range deps {
			if strings.EqualFold(strings.TrimSpace(d.ProviderRepoID), scopedRepo) {
				neighborRepos[strings.ToLower(rid)] = true
				break
			}
		}
	}
	return neighborRepos
}

func appendArchRepoSection(ctx context.Context, repo store.Repository, b *strings.Builder, rec store.RepositoryRecord, repoID string, isNeighbor bool) {
	if meta := formatArchKindStack(rec.Kind, rec.Stack); meta != "" {
		fmt.Fprintf(b, "\nRepo: %s (%s)", repoID, meta)
	} else {
		fmt.Fprintf(b, "\nRepo: %s", repoID)
	}
	if isNeighbor {
		return
	}

	var manifest archManifestL1DTO
	hasManifest := len(rec.ArchitectureJSON) > 0 && json.Unmarshal(rec.ArchitectureJSON, &manifest) == nil

	storeDeps, _ := repo.ListRepoDependencies(ctx, repoID)
	driftMap := make(map[string]bool, len(storeDeps))
	for _, d := range storeDeps {
		key := strings.ToLower(strings.TrimSpace(d.ProviderRepoID)) + "\x00" + strings.TrimSpace(d.ContractSlug)
		if d.Drifted {
			driftMap[key] = true
		}
	}

	if hasManifest {
		if c1Line := formatArchC1Context(manifest.C1); c1Line != "" {
			fmt.Fprintf(b, "\n%s", c1Line)
		}
		if repoExposes := formatArchExposes(manifest.Exposes); len(repoExposes) > 0 {
			fmt.Fprintf(b, "\nExposes: [%s]", strings.Join(repoExposes, ", "))
		}
		appendArchContainers(b, manifest.Containers, driftMap)
	}
	if depLabels := formatStoreRepoDeps(storeDeps, manifest.DependsOn, driftMap); len(depLabels) > 0 {
		fmt.Fprintf(b, "\nDependsOn: [%s]", strings.Join(depLabels, ", "))
	}
	if hasManifest {
		appendArchComponents(b, manifest.Components)
	}
}

func appendArchContainers(b *strings.Builder, raw []archContainerL1DTO, driftMap map[string]bool) {
	if len(raw) == 0 {
		return
	}
	containers := append([]archContainerL1DTO(nil), raw...)
	sort.Slice(containers, func(i, j int) bool {
		return strings.TrimSpace(containers[i].ID) < strings.TrimSpace(containers[j].ID)
	})
	b.WriteString("\nC2 Containers:")
	for _, c2 := range containers {
		id := strings.TrimSpace(c2.ID)
		if id == "" {
			continue
		}
		if cMeta := formatArchKindStack(c2.Kind, c2.Stack); cMeta != "" {
			fmt.Fprintf(b, "\n- %s (%s)", id, cMeta)
		} else {
			fmt.Fprintf(b, "\n- %s", id)
		}
		if exposes := formatArchExposes(c2.Exposes); len(exposes) > 0 {
			fmt.Fprintf(b, " exposes=[%s]", strings.Join(exposes, ", "))
		}
		if pins := formatArchPins(c2.DependsOn, driftMap); len(pins) > 0 {
			fmt.Fprintf(b, " depends_on=[%s]", strings.Join(pins, ", "))
		}
		if desc := strings.TrimSpace(c2.Description); desc != "" {
			fmt.Fprintf(b, " -- %s", desc)
		}
	}
}

func appendArchComponents(b *strings.Builder, raw []archComponentL1DTO) {
	if len(raw) == 0 {
		return
	}
	components := append([]archComponentL1DTO(nil), raw...)
	sort.Slice(components, func(i, j int) bool {
		return strings.TrimSpace(components[i].ID) < strings.TrimSpace(components[j].ID)
	})
	b.WriteString("\nC3 Components:")
	for _, c3 := range components {
		id := strings.TrimSpace(c3.ID)
		if id == "" {
			continue
		}
		pkgs := sortedUniqueArchStrings(c3.Packages)
		allowed := sortedUniqueArchStrings(c3.AllowedImports)
		specs := sortedUniqueArchStrings(c3.Specs)
		fmt.Fprintf(b, "\n- %s:", id)
		if cid := strings.TrimSpace(c3.ContainerID); cid != "" {
			fmt.Fprintf(b, " container=%s", cid)
		}
		fmt.Fprintf(b, " pkgs=[%s] allowed=[%s]", strings.Join(pkgs, ", "), strings.Join(allowed, ", "))
		if len(specs) > 0 {
			fmt.Fprintf(b, " specs=[%s]", strings.Join(specs, ", "))
		}
		if c3.StdlibOnly {
			b.WriteString(" stdlib_only")
		}
		if desc := strings.TrimSpace(c3.Description); desc != "" {
			fmt.Fprintf(b, " -- %s", desc)
		}
	}
}

func formatArchC1Context(c1 archC1L1DTO) string {
	var parts []string
	if sys := strings.TrimSpace(c1.System); sys != "" {
		parts = append(parts, "system="+sys)
	}
	if actors := sortedUniqueArchStrings(c1.ExternalActors); len(actors) > 0 {
		parts = append(parts, fmt.Sprintf("actors=[%s]", strings.Join(actors, ", ")))
	}
	if ext := sortedUniqueArchStrings(c1.ExternalSystems); len(ext) > 0 {
		parts = append(parts, fmt.Sprintf("external_systems=[%s]", strings.Join(ext, ", ")))
	}
	if len(parts) == 0 {
		return ""
	}
	return "C1 Context: " + strings.Join(parts, " ")
}

func formatArchKindStack(kind, stack string) string {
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

func sortedUniqueArchStrings(items []string) []string {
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

func formatArchExposes(exposes []archExposeL1DTO) []string {
	if len(exposes) == 0 {
		return nil
	}
	cp := append([]archExposeL1DTO(nil), exposes...)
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

func formatArchPins(pins []archPinL1DTO, driftMap map[string]bool) []string {
	if len(pins) == 0 {
		return nil
	}
	cp := append([]archPinL1DTO(nil), pins...)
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
		key := prov + "\x00" + slug
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		label := prov + ":" + slug
		if driftMap[key] {
			label += " [DRIFT]"
		}
		out = append(out, label)
	}
	return out
}

func formatStoreRepoDeps(storeDeps []store.RepoDependency, manifestDeps []archPinL1DTO, driftMap map[string]bool) []string {
	type depItem struct {
		prov    string
		slug    string
		drifted bool
	}
	byKey := make(map[string]depItem, len(storeDeps)+len(manifestDeps))
	for _, d := range manifestDeps {
		prov := strings.ToLower(strings.TrimSpace(d.ProviderRepoID))
		slug := strings.TrimSpace(d.ContractSlug)
		if prov == "" || slug == "" {
			continue
		}
		key := prov + "\x00" + slug
		byKey[key] = depItem{prov: prov, slug: slug, drifted: driftMap[key]}
	}
	for _, d := range storeDeps {
		prov := strings.ToLower(strings.TrimSpace(d.ProviderRepoID))
		slug := strings.TrimSpace(d.ContractSlug)
		if prov == "" || slug == "" {
			continue
		}
		key := prov + "\x00" + slug
		byKey[key] = depItem{prov: prov, slug: slug, drifted: d.Drifted || driftMap[key]}
	}
	if len(byKey) == 0 {
		return nil
	}
	items := make([]depItem, 0, len(byKey))
	for _, it := range byKey {
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].prov != items[j].prov {
			return items[i].prov < items[j].prov
		}
		return items[i].slug < items[j].slug
	})
	out := make([]string, 0, len(items))
	for _, it := range items {
		label := it.prov + ":" + it.slug
		if it.drifted {
			label += " [DRIFT]"
		}
		out = append(out, label)
	}
	return out
}
