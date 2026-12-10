package openspec

import (
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	// DefaultMaxFileLines -- порог строк на один Go-файл для Agent Legibility.
	DefaultMaxFileLines = 1200
	// DefaultAgentsMDMaxLines -- бюджет строк для AGENTS.md.
	DefaultAgentsMDMaxLines = 150
	// DefaultAgentsMDMaxTokens -- бюджет оценочных токенов для AGENTS.md.
	DefaultAgentsMDMaxTokens = 1500

	OrphanModeError   = "error"
	OrphanModeWarning = "warning"
	OrphanModeOff     = "off"

	AgentsMDRelPath = "AGENTS.md"
)

// ArchitectureWarning описывает неблокирующее предупреждение фитнес-функций.
type ArchitectureWarning struct {
	Rule    string `json:"rule"` // uncovered_package | overlapping_component | file_line_budget | agents_md_line_budget | agents_md_token_budget
	Package string `json:"package,omitempty"`
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
}

// FileLineMetric отражает количество строк в Go-файле по данным Go AST.
type FileLineMetric struct {
	Path  string `json:"path"`
	Lines int    `json:"lines"`
}

// LegibilityReport содержит метрики Agent Legibility для Go-файлов в cmd/ и internal/.
type LegibilityReport struct {
	CheckedFiles   int              `json:"checked_files"`
	MaxFileLines   int              `json:"max_file_lines"`
	ThresholdLines int              `json:"threshold_lines"`
	OversizedFiles []FileLineMetric `json:"oversized_files,omitempty"`
}

// AgentsMDReport содержит результаты диетического линтинга AGENTS.md.
type AgentsMDReport struct {
	Present         bool   `json:"present"`
	Path            string `json:"path"`
	Lines           int    `json:"lines"`
	MaxLines        int    `json:"max_lines"`
	EstimatedTokens int    `json:"estimated_tokens"`
	MaxTokens       int    `json:"max_tokens"`
	WithinBudget    bool   `json:"within_budget"`
}

func resolveFitnessConfig(cfg *FitnessConfig) (orphanMode string, maxFileLines, agentsMaxLines, agentsMaxTokens int) {
	orphanMode = OrphanModeError
	maxFileLines = DefaultMaxFileLines
	agentsMaxLines = DefaultAgentsMDMaxLines
	agentsMaxTokens = DefaultAgentsMDMaxTokens
	if cfg == nil {
		return
	}
	if cfg.OrphanMode != "" {
		orphanMode = cfg.OrphanMode
	}
	if cfg.MaxFileLines > 0 {
		maxFileLines = cfg.MaxFileLines
	}
	if cfg.AgentsMDMaxLines > 0 {
		agentsMaxLines = cfg.AgentsMDMaxLines
	}
	if cfg.AgentsMDMaxTokens > 0 {
		agentsMaxTokens = cfg.AgentsMDMaxTokens
	}
	return
}

func isCmdOrInternalPkg(relPkg string) bool {
	return relPkg == "cmd" || strings.HasPrefix(relPkg, "cmd/") ||
		relPkg == "internal" || strings.HasPrefix(relPkg, "internal/")
}

// checkAgentLegibility детерминированно считает строки во всех .go-файлах в cmd/ и internal/ через Go AST.
func checkAgentLegibility(repoRoot string, thresholdLines int) (*LegibilityReport, []ArchitectureWarning, error) {
	rep := &LegibilityReport{
		ThresholdLines: thresholdLines,
	}
	var warnings []ArchitectureWarning

	for _, rootDir := range []string{"cmd", "internal"} {
		absDir := filepath.Join(repoRoot, rootDir)
		info, err := os.Stat(absDir)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, nil, err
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
				if strings.HasPrefix(name, ".") || name == "vendor" || name == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".go") {
				return nil
			}

			fset := token.NewFileSet()
			fileAST, parseErr := parser.ParseFile(fset, path, nil, parser.ParseComments)
			if parseErr != nil {
				return fmt.Errorf("parse %s: %w", path, parseErr)
			}
			tf := fset.File(fileAST.Pos())
			if tf == nil {
				return nil
			}
			lines := tf.LineCount()
			rep.CheckedFiles++
			if lines > rep.MaxFileLines {
				rep.MaxFileLines = lines
			}
			if lines > thresholdLines {
				rel, relErr := filepath.Rel(repoRoot, path)
				if relErr != nil {
					rel = path
				}
				rel = filepath.ToSlash(rel)
				rep.OversizedFiles = append(rep.OversizedFiles, FileLineMetric{
					Path:  rel,
					Lines: lines,
				})
				warnings = append(warnings, ArchitectureWarning{
					Rule:    "file_line_budget",
					Path:    rel,
					Message: fmt.Sprintf("Go file %q has %d lines, exceeding Agent Legibility budget of %d lines", rel, lines, thresholdLines),
				})
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}

	sort.Slice(rep.OversizedFiles, func(i, j int) bool {
		if rep.OversizedFiles[i].Lines != rep.OversizedFiles[j].Lines {
			return rep.OversizedFiles[i].Lines > rep.OversizedFiles[j].Lines
		}
		return rep.OversizedFiles[i].Path < rep.OversizedFiles[j].Path
	})
	return rep, warnings, nil
}

// checkAgentsMDDiet проверяет AGENTS.md на бюджет строк и оценочных токенов.
func checkAgentsMDDiet(repoRoot string, maxLines, maxTokens int) (*AgentsMDReport, []ArchitectureWarning, error) {
	rep := &AgentsMDReport{
		Path:         AgentsMDRelPath,
		MaxLines:     maxLines,
		MaxTokens:    maxTokens,
		WithinBudget: true,
	}
	fullPath := filepath.Join(repoRoot, AgentsMDRelPath)
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return rep, nil, nil
		}
		return nil, nil, err
	}

	content := string(raw)
	rep.Present = true
	rep.Lines = countLines(content)
	rep.EstimatedTokens = estimateTokens(content)

	var warnings []ArchitectureWarning
	if rep.Lines > maxLines {
		rep.WithinBudget = false
		warnings = append(warnings, ArchitectureWarning{
			Rule:    "agents_md_line_budget",
			Path:    AgentsMDRelPath,
			Message: fmt.Sprintf("%s has %d lines, exceeding diet budget of %d lines", AgentsMDRelPath, rep.Lines, maxLines),
		})
	}
	if rep.EstimatedTokens > maxTokens {
		rep.WithinBudget = false
		warnings = append(warnings, ArchitectureWarning{
			Rule:    "agents_md_token_budget",
			Path:    AgentsMDRelPath,
			Message: fmt.Sprintf("%s has ~%d estimated tokens, exceeding diet budget of %d tokens", AgentsMDRelPath, rep.EstimatedTokens, maxTokens),
		})
	}
	return rep, warnings, nil
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	n := strings.Count(s, "\n")
	if !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}

func estimateTokens(s string) int {
	runes := utf8.RuneCountInString(s)
	if runes == 0 {
		return 0
	}
	return (runes + 3) / 4
}
