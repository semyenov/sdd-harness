package api

import (
	"context"
	"fmt"
	"html"
	"os"
	"os/exec"
	"sort"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func computeWaveColumnNumbers(waves []openspec.WaveNodeReport) map[string]int {
	byName := make(map[string]openspec.WaveNodeReport, len(waves))
	for _, w := range waves {
		byName[w.Change] = w
	}

	memo := make(map[string]int, len(waves))
	visiting := make(map[string]bool, len(waves))

	var calc func(name string) int
	calc = func(name string) int {
		if v, ok := memo[name]; ok {
			return v
		}
		if visiting[name] {
			return 1
		}
		w, ok := byName[name]
		if !ok {
			return 1
		}
		if w.Wave > 0 {
			memo[name] = w.Wave
			return w.Wave
		}
		visiting[name] = true
		best := 1
		for _, dep := range w.BlockedBy {
			if _, exists := byName[dep]; !exists {
				continue
			}
			cand := calc(dep) + 1
			if cand > best {
				best = cand
			}
		}
		delete(visiting, name)
		memo[name] = best
		return best
	}

	for _, w := range waves {
		calc(w.Change)
	}
	return memo
}

func renderWaveGraphSVG(report openspec.WavePlanReport) string {
	if len(report.Waves) == 0 {
		return ""
	}

	waveCols := computeWaveColumnNumbers(report.Waves)
	colsMap := make(map[int][]openspec.WaveNodeReport)
	for _, w := range report.Waves {
		col := waveCols[w.Change]
		colsMap[col] = append(colsMap[col], w)
	}

	waveNums := make([]int, 0, len(colsMap))
	for num := range colsMap {
		waveNums = append(waveNums, num)
		sort.Slice(colsMap[num], func(i, j int) bool {
			return colsMap[num][i].Change < colsMap[num][j].Change
		})
	}
	sort.Ints(waveNums)

	inCycle := make(map[string]bool)
	cycleEdges := make(map[[2]string]bool)
	for _, cyc := range report.Cycles {
		for i, name := range cyc {
			inCycle[name] = true
			if i+1 < len(cyc) {
				cycleEdges[[2]string{cyc[i], cyc[i+1]}] = true
				cycleEdges[[2]string{cyc[i+1], cyc[i]}] = true
			}
		}
	}

	conflictCount := make(map[string]int)
	conflictPairs := make(map[[2]string][]openspec.WavePathOverlap)
	for _, ov := range report.PathOverlaps {
		conflictCount[ov.ChangeA]++
		conflictCount[ov.ChangeB]++
		a, b := ov.ChangeA, ov.ChangeB
		if a > b {
			a, b = b, a
		}
		key := [2]string{a, b}
		conflictPairs[key] = append(conflictPairs[key], ov)
	}

	const (
		padX   = 28
		padY   = 42
		nodeW  = 248
		nodeH  = 78
		colGap = 112
		rowGap = 22
	)

	maxRows := 1
	for _, num := range waveNums {
		if len(colsMap[num]) > maxRows {
			maxRows = len(colsMap[num])
		}
	}

	gridW := len(waveNums)*nodeW + max(0, len(waveNums)-1)*colGap
	totalW := max(540, padX*2+gridW)
	contentH := maxRows*nodeH + max(0, maxRows-1)*rowGap
	totalH := max(150, padY+contentH+28)

	type pos struct{ x, y int }
	positions := make(map[string]pos, len(report.Waves))
	offsetX := (totalW - gridW) / 2
	for ci, num := range waveNums {
		col := colsMap[num]
		colH := len(col)*nodeH + max(0, len(col)-1)*rowGap
		startY := padY + (contentH-colH)/2
		x := offsetX + ci*(nodeW+colGap)
		for ri, w := range col {
			positions[w.Change] = pos{x: x, y: startY + ri*(nodeH+rowGap)}
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="ctx-arch-svg" viewBox="0 0 %d %d" role="img" aria-label="Граф волн, зависимостей и пересечений owned_paths">`, totalW, totalH)
	b.WriteString(svgDefs())

	// Column headers
	for ci, num := range waveNums {
		x := offsetX + ci*(nodeW+colGap)
		fmt.Fprintf(&b, `<text class="ctx-svg-kicker" x="%d" y="24">%s</text>`, x+2, html.EscapeString(fmt.Sprintf("ВОЛНА %d", num)))
	}

	// Dependency edges (dep -> dependent node)
	for _, num := range waveNums {
		for _, w := range colsMap[num] {
			to, okTo := positions[w.Change]
			if !okTo {
				continue
			}
			for _, dep := range w.BlockedBy {
				from, okFrom := positions[dep]
				if !okFrom {
					continue
				}
				isCycle := cycleEdges[[2]string{w.Change, dep}]
				edgeClass := "ctx-svg-edge"
				marker := "url(#ctx-arrow)"
				if isCycle {
					edgeClass = "ctx-svg-edge is-drift"
					marker = "url(#ctx-arrow-danger)"
				}
				if to.x > from.x {
					x1 := from.x + nodeW
					y1 := from.y + nodeH/2
					x2 := to.x
					y2 := to.y + nodeH/2
					dx := max(32, (x2-x1)/2)
					fmt.Fprintf(&b, `<path class="%s" d="M %d %d C %d %d, %d %d, %d %d" marker-end="%s"/>`, edgeClass, x1, y1, x1+dx, y1, x2-dx, y2, x2-2, y2, marker)
				} else {
					x1 := from.x + nodeW/2
					y1 := from.y
					x2 := to.x + nodeW/2
					y2 := to.y
					ctrlY := min(y1, y2) - 24
					fmt.Fprintf(&b, `<path class="%s" d="M %d %d C %d %d, %d %d, %d %d" marker-end="%s"/>`, edgeClass, x1, y1, x1, ctrlY, x2, ctrlY, x2, y2-2, marker)
				}
			}
		}
	}

	// Conflict edges for owned_paths overlaps
	pairKeys := make([][2]string, 0, len(conflictPairs))
	for k := range conflictPairs {
		pairKeys = append(pairKeys, k)
	}
	sort.Slice(pairKeys, func(i, j int) bool {
		if pairKeys[i][0] != pairKeys[j][0] {
			return pairKeys[i][0] < pairKeys[j][0]
		}
		return pairKeys[i][1] < pairKeys[j][1]
	})

	for idx, key := range pairKeys {
		pA, okA := positions[key[0]]
		pB, okB := positions[key[1]]
		if !okA || !okB {
			continue
		}
		ovs := conflictPairs[key]
		x1 := pA.x + nodeW/2
		y1 := pA.y + nodeH/2
		x2 := pB.x + nodeW/2
		y2 := pB.y + nodeH/2
		midX := (x1 + x2) / 2
		midY := (y1 + y2) / 2
		if pA.x == pB.x {
			// Same column: curve slightly to the right so it does not cut through labels.
			ctrlX := pA.x + nodeW + 34 + (idx%2)*14
			fmt.Fprintf(&b, `<path class="ctx-svg-edge is-drift ctx-svg-edge-conflict" d="M %d %d Q %d %d, %d %d"/>`, pA.x+nodeW, y1, ctrlX, midY, pB.x+nodeW, y2)
			midX = ctrlX - 10
		} else {
			fmt.Fprintf(&b, `<path class="ctx-svg-edge is-drift ctx-svg-edge-conflict" d="M %d %d L %d %d"/>`, x1, y1, x2, y2)
		}

		label := fmt.Sprintf("Конфликт (%d)", len(ovs))
		pw := max(84, len([]rune(label))*7+16)
		var tipParts []string
		for _, ov := range ovs {
			tipParts = append(tipParts, fmt.Sprintf("%s <-> %s", ov.PathA, ov.PathB))
		}
		tip := fmt.Sprintf("Пересечение owned_paths (%s / %s): %s", key[0], key[1], strings.Join(tipParts, "; "))
		fmt.Fprintf(&b, `<g class="ctx-svg-group">`)
		fmt.Fprintf(&b, `<title>%s</title>`, html.EscapeString(tip))
		fmt.Fprintf(&b, `<rect class="ctx-svg-edge-pill is-drift" x="%d" y="%d" width="%d" height="20" rx="6"/>`, midX-pw/2, midY-10, pw)
		fmt.Fprintf(&b, `<text class="ctx-svg-edge-label" x="%d" y="%d" text-anchor="middle">%s</text>`, midX, midY+4, html.EscapeString(label))
		b.WriteString(`</g>`)
	}

	// Wave nodes
	for _, num := range waveNums {
		for _, w := range colsMap[num] {
			p := positions[w.Change]
			hasConflict := conflictCount[w.Change] > 0
			hasError := w.ParseError != "" || len(w.MissingDependencies) > 0 || inCycle[w.Change]

			nodeClass := "ctx-svg-node"
			if hasConflict || hasError {
				nodeClass = "ctx-svg-node is-drift is-conflict"
			}

			statusLabel := "Готова"
			switch {
			case hasError:
				statusLabel = "Ошибка"
			case hasConflict:
				statusLabel = "Конфликт"
			case !w.Ready:
				statusLabel = "Ожидает"
			}

			var tipLines []string
			tipLines = append(tipLines, fmt.Sprintf("%s (Волна %d, %s)", w.Change, num, statusLabel))
			if len(w.OwnedPaths) > 0 {
				tipLines = append(tipLines, "owned_paths: "+strings.Join(w.OwnedPaths, ", "))
			}
			if len(w.BlockedBy) > 0 {
				tipLines = append(tipLines, "blocked_by: "+strings.Join(w.BlockedBy, ", "))
			}
			if len(w.MissingDependencies) > 0 {
				tipLines = append(tipLines, "missing_dependencies: "+strings.Join(w.MissingDependencies, ", "))
			}
			if w.ParseError != "" {
				tipLines = append(tipLines, "parse_error: "+w.ParseError)
			}

			pathsPreview := "owned_paths не заданы"
			if len(w.OwnedPaths) == 1 {
				pathsPreview = w.OwnedPaths[0]
			} else if len(w.OwnedPaths) > 1 {
				pathsPreview = fmt.Sprintf("%s (+%d)", w.OwnedPaths[0], len(w.OwnedPaths)-1)
			}

			fmt.Fprintf(&b, `<g class="ctx-svg-group">`)
			fmt.Fprintf(&b, `<title>%s</title>`, html.EscapeString(strings.Join(tipLines, "\n")))
			fmt.Fprintf(&b, `<rect class="%s" x="%d" y="%d" width="%d" height="%d" rx="11"/>`, nodeClass, p.x, p.y, nodeW, nodeH)
			fmt.Fprintf(&b, `<text class="ctx-svg-label" x="%d" y="%d">%s</text>`, p.x+14, p.y+28, html.EscapeString(truncateSVGText(w.Change, 22)))
			fmt.Fprintf(&b, `<text class="ctx-svg-meta" x="%d" y="%d">%s</text>`, p.x+14, p.y+52, html.EscapeString(truncateSVGText(pathsPreview, 32)))
			if hasError || hasConflict {
				fmt.Fprintf(&b, `<text class="ctx-svg-status-drift" x="%d" y="%d" text-anchor="end">%s</text>`, p.x+nodeW-14, p.y+28, html.EscapeString(statusLabel))
			} else if w.Ready {
				fmt.Fprintf(&b, `<circle class="ctx-svg-dot-ok" cx="%d" cy="%d" r="4.5"/>`, p.x+nodeW-18, p.y+24)
			} else {
				fmt.Fprintf(&b, `<text class="ctx-svg-meta" x="%d" y="%d" text-anchor="end">%s</text>`, p.x+nodeW-14, p.y+28, html.EscapeString(statusLabel))
			}
			b.WriteString(`</g>`)
		}
	}

	b.WriteString(`</svg>`)
	return b.String()
}

// AnalyzeLocalWavePlan собирает активные worktree через нативный git и анализирует OpenSpec-волны.
func AnalyzeLocalWavePlan(ctx context.Context) (openspec.WavePlanReport, error) {
	cwd, err := os.Getwd()
	if err != nil || strings.TrimSpace(cwd) == "" {
		return openspec.WavePlanReport{}, nil //nolint:nilerr // best-effort: return empty wave plan when cwd is unavailable
	}
	roots := []string{cwd}
	cmd := exec.CommandContext(ctx, "git", "worktree", "list", "--porcelain")
	cmd.Dir = cwd
	if out, gErr := cmd.Output(); gErr == nil {
		for line := range strings.SplitSeq(string(out), "\n") {
			if wt, ok := strings.CutPrefix(strings.TrimSpace(line), "worktree "); ok {
				if wt = strings.TrimSpace(wt); wt != "" {
					roots = append(roots, wt)
				}
			}
		}
	}
	return openspec.AnalyzeActiveWavesAcrossRoots(roots)
}
