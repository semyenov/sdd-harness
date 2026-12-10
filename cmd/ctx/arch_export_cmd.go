package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

// ArchExportCmd implements `ctx arch export --format structurizr|mermaid [--dir .] [--out <file>]`.
type ArchExportCmd struct {
	Format string `name:"format" required:"" enum:"structurizr,mermaid" help:"Формат экспорта: structurizr или mermaid"`
	Dir    string `name:"dir" default:"." help:"Каталог репозитория или worktree"`
	Out    string `name:"out" help:"Путь к файлу для сохранения (если не задан, вывод в stdout)"`
}

func (c *ArchExportCmd) Run(cli *CLI) error {
	m, err := openspec.LoadArchitecture(c.Dir)
	if err != nil {
		return fmt.Errorf("загрузка %s: %w", openspec.ArchitectureManifestRelPath, err)
	}
	rendered, err := openspec.ExportArchitecture(m, c.Format)
	if err != nil {
		return err
	}
	outPath := strings.TrimSpace(c.Out)
	if outPath == "" {
		_, err = io.WriteString(cli.stdout(), rendered)
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return fmt.Errorf("создание каталога для %s: %w", outPath, err)
	}
	if err := os.WriteFile(outPath, []byte(rendered), 0o644); err != nil {
		return fmt.Errorf("запись %s: %w", outPath, err)
	}
	return nil
}

// RunC4DriftCheck runs C1/C2 drift verification for a repository, writes either text or JSON
// summary to out/errOut, and returns an error when error-severity drift is detected.
func RunC4DriftCheck(dir string, asJSON bool, out, errOut io.Writer) (*openspec.C4DriftReport, error) {
	m, err := openspec.LoadArchitecture(dir)
	if err != nil {
		return nil, fmt.Errorf("загрузка %s: %w", openspec.ArchitectureManifestRelPath, err)
	}
	rep, err := openspec.CheckC4Drift(dir, m)
	if err != nil {
		return nil, err
	}
	if asJSON {
		raw, mErr := json.MarshalIndent(rep, "", "  ")
		if mErr != nil {
			return rep, mErr
		}
		fmt.Fprintln(out, string(raw))
	} else {
		fmt.Fprintf(out, "C1/C2-дрейф: status=%s, entrypoints=%d, exposes=%d, findings=%d\n",
			rep.Status, rep.CheckedEntrypoints, rep.CheckedExposes, len(rep.Findings))
		for _, f := range rep.Findings {
			fmt.Fprintf(errOut, "  - [%s:%s] %s: %s\n", f.Severity, f.Rule, f.Subject, f.Message)
		}
	}
	if rep.Status == openspec.C4DriftStatusDetected {
		return rep, fmt.Errorf("обнаружен C1/C2-дрейф архитектуры (нарушений: %d)", countDriftErrors(rep.Findings))
	}
	return rep, nil
}

func countDriftErrors(findings []openspec.C4DriftFinding) int {
	n := 0
	for _, f := range findings {
		if f.Severity == openspec.DriftSeverityError {
			n++
		}
	}
	return n
}
