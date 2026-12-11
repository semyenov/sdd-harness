package api

import (
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"sort"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/store"
)

type archManifestDTO struct {
	RepoID      string             `json:"repo_id"`
	DisplayName string             `json:"display_name"`
	Kind        string             `json:"kind"`
	Stack       string             `json:"stack"`
	C1          *archC1DTO         `json:"c1"`
	Exposes     []archExposeDTO    `json:"exposes"`
	Containers  []archContainerDTO `json:"containers"`
	Components  []archComponentDTO `json:"components"`
}

type archC1DTO struct {
	System          string   `json:"system"`
	ExternalActors  []string `json:"external_actors"`
	ExternalSystems []string `json:"external_systems"`
}

type archContainerDTO struct {
	ID          string          `json:"id"`
	Kind        string          `json:"kind"`
	Stack       string          `json:"stack"`
	Description string          `json:"description"`
	Exposes     []archExposeDTO `json:"exposes"`
}

type archExposeDTO struct {
	Slug string `json:"slug"`
	Kind string `json:"kind"`
}

type archComponentDTO struct {
	ID             string   `json:"id"`
	ContainerID    string   `json:"container_id"`
	Description    string   `json:"description"`
	Packages       []string `json:"packages"`
	Specs          []string `json:"specs"`
	AllowedImports []string `json:"allowed_imports"`
	StdlibOnly     bool     `json:"stdlib_only"`
}

func parseArchManifestDTO(raw json.RawMessage) *archManifestDTO {
	if len(raw) == 0 {
		return nil
	}
	var m archManifestDTO
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	return &m
}

func manifestHasC2(m *archManifestDTO) bool {
	if m == nil {
		return false
	}
	if len(m.Containers) > 0 {
		return true
	}
	return m.C1 != nil && (len(m.C1.ExternalActors) > 0 || len(m.C1.ExternalSystems) > 0)
}

func manifestHasC3(m *archManifestDTO) bool {
	return m != nil && len(m.Components) > 0
}

func truncateSVGText(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " "))
	runes := []rune(s)
	if maxRunes > 0 && len(runes) > maxRunes {
		if maxRunes <= 3 {
			return string(runes[:maxRunes])
		}
		return string(runes[:maxRunes-1]) + "…"
	}
	return s
}

func wrapSVGText(s string, maxLineRunes, maxLines int) []string {
	if maxLineRunes <= 0 || maxLines <= 0 {
		return nil
	}
	words := strings.Fields(s)
	if len(words) == 0 {
		return nil
	}
	trimEllipsis := func(line string) string {
		r := []rune(line)
		if len(r) <= maxLineRunes {
			return line
		}
		if maxLineRunes <= 3 {
			return string(r[:maxLineRunes])
		}
		return strings.TrimRight(string(r[:maxLineRunes-3]), " ") + "..."
	}

	lines := make([]string, 0, maxLines)
	cur := ""
	curLen := 0
	for i := 0; i < len(words); i++ {
		w := words[i]
		wRunes := []rune(w)
		if cur == "" {
			if len(wRunes) <= maxLineRunes {
				cur = w
				curLen = len(wRunes)
				continue
			}
			if len(lines) == maxLines-1 {
				lines = append(lines, trimEllipsis(w))
				return lines
			}
			lines = append(lines, string(wRunes[:maxLineRunes]))
			words[i] = string(wRunes[maxLineRunes:])
			i--
			continue
		}
		if curLen+1+len(wRunes) <= maxLineRunes {
			cur += " " + w
			curLen += 1 + len(wRunes)
			continue
		}
		if len(lines) == maxLines-1 {
			if curLen+3 <= maxLineRunes {
				lines = append(lines, cur+"...")
			} else {
				lines = append(lines, trimEllipsis(cur))
			}
			return lines
		}
		lines = append(lines, cur)
		cur = ""
		curLen = 0
		i--
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

func svgDefs() string {
	return `<defs>` +
		`<marker id="ctx-arrow" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">` +
		`<path d="M 1 1.5 L 8.5 5 L 1 8.5 z" class="ctx-svg-arrow"/>` +
		`</marker>` +
		`<marker id="ctx-arrow-danger" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">` +
		`<path d="M 1 1.5 L 8.5 5 L 1 8.5 z" class="ctx-svg-arrow-danger"/>` +
		`</marker>` +
		`</defs>`
}

func renderArchitectureSVG(view string, repos []store.RepositoryRecord, edges []store.RepoDependency, focusRepo *store.RepositoryRecord, focusManifest *archManifestDTO, allRepos []store.RepositoryRecord, containerFilter string) template.HTML {
	switch view {
	case "c2":
		if focusRepo != nil && manifestHasC2(focusManifest) {
			return template.HTML(renderC2SVG(*focusRepo, focusManifest, allRepos))
		}
	case "c3":
		if focusRepo != nil && manifestHasC3(focusManifest) {
			return template.HTML(renderC3SVG(*focusRepo, focusManifest, containerFilter))
		}
	}
	return template.HTML(renderLandscapeSVG(repos, edges, allRepos))
}

func renderC2SVG(repo store.RepositoryRecord, m *archManifestDTO, allRepos []store.RepositoryRecord) string {
	var actors, extSystems []string
	systemName := repo.DisplayName
	if systemName == "" {
		systemName = repo.RepoID
	}
	if m.C1 != nil {
		if strings.TrimSpace(m.C1.System) != "" {
			systemName = strings.TrimSpace(m.C1.System)
		}
		actors = m.C1.ExternalActors
		extSystems = m.C1.ExternalSystems
	}

	const (
		padX             = 24
		padY             = 24
		actorW           = 176
		actorH           = 54
		actorGap         = 14
		gapCol           = 64
		boundaryW        = 436
		boundaryPX       = 18
		contH            = 78
		contGap          = 12
		descMaxLineRunes = 58
		descMaxLines     = 2
		descLineStep     = 15
		extW             = 192
		extH             = 54
		extGap           = 14
	)

	hasActors := len(actors) > 0
	hasExt := len(extSystems) > 0

	actorColX := padX
	boundaryX := padX
	if hasActors {
		boundaryX = actorColX + actorW + gapCol
	}
	extColX := boundaryX + boundaryW + gapCol

	totalW := boundaryX + boundaryW + padX
	if hasExt {
		totalW = extColX + extW + padX
	}

	// Calculate heights of each column
	contInnerH := 56 // header inside boundary
	for _, c := range m.Containers {
		descLines := wrapSVGText(c.Description, descMaxLineRunes, descMaxLines)
		h := contH + max(0, len(descLines)-1)*descLineStep
		if len(c.Exposes) > 0 {
			h += 22
		}
		contInnerH += h + contGap
	}
	if len(m.Containers) == 0 {
		contInnerH += 64
	}
	boundaryH := contInnerH + 14

	actorsTotalH := 0
	if len(actors) > 0 {
		actorsTotalH = len(actors)*actorH + (len(actors)-1)*actorGap
	}
	extTotalH := 0
	if len(extSystems) > 0 {
		extTotalH = len(extSystems)*extH + (len(extSystems)-1)*extGap
	}

	contentH := max(boundaryH, max(actorsTotalH, extTotalH))
	totalH := contentH + padY*2

	boundaryY := padY + (contentH-boundaryH)/2
	actorsStartY := padY + (contentH-actorsTotalH)/2
	extStartY := padY + (contentH-extTotalH)/2

	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="ctx-arch-svg" viewBox="0 0 %d %d" role="img" aria-label="C1/C2 архитектура %s">`, totalW, totalH, html.EscapeString(systemName))
	b.WriteString(svgDefs())

	// Draw edges first so nodes render cleanly on top.
	for i := range actors {
		ay := actorsStartY + i*(actorH+actorGap) + actorH/2
		x1 := actorColX + actorW
		x2 := boundaryX
		ty := boundaryY + 60 + ((i+1)*(boundaryH-80))/(len(actors)+1)
		cx := (x1 + x2) / 2
		fmt.Fprintf(&b, `<path class="ctx-svg-edge" d="M %d %d C %d %d, %d %d, %d %d" marker-end="url(#ctx-arrow)"/>`, x1, ay, cx, ay, cx, ty, x2-2, ty)
	}
	for i := range extSystems {
		ey := extStartY + i*(extH+extGap) + extH/2
		x1 := boundaryX + boundaryW
		x2 := extColX
		sy := boundaryY + 60 + ((i+1)*(boundaryH-80))/(len(extSystems)+1)
		cx := (x1 + x2) / 2
		fmt.Fprintf(&b, `<path class="ctx-svg-edge" d="M %d %d C %d %d, %d %d, %d %d" marker-end="url(#ctx-arrow)"/>`, x1, sy, cx, sy, cx, ey, x2-2, ey)
	}

	// External actors column
	for i, actor := range actors {
		y := actorsStartY + i*(actorH+actorGap)
		fmt.Fprintf(&b, `<g class="ctx-svg-group">`)
		fmt.Fprintf(&b, `<rect class="ctx-svg-actor" x="%d" y="%d" width="%d" height="%d" rx="10"/>`, actorColX, y, actorW, actorH)
		fmt.Fprintf(&b, `<text class="ctx-svg-kicker" x="%d" y="%d">АКТОР</text>`, actorColX+14, y+20)
		fmt.Fprintf(&b, `<text class="ctx-svg-label" x="%d" y="%d">%s</text>`, actorColX+14, y+39, html.EscapeString(truncateSVGText(actor, 22)))
		b.WriteString(`</g>`)
	}

	// System boundary
	fmt.Fprintf(&b, `<rect class="ctx-svg-boundary" x="%d" y="%d" width="%d" height="%d" rx="14"/>`, boundaryX, boundaryY, boundaryW, boundaryH)
	fmt.Fprintf(&b, `<text class="ctx-svg-boundary-title" x="%d" y="%d">%s</text>`, boundaryX+boundaryPX, boundaryY+28, html.EscapeString(truncateSVGText(systemName, 42)))
	metaLine := strings.TrimSpace(strings.Join(nonEmptyStrings(repo.Kind, repo.Stack, repo.DefaultBranch), " · "))
	if metaLine != "" {
		fmt.Fprintf(&b, `<text class="ctx-svg-meta" x="%d" y="%d">%s</text>`, boundaryX+boundaryPX, boundaryY+44, html.EscapeString(truncateSVGText(metaLine, 48)))
	}

	// Containers inside system boundary
	cy := boundaryY + 58
	contW := boundaryW - boundaryPX*2
	for _, c := range m.Containers {
		descLines := wrapSVGText(c.Description, descMaxLineRunes, descMaxLines)
		extraDescH := max(0, len(descLines)-1) * descLineStep
		h := contH + extraDescH
		if len(c.Exposes) > 0 {
			h += 22
		}
		cx := boundaryX + boundaryPX
		fmt.Fprintf(&b, `<g class="ctx-svg-group">`)
		tag := strings.Join(nonEmptyStrings(c.Kind, c.Stack), " · ")
		tooltip := "Контейнер " + c.ID
		if tag != "" {
			tooltip += " (" + tag + ")"
		}
		tooltip += " - показать C3-компоненты контейнера"
		repoBaseURL := CanonicalRepoArchitectureURLForRepo(repo.RepoID, allRepos)
		c3Href := buildArchQueryURL(repoBaseURL, "", "c3", "", false, c.ID) + "#c3-components"
		fmt.Fprintf(&b, `<a href="%s" class="ctx-svg-link">`, html.EscapeString(c3Href))
		fmt.Fprintf(&b, `<title>%s</title>`, html.EscapeString(tooltip))
		fmt.Fprintf(&b, `<rect class="ctx-svg-container" x="%d" y="%d" width="%d" height="%d" rx="10"/>`, cx, cy, contW, h)
		fmt.Fprintf(&b, `<text class="ctx-svg-label" x="%d" y="%d">%s</text>`, cx+14, cy+24, html.EscapeString(truncateSVGText(c.ID, 32)))

		if tag != "" {
			tagRunes := len([]rune(tag))
			pillW := max(54, tagRunes*7+16)
			pillX := cx + contW - pillW - 12
			fmt.Fprintf(&b, `<rect class="ctx-svg-pill" x="%d" y="%d" width="%d" height="20" rx="6"/>`, pillX, cy+10, pillW)
			fmt.Fprintf(&b, `<text class="ctx-svg-pill-text" x="%d" y="%d" text-anchor="middle">%s</text>`, pillX+pillW/2, cy+24, html.EscapeString(tag))
		}

		if len(descLines) > 0 {
			fmt.Fprintf(&b, `<text class="ctx-svg-desc" x="%d" y="%d">`, cx+14, cy+46)
			for li, line := range descLines {
				dy := 0
				if li > 0 {
					dy = descLineStep
				}
				fmt.Fprintf(&b, `<tspan x="%d" dy="%d">%s</tspan>`, cx+14, dy, html.EscapeString(line))
			}
			b.WriteString(`</text>`)
		}
		b.WriteString(`</a>`)

		if len(c.Exposes) > 0 {
			exX := cx + 14
			exY := cy + 62 + extraDescH
			for idx, ex := range c.Exposes {
				if idx >= 3 {
					break
				}
				slug := strings.TrimSpace(ex.Slug)
				if slug == "" {
					continue
				}
				label := truncateSVGText(slug, 24)
				pw := max(64, len([]rune(label))*7+18)
				if exX+pw > cx+contW-12 {
					break
				}
				href := CanonicalSpecURLForRepo(repo.RepoID, slug, allRepos)
				fmt.Fprintf(&b, `<a href="%s" class="ctx-svg-link">`, html.EscapeString(href))
				fmt.Fprintf(&b, `<title>Контракт: %s</title>`, html.EscapeString(slug))
				fmt.Fprintf(&b, `<rect class="ctx-svg-contract-pill" x="%d" y="%d" width="%d" height="22" rx="6"/>`, exX, exY, pw)
				fmt.Fprintf(&b, `<text class="ctx-svg-contract-text" x="%d" y="%d" text-anchor="middle">%s</text>`, exX+pw/2, exY+15, html.EscapeString(label))
				b.WriteString(`</a>`)
				exX += pw + 8
			}
		}
		b.WriteString(`</g>`)
		cy += h + contGap
	}

	// External systems column
	for i, ext := range extSystems {
		y := extStartY + i*(extH+extGap)
		fmt.Fprintf(&b, `<g class="ctx-svg-group">`)
		fmt.Fprintf(&b, `<rect class="ctx-svg-ext" x="%d" y="%d" width="%d" height="%d" rx="10"/>`, extColX, y, extW, extH)
		fmt.Fprintf(&b, `<text class="ctx-svg-kicker" x="%d" y="%d">ВНЕШНЯЯ СИСТЕМА</text>`, extColX+14, y+20)
		fmt.Fprintf(&b, `<text class="ctx-svg-label" x="%d" y="%d">%s</text>`, extColX+14, y+39, html.EscapeString(truncateSVGText(ext, 24)))
		b.WriteString(`</g>`)
	}

	b.WriteString(`</svg>`)
	return b.String()
}

func renderC3SVG(repo store.RepositoryRecord, m *archManifestDTO, containerFilter string) string {
	components := m.Components
	if cf := strings.TrimSpace(containerFilter); cf != "" {
		filtered := make([]archComponentDTO, 0, len(m.Components))
		for _, c := range m.Components {
			if strings.EqualFold(strings.TrimSpace(c.ContainerID), cf) {
				filtered = append(filtered, c)
			}
		}
		components = filtered
	}
	if len(components) == 0 {
		sysName := repo.DisplayName
		if sysName == "" {
			sysName = repo.RepoID
		}
		msg := "Нет C3-компонентов"
		if cf := strings.TrimSpace(containerFilter); cf != "" {
			msg = "Нет C3-компонентов в контейнере " + cf
		}
		return fmt.Sprintf(`<svg class="ctx-arch-svg" viewBox="0 0 520 120" role="img" aria-label="C3 компоненты %s"><text class="ctx-svg-meta" x="260" y="64" text-anchor="middle">%s</text></svg>`, html.EscapeString(sysName), html.EscapeString(msg))
	}

	compByID := make(map[string]archComponentDTO, len(components))
	for _, c := range components {
		compByID[c.ID] = c
	}

	// Compute topological depth (0 = leaf, higher = depends on lower layers) with cycle guard.
	depthMemo := make(map[string]int, len(components))
	visiting := make(map[string]bool, len(components))
	var calcDepth func(id string) int
	calcDepth = func(id string) int {
		if d, ok := depthMemo[id]; ok {
			return d
		}
		if visiting[id] {
			return 0
		}
		visiting[id] = true
		best := 0
		if c, ok := compByID[id]; ok {
			for _, dep := range c.AllowedImports {
				if _, exists := compByID[dep]; !exists {
					continue
				}
				d := calcDepth(dep) + 1
				if d > best {
					best = d
				}
			}
		}
		delete(visiting, id)
		depthMemo[id] = best
		return best
	}

	maxDepth := 0
	for _, c := range components {
		d := calcDepth(c.ID)
		if d > maxDepth {
			maxDepth = d
		}
	}

	// Place highest-depth entry layers on the left (col = maxDepth - depth), leaves on the right
	// so every dependency arrow flows strictly left -> right.
	cols := make([][]archComponentDTO, maxDepth+1)
	for _, c := range components {
		colIdx := maxDepth - depthMemo[c.ID]
		cols[colIdx] = append(cols[colIdx], c)
	}
	for i := range cols {
		sort.Slice(cols[i], func(a, b int) bool { return cols[i][a].ID < cols[i][b].ID })
	}

	const (
		padX   = 24
		padY   = 36
		nodeW  = 176
		nodeH  = 54
		colGap = 64
		rowGap = 14
	)

	maxRows := 1
	for _, col := range cols {
		if len(col) > maxRows {
			maxRows = len(col)
		}
	}

	totalW := padX*2 + len(cols)*nodeW + max(0, len(cols)-1)*colGap
	contentH := maxRows*nodeH + max(0, maxRows-1)*rowGap
	totalH := padY + contentH + 24

	type pos struct{ x, y int }
	positions := make(map[string]pos, len(m.Components))
	for ci, col := range cols {
		colH := len(col)*nodeH + max(0, len(col)-1)*rowGap
		startY := padY + (contentH-colH)/2
		x := padX + ci*(nodeW+colGap)
		for ri, c := range col {
			positions[c.ID] = pos{x: x, y: startY + ri*(nodeH+rowGap)}
		}
	}

	sysName := repo.DisplayName
	if sysName == "" {
		sysName = repo.RepoID
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="ctx-arch-svg" viewBox="0 0 %d %d" role="img" aria-label="C3 компоненты %s">`, totalW, totalH, html.EscapeString(sysName))
	b.WriteString(svgDefs())

	// Column headers
	for ci := range cols {
		x := padX + ci*(nodeW+colGap)
		label := fmt.Sprintf("Слой %d", ci+1)
		if ci == 0 && len(cols) > 1 {
			label = "Входной слой"
		} else if ci == len(cols)-1 {
			label = "Базовые модули (leaf)"
		}
		fmt.Fprintf(&b, `<text class="ctx-svg-kicker" x="%d" y="20">%s</text>`, x+2, html.EscapeString(label))
	}

	// Dependency edges (consumer -> dependency)
	for _, c := range components {
		from, okFrom := positions[c.ID]
		if !okFrom {
			continue
		}
		deps := append([]string(nil), c.AllowedImports...)
		sort.Strings(deps)
		for _, dep := range deps {
			to, okTo := positions[dep]
			if !okTo {
				continue
			}
			x1 := from.x + nodeW
			y1 := from.y + nodeH/2
			x2 := to.x
			y2 := to.y + nodeH/2
			dx := max(28, (x2-x1)/2)
			fmt.Fprintf(&b, `<path class="ctx-svg-edge-muted" d="M %d %d C %d %d, %d %d, %d %d" marker-end="url(#ctx-arrow)"/>`, x1, y1, x1+dx, y1, x2-dx, y2, x2-2, y2)
		}
	}

	// Component nodes
	for _, col := range cols {
		for _, c := range col {
			p := positions[c.ID]
			fmt.Fprintf(&b, `<g class="ctx-svg-group">`)
			fmt.Fprintf(&b, `<rect class="ctx-svg-comp" x="%d" y="%d" width="%d" height="%d" rx="9"/>`, p.x, p.y, nodeW, nodeH)
			fmt.Fprintf(&b, `<text class="ctx-svg-label" x="%d" y="%d">%s</text>`, p.x+12, p.y+23, html.EscapeString(truncateSVGText(c.ID, 18)))
			if c.StdlibOnly {
				fmt.Fprintf(&b, `<rect class="ctx-svg-badge-stdlib" x="%d" y="%d" width="46" height="18" rx="5"/>`, p.x+nodeW-56, p.y+9)
				fmt.Fprintf(&b, `<text class="ctx-svg-pill-text" x="%d" y="%d" text-anchor="middle">stdlib</text>`, p.x+nodeW-33, p.y+21)
			}
			pkgLabel := ""
			if len(c.Packages) > 0 {
				pkgLabel = c.Packages[0]
			}
			if pkgLabel != "" {
				fmt.Fprintf(&b, `<text class="ctx-svg-meta" x="%d" y="%d">%s</text>`, p.x+12, p.y+42, html.EscapeString(truncateSVGText(pkgLabel, 24)))
			}
			b.WriteString(`</g>`)
		}
	}

	b.WriteString(`</svg>`)
	return b.String()
}

func renderLandscapeSVG(repos []store.RepositoryRecord, edges []store.RepoDependency, allRepos []store.RepositoryRecord) string {
	repoByID := make(map[string]store.RepositoryRecord, len(repos))
	driftedByRepo := make(map[string]int, len(repos))
	outgoing := make(map[string][]string, len(repos))
	for _, r := range repos {
		repoByID[r.RepoID] = r
	}
	for _, e := range edges {
		outgoing[e.ConsumerRepoID] = append(outgoing[e.ConsumerRepoID], e.ProviderRepoID)
		if e.Drifted {
			driftedByRepo[e.ConsumerRepoID]++
		}
	}

	// Topological depth: providers on the right (depth 0), consumers on the left (higher depth).
	depthMemo := make(map[string]int, len(repos))
	visiting := make(map[string]bool, len(repos))
	var calcDepth func(id string) int
	calcDepth = func(id string) int {
		if d, ok := depthMemo[id]; ok {
			return d
		}
		if visiting[id] {
			return 0
		}
		visiting[id] = true
		best := 0
		for _, prov := range outgoing[id] {
			if _, ok := repoByID[prov]; !ok {
				continue
			}
			d := calcDepth(prov) + 1
			if d > best {
				best = d
			}
		}
		delete(visiting, id)
		depthMemo[id] = best
		return best
	}

	maxDepth := 0
	for _, r := range repos {
		if d := calcDepth(r.RepoID); d > maxDepth {
			maxDepth = d
		}
	}

	cols := make([][]store.RepositoryRecord, maxDepth+1)
	for _, r := range repos {
		colIdx := maxDepth - depthMemo[r.RepoID]
		cols[colIdx] = append(cols[colIdx], r)
	}
	for i := range cols {
		sort.Slice(cols[i], func(a, b int) bool { return cols[i][a].RepoID < cols[i][b].RepoID })
	}

	const (
		padX   = 28
		padY   = 28
		nodeW  = 240
		nodeH  = 74
		colGap = 136
		rowGap = 20
	)

	maxRows := 1
	for _, col := range cols {
		if len(col) > maxRows {
			maxRows = len(col)
		}
	}

	totalW := max(520, padX*2+len(cols)*nodeW+max(0, len(cols)-1)*colGap)
	contentH := maxRows*nodeH + max(0, maxRows-1)*rowGap
	totalH := max(130, padY*2+contentH)

	type pos struct{ x, y int }
	positions := make(map[string]pos, len(repos))
	gridW := len(cols)*nodeW + max(0, len(cols)-1)*colGap
	offsetX := (totalW - gridW) / 2
	for ci, col := range cols {
		colH := len(col)*nodeH + max(0, len(col)-1)*rowGap
		startY := (totalH - colH) / 2
		x := offsetX + ci*(nodeW+colGap)
		for ri, r := range col {
			positions[r.RepoID] = pos{x: x, y: startY + ri*(nodeH+rowGap)}
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="ctx-arch-svg" viewBox="0 0 %d %d" role="img" aria-label="Граф сервисов и контрактов">`, totalW, totalH)
	b.WriteString(svgDefs())

	// Edges
	for i, e := range edges {
		from, okFrom := positions[e.ConsumerRepoID]
		to, okTo := positions[e.ProviderRepoID]
		if !okFrom || !okTo {
			continue
		}
		x1 := from.x + nodeW
		y1 := from.y + nodeH/2
		x2 := to.x
		y2 := to.y + nodeH/2
		dx := max(36, (x2-x1)/2)
		edgeClass := "ctx-svg-edge"
		marker := "url(#ctx-arrow)"
		if e.Drifted {
			edgeClass = "ctx-svg-edge is-drift ctx-svg-edge-drift"
			marker = "url(#ctx-arrow-danger)"
		}
		fmt.Fprintf(&b, `<path class="%s" d="M %d %d C %d %d, %d %d, %d %d" marker-end="%s"/>`, edgeClass, x1, y1, x1+dx, y1, x2-dx, y2, x2-2, y2, marker)

		midX := (x1 + x2) / 2
		midY := (y1+y2)/2 + ((i%3)-1)*14
		label := truncateSVGText(e.ContractSlug, 24)
		edgeTitle := fmt.Sprintf("Контракт: %s (%s -> %s)", e.ContractSlug, e.ConsumerRepoID, e.ProviderRepoID)
		if e.Drifted {
			label = "DRIFT: " + truncateSVGText(e.ContractSlug, 18)
			edgeTitle = fmt.Sprintf("CONTRACT DRIFT: %s (%s -> %s)", e.ContractSlug, e.ConsumerRepoID, e.ProviderRepoID)
		}
		pw := max(72, len([]rune(label))*7+18)
		pillClass := "ctx-svg-edge-pill"
		if e.Drifted {
			pillClass = "ctx-svg-edge-pill is-drift ctx-svg-edge-drift"
		}
		href := CanonicalSpecURLForRepo(e.ProviderRepoID, strings.TrimSpace(e.ContractSlug), allRepos)
		fmt.Fprintf(&b, `<a href="%s" class="ctx-svg-edge-link">`, html.EscapeString(href))
		fmt.Fprintf(&b, `<title>%s</title>`, html.EscapeString(edgeTitle))
		fmt.Fprintf(&b, `<rect class="%s" x="%d" y="%d" width="%d" height="22" rx="6"/>`, pillClass, midX-pw/2, midY-11, pw)
		fmt.Fprintf(&b, `<text class="ctx-svg-edge-label" x="%d" y="%d" text-anchor="middle">%s</text>`, midX, midY+4, html.EscapeString(label))
		b.WriteString(`</a>`)
	}

	// Repo nodes
	for _, col := range cols {
		for _, r := range col {
			p := positions[r.RepoID]
			nodeClass := "ctx-svg-node"
			if driftedByRepo[r.RepoID] > 0 {
				nodeClass = "ctx-svg-node is-drift"
			}
			displayName := r.DisplayName
			if displayName == "" {
				displayName = r.RepoID
			}
			meta := strings.Join(nonEmptyStrings(r.Kind, r.Stack, r.DefaultBranch), " · ")

			repoBaseURL := CanonicalRepoArchitectureURLForRepo(r.RepoID, allRepos)
			repoHref := buildArchQueryURL(repoBaseURL, "", "c2", "", false, "")
			fmt.Fprintf(&b, `<g class="ctx-svg-group">`)
			fmt.Fprintf(&b, `<a href="%s" class="ctx-svg-link">`, html.EscapeString(repoHref))
			fmt.Fprintf(&b, `<title>%s (%s)</title>`, html.EscapeString(displayName), html.EscapeString(r.RepoID))
			fmt.Fprintf(&b, `<rect class="%s" x="%d" y="%d" width="%d" height="%d" rx="11"/>`, nodeClass, p.x, p.y, nodeW, nodeH)
			fmt.Fprintf(&b, `<text class="ctx-svg-label" x="%d" y="%d">%s</text>`, p.x+16, p.y+28, html.EscapeString(truncateSVGText(displayName, 26)))
			if meta != "" {
				fmt.Fprintf(&b, `<text class="ctx-svg-meta" x="%d" y="%d">%s</text>`, p.x+16, p.y+48, html.EscapeString(truncateSVGText(meta, 32)))
			}
			if dc := driftedByRepo[r.RepoID]; dc > 0 {
				fmt.Fprintf(&b, `<text class="ctx-svg-status-drift" x="%d" y="%d">Устарел (%d)</text>`, p.x+nodeW-14, p.y+28, dc)
			} else {
				fmt.Fprintf(&b, `<circle class="ctx-svg-dot-ok" cx="%d" cy="%d" r="4"/>`, p.x+nodeW-18, p.y+24)
			}
			b.WriteString(`</a>`)
			b.WriteString(`</g>`)
		}
	}

	b.WriteString(`</svg>`)
	return b.String()
}

func computeUnassignedComponentContainers(m *archManifestDTO) map[string][]string {
	if m == nil || len(m.Components) == 0 {
		return nil
	}
	compByID := make(map[string]archComponentDTO, len(m.Components))
	for _, c := range m.Components {
		compByID[c.ID] = c
	}
	usedBy := make(map[string]map[string]struct{})
	for _, root := range m.Components {
		containerID := strings.TrimSpace(root.ContainerID)
		if containerID == "" {
			continue
		}
		visited := make(map[string]bool)
		queue := append([]string(nil), root.AllowedImports...)
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			if visited[cur] {
				continue
			}
			visited[cur] = true
			dep, exists := compByID[cur]
			if !exists {
				continue
			}
			if strings.TrimSpace(dep.ContainerID) == "" {
				if usedBy[dep.ID] == nil {
					usedBy[dep.ID] = make(map[string]struct{})
				}
				usedBy[dep.ID][containerID] = struct{}{}
			}
			queue = append(queue, dep.AllowedImports...)
		}
	}
	out := make(map[string][]string, len(usedBy))
	for compID, set := range usedBy {
		list := make([]string, 0, len(set))
		for cid := range set {
			list = append(list, cid)
		}
		sort.Strings(list)
		out[compID] = list
	}
	return out
}

func nonEmptyStrings(vals ...string) []string {
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			out = append(out, s)
		}
	}
	return out
}
