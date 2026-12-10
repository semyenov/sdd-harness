package openspec

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// DefaultMaxFunctionLOC is the default maximum line count for a single non-test Go function.
	DefaultMaxFunctionLOC = 120
	// DefaultMinDuplicateBlockLines is the default sliding-window size (in normalized lines) for clone detection.
	DefaultMinDuplicateBlockLines = 8
	// DefaultMaxCloneRatio is the default maximum allowed ratio of duplicated normalized lines.
	DefaultMaxCloneRatio = 0.15
)

// ErosionBudgetConfig configures function-length and clone-ratio fitness budgets.
type ErosionBudgetConfig struct {
	MaxFunctionLOC         int     `json:"max_function_loc"`
	MinDuplicateBlockLines int     `json:"min_duplicate_block_lines"`
	MaxCloneRatio          float64 `json:"max_clone_ratio"`
}

// OversizedFunction describes a Go function that exceeds MaxFunctionLOC.
type OversizedFunction struct {
	File      string `json:"file"`
	Name      string `json:"name"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Lines     int    `json:"lines"`
}

// DuplicateLocation pinpoints a single occurrence of a duplicated code block.
type DuplicateLocation struct {
	File      string `json:"file"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

// DuplicateBlock represents a normalized code block repeated at least twice.
type DuplicateBlock struct {
	Hash        string              `json:"hash"`
	Lines       int                 `json:"lines"`
	Occurrences []DuplicateLocation `json:"occurrences"`
}

// ErosionReport summarizes function-LOC and clone-ratio fitness checks.
type ErosionReport struct {
	CheckedFiles           int                 `json:"checked_files"`
	CheckedFunctions       int                 `json:"checked_functions"`
	TotalNormalizedLines   int                 `json:"total_normalized_lines"`
	DuplicatedLines        int                 `json:"duplicated_lines"`
	CloneRatio             float64             `json:"clone_ratio"`
	MaxFunctionLOC         int                 `json:"max_function_loc"`
	MinDuplicateBlockLines int                 `json:"min_duplicate_block_lines"`
	MaxCloneRatio          float64             `json:"max_clone_ratio"`
	OversizedFunctions     []OversizedFunction `json:"oversized_functions,omitempty"`
	DuplicateBlocks        []DuplicateBlock    `json:"duplicate_blocks,omitempty"`
	Warnings               []string            `json:"warnings,omitempty"`
	Passed                 bool                `json:"passed"`
}

type normalizedLine struct {
	origLine int
	text     string
}

type fileNormalized struct {
	relPath string
	lines   []normalizedLine
}

type windowOccurrence struct {
	fileIdx   int
	windowIdx int
	loc       DuplicateLocation
}

func resolveErosionConfig(cfg ErosionBudgetConfig) ErosionBudgetConfig {
	if cfg.MaxFunctionLOC <= 0 {
		cfg.MaxFunctionLOC = DefaultMaxFunctionLOC
	}
	if cfg.MinDuplicateBlockLines <= 0 {
		cfg.MinDuplicateBlockLines = DefaultMinDuplicateBlockLines
	}
	if cfg.MaxCloneRatio <= 0 {
		cfg.MaxCloneRatio = DefaultMaxCloneRatio
	}
	return cfg
}

// CheckErosionBudgets analyzes non-test Go files under cmd/ and internal/ in dir
// for oversized functions (via go/ast) and duplicated code blocks (via deterministic
// sliding-window hashing of normalized lines).
func CheckErosionBudgets(dir string, cfg ErosionBudgetConfig) (ErosionReport, error) {
	if strings.TrimSpace(dir) == "" {
		return ErosionReport{}, errors.New("dir is required")
	}
	info, err := os.Stat(dir)
	if err != nil {
		return ErosionReport{}, fmt.Errorf("stat %s: %w", dir, err)
	}
	if !info.IsDir() {
		return ErosionReport{}, fmt.Errorf("%s is not a directory", dir)
	}

	resolved := resolveErosionConfig(cfg)
	rep := ErosionReport{
		MaxFunctionLOC:         resolved.MaxFunctionLOC,
		MinDuplicateBlockLines: resolved.MinDuplicateBlockLines,
		MaxCloneRatio:          resolved.MaxCloneRatio,
		Passed:                 true,
	}

	files, err := collectProductionGoFiles(dir)
	if err != nil {
		return ErosionReport{}, err
	}
	rep.CheckedFiles = len(files)

	normalizedFiles := make([]fileNormalized, 0, len(files))
	for _, relPath := range files {
		absPath := filepath.Join(dir, filepath.FromSlash(relPath))
		src, err := os.ReadFile(absPath)
		if err != nil {
			return ErosionReport{}, fmt.Errorf("read %s: %w", relPath, err)
		}

		fnCount, oversized, err := inspectFunctionLOC(relPath, src, resolved.MaxFunctionLOC)
		if err != nil {
			return ErosionReport{}, err
		}
		rep.CheckedFunctions += fnCount
		rep.OversizedFunctions = append(rep.OversizedFunctions, oversized...)

		norm := normalizeGoLines(string(src))
		rep.TotalNormalizedLines += len(norm)
		normalizedFiles = append(normalizedFiles, fileNormalized{
			relPath: relPath,
			lines:   norm,
		})
	}

	sort.Slice(rep.OversizedFunctions, func(i, j int) bool {
		if rep.OversizedFunctions[i].File != rep.OversizedFunctions[j].File {
			return rep.OversizedFunctions[i].File < rep.OversizedFunctions[j].File
		}
		if rep.OversizedFunctions[i].StartLine != rep.OversizedFunctions[j].StartLine {
			return rep.OversizedFunctions[i].StartLine < rep.OversizedFunctions[j].StartLine
		}
		return rep.OversizedFunctions[i].Name < rep.OversizedFunctions[j].Name
	})

	for _, fn := range rep.OversizedFunctions {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf(
			"function %s in %s:%d-%d has %d lines (limit %d)",
			fn.Name, fn.File, fn.StartLine, fn.EndLine, fn.Lines, resolved.MaxFunctionLOC,
		))
	}

	dupBlocks, dupLines := detectDuplicateBlocks(normalizedFiles, resolved.MinDuplicateBlockLines)
	rep.DuplicateBlocks = dupBlocks
	rep.DuplicatedLines = dupLines
	if rep.TotalNormalizedLines > 0 {
		rep.CloneRatio = float64(dupLines) / float64(rep.TotalNormalizedLines)
	}

	if rep.CloneRatio > resolved.MaxCloneRatio {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf(
			"clone ratio %.4f exceeds budget %.4f (%d/%d normalized lines across %d duplicate blocks)",
			rep.CloneRatio, resolved.MaxCloneRatio, rep.DuplicatedLines, rep.TotalNormalizedLines, len(rep.DuplicateBlocks),
		))
	}

	rep.Passed = len(rep.OversizedFunctions) == 0 && rep.CloneRatio <= resolved.MaxCloneRatio
	return rep, nil
}

func collectProductionGoFiles(repoRoot string) ([]string, error) {
	var files []string
	for _, rootDir := range []string{"cmd", "internal"} {
		absDir := filepath.Join(repoRoot, rootDir)
		info, err := os.Stat(absDir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("stat %s: %w", absDir, err)
		}
		if !info.IsDir() {
			continue
		}
		err = filepath.WalkDir(absDir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				name := d.Name()
				if name != "." && (strings.HasPrefix(name, ".") || name == "vendor" || name == "testdata") {
					return filepath.SkipDir
				}
				return nil
			}
			name := d.Name()
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			rel, relErr := filepath.Rel(repoRoot, path)
			if relErr != nil {
				return relErr
			}
			files = append(files, filepath.ToSlash(rel))
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("walk %s: %w", rootDir, err)
		}
	}
	sort.Strings(files)
	return files, nil
}

func inspectFunctionLOC(relPath string, src []byte, maxLOC int) (int, []OversizedFunction, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, relPath, src, 0)
	if err != nil {
		return 0, nil, fmt.Errorf("parse %s: %w", relPath, err)
	}

	var count int
	var oversized []OversizedFunction
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		count++
		start := fset.Position(fn.Pos()).Line
		end := fset.Position(fn.End()).Line
		lines := end - start + 1
		if lines > maxLOC {
			oversized = append(oversized, OversizedFunction{
				File:      relPath,
				Name:      formatFuncName(fn),
				StartLine: start,
				EndLine:   end,
				Lines:     lines,
			})
		}
	}
	return count, oversized, nil
}

func formatFuncName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	recvType := exprTypeName(fn.Recv.List[0].Type)
	if recvType == "" {
		return fn.Name.Name
	}
	return fmt.Sprintf("(%s).%s", recvType, fn.Name.Name)
}

func exprTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return "*" + exprTypeName(t.X)
	case *ast.IndexExpr:
		return exprTypeName(t.X)
	case *ast.IndexListExpr:
		return exprTypeName(t.X)
	default:
		return ""
	}
}

func normalizeGoLines(src string) []normalizedLine {
	rawLines := strings.Split(src, "\n")
	out := make([]normalizedLine, 0, len(rawLines))
	for i, raw := range rawLines {
		line := stripLineComment(raw)
		line = strings.Join(strings.Fields(line), " ")
		if line == "" || isTrivialGoLine(line) {
			continue
		}
		out = append(out, normalizedLine{
			origLine: i + 1,
			text:     line,
		})
	}
	return out
}

func stripLineComment(line string) string {
	inString := false
	inRaw := false
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if escaped {
			escaped = false
			continue
		}
		if inString {
			if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		if inRaw {
			if ch == '`' {
				inRaw = false
			}
			continue
		}
		if ch == '"' {
			inString = true
		} else if ch == '`' {
			inRaw = true
		} else if ch == '/' && i+1 < len(line) && line[i+1] == '/' {
			return line[:i]
		}
	}
	return line
}

func isTrivialGoLine(line string) bool {
	if strings.HasPrefix(line, "package ") || line == "import (" || line == "import" {
		return true
	}
	switch line {
	case "{", "}", "(", ")", "},", "),":
		return true
	}
	return false
}

func detectDuplicateBlocks(files []fileNormalized, windowSize int) ([]DuplicateBlock, int) {
	if windowSize <= 0 {
		return nil, 0
	}

	buckets := make(map[string][]windowOccurrence)
	for fileIdx, f := range files {
		if len(f.lines) < windowSize {
			continue
		}
		for start := 0; start <= len(f.lines)-windowSize; start++ {
			h := sha256.New()
			for k := 0; k < windowSize; k++ {
				_, _ = h.Write([]byte(f.lines[start+k].text))
				_, _ = h.Write([]byte{'\n'})
			}
			sum := h.Sum(nil)
			key := hex.EncodeToString(sum[:8])
			buckets[key] = append(buckets[key], windowOccurrence{
				fileIdx:   fileIdx,
				windowIdx: start,
				loc: DuplicateLocation{
					File:      f.relPath,
					StartLine: f.lines[start].origLine,
					EndLine:   f.lines[start+windowSize-1].origLine,
				},
			})
		}
	}

	dupMarked := make([][]bool, len(files))
	for i, f := range files {
		dupMarked[i] = make([]bool, len(f.lines))
	}

	var blocks []DuplicateBlock
	for hash, occs := range buckets {
		filtered := filterNonOverlapping(occs, windowSize)
		if len(filtered) < 2 {
			continue
		}
		locs := make([]DuplicateLocation, 0, len(filtered))
		for _, occ := range filtered {
			locs = append(locs, occ.loc)
			for k := 0; k < windowSize; k++ {
				dupMarked[occ.fileIdx][occ.windowIdx+k] = true
			}
		}
		blocks = append(blocks, DuplicateBlock{
			Hash:        hash,
			Lines:       windowSize,
			Occurrences: locs,
		})
	}

	sort.Slice(blocks, func(i, j int) bool {
		if blocks[i].Hash != blocks[j].Hash {
			return blocks[i].Hash < blocks[j].Hash
		}
		return blocks[i].Occurrences[0].File < blocks[j].Occurrences[0].File
	})

	dupLines := 0
	for _, marks := range dupMarked {
		for _, m := range marks {
			if m {
				dupLines++
			}
		}
	}
	return blocks, dupLines
}

func filterNonOverlapping(occs []windowOccurrence, windowSize int) []windowOccurrence {
	if len(occs) < 2 {
		return nil
	}
	out := make([]windowOccurrence, 0, len(occs))
	lastByFile := make(map[int]int)
	for _, occ := range occs {
		if prevEnd, ok := lastByFile[occ.fileIdx]; ok && occ.windowIdx < prevEnd {
			continue
		}
		out = append(out, occ)
		lastByFile[occ.fileIdx] = occ.windowIdx + windowSize
	}
	return out
}
