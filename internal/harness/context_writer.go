package harness

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

const (
	// StateDirName -- канонический локальный каталог состояния worktree (.ctx).
	StateDirName = ".ctx"
	// LegacyStateDirName -- устаревший каталог .context для fallback-чтения.
	LegacyStateDirName  = ".context"
	shardThresholdBytes = 12 * 1024
	maxMaterialBytes    = 120 * 1024
)

// StateFilePath возвращает путь к файлу в .ctx/ (или в устаревшем .context/, если .ctx/ еще не создан).
func StateFilePath(worktreeRoot string, rel ...string) string {
	primaryArgs := append([]string{worktreeRoot, StateDirName}, rel...)
	primary := filepath.Join(primaryArgs...)
	if _, err := os.Stat(primary); err == nil {
		return primary
	}
	legacyArgs := append([]string{worktreeRoot, LegacyStateDirName}, rel...)
	legacy := filepath.Join(legacyArgs...)
	if _, err := os.Stat(legacy); err == nil {
		return legacy
	}
	return primary
}

// SessionFilePath возвращает путь к session.json (.ctx/session.json с fallback на .context/session.json).
func SessionFilePath(worktreeRoot string) string {
	return StateFilePath(worktreeRoot, "session.json")
}

// HasSessionFile сообщает, существует ли session.json в .ctx/ или устаревшем .context/.
func HasSessionFile(worktreeRoot string) bool {
	if _, err := os.Stat(filepath.Join(worktreeRoot, StateDirName, "session.json")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(worktreeRoot, LegacyStateDirName, "session.json")); err == nil {
		return true
	}
	return false
}

// ContextMaterial -- материализованный документ, размещенный в .context/materials/.
type ContextMaterial struct {
	Ref       string
	Title     string
	Source    string
	VikingURI string
	SHA256    string
	Body      string
}

// MaterialIndex связывает автоматически выбранные материалы с исходным изменением.
type MaterialIndex struct {
	TaskDocPath string            `json:"task_doc_path"`
	SpecSlug    string            `json:"spec_slug"`
	Items       []ContextMaterial `json:"items"`
}

// BriefInput содержит все входные данные, необходимые для материализации .context/ внутри worktree.
type BriefInput struct {
	WorktreeRoot string
	SessionID    string
	Phase        contracts.SDDPhase
	SpecSlug     string
	SpecTitle    string
	SpecSHA256   string
	SpecBody     string
	SpecDrifted  bool
	LatestSeq    int64
	DeltaSummary string
	TaskID       string
	TaskKey      string
	TaskTitle    string
	TaskRepoName string
	TaskRepoRole string
	TaskDocPath       string
	TaskURI           string
	Materials         []ContextMaterial
	PreserveMaterials bool
}

// BriefResult суммирует записанные файлы .context/.
type BriefResult struct {
	BriefPath     string
	SpecPath      string
	MaterialsDir  string
	MaterialCount int
	ShardedCount  int
}

var nonSlugRe = regexp.MustCompile(`[^a-z0-9а-яё_-]+`)

// ExtractMarkdownTOC разбирает заголовки через goldmark для построения оглавления навигации уровня L1.
func ExtractMarkdownTOC(markdown string) []contracts.TOCEntry {
	src := []byte(markdown)
	doc := goldmark.DefaultParser().Parse(text.NewReader(src))
	var entries []contracts.TOCEntry
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		h, ok := n.(*ast.Heading)
		if !ok {
			return ast.WalkContinue, nil
		}
		var buf bytes.Buffer
		for c := h.FirstChild(); c != nil; c = c.NextSibling() {
			if seg, ok := c.(*ast.Text); ok {
				buf.Write(seg.Segment.Value(src))
			} else if code, ok := c.(*ast.CodeSpan); ok {
				for cc := code.FirstChild(); cc != nil; cc = cc.NextSibling() {
					if seg, ok := cc.(*ast.Text); ok {
						buf.Write(seg.Segment.Value(src))
					}
				}
			}
		}
		title := strings.TrimSpace(buf.String())
		if title == "" {
			return ast.WalkContinue, nil
		}
		lineNum := 1
		if h.Lines() != nil && h.Lines().Len() > 0 {
			offset := h.Lines().At(0).Start
			lineNum = bytes.Count(src[:offset], []byte("\n")) + 1
		}
		entries = append(entries, contracts.TOCEntry{
			Level: h.Level,
			Title: title,
			Slug:  slugify(title),
			Line:  lineNum,
		})
		return ast.WalkContinue, nil
	})
	return entries
}

// MaterializeContext записывает .ctx/{brief.md,spec.md,materials/} внутри worktree
// и регистрирует .ctx/ в .git/info/exclude, чтобы git status оставался чистым.
func MaterializeContext(in BriefInput) (*BriefResult, error) {
	if in.WorktreeRoot == "" {
		return nil, fmt.Errorf("worktree root is required")
	}
	if err := EnsureGitExclude(in.WorktreeRoot, StateDirName+"/"); err != nil {
		return nil, fmt.Errorf("ensure git exclude: %w", err)
	}

	ctxDir := filepath.Join(in.WorktreeRoot, StateDirName)
	matDir := filepath.Join(ctxDir, "materials")
	preserve := in.PreserveMaterials && len(in.Materials) == 0
	if !preserve {
		if err := os.RemoveAll(matDir); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(matDir, 0o755); err != nil {
		return nil, err
	}

	specPath := filepath.Join(ctxDir, "spec.md")
	if in.SpecBody != "" {
		if err := os.WriteFile(specPath, []byte(in.SpecBody), 0o644); err != nil {
			return nil, err
		}
	}

	materialCount := len(in.Materials)
	shardedCount := 0
	var indexLines []string
	if preserve {
		indexLines, materialCount, shardedCount = collectExistingMaterialIndex(in.WorktreeRoot, ctxDir, matDir)
	} else {
		for i, m := range in.Materials {
			num := fmt.Sprintf("%02d", i+1)
			base := fmt.Sprintf("%s-%s", num, slugify(m.Title))
			body := truncateUTF8(m.Body, maxMaterialBytes)
			relFile := filepath.Join(StateDirName, "materials", base+".md")
			absFile := filepath.Join(in.WorktreeRoot, relFile)

			header := fmt.Sprintf("# %s\n\n- Source: %s\n- Viking URI: %s\n- SHA-256: %s\n\n", m.Title, m.Source, m.VikingURI, m.SHA256)
			if len(body) > shardThresholdBytes {
				shards := splitByH2(body)
				if len(shards) > 1 {
					shardedCount++
					shardDir := filepath.Join(matDir, base+".shards")
					if err := os.MkdirAll(shardDir, 0o755); err != nil {
						return nil, err
					}
					var tocBuf strings.Builder
					tocBuf.WriteString(header)
					tocBuf.WriteString("## Shards (L1 Index)\n\n")
					for si, sh := range shards {
						sName := fmt.Sprintf("%02d-%s.md", si+1, slugify(sh.title))
						sAbs := filepath.Join(shardDir, sName)
						if err := os.WriteFile(sAbs, []byte(sh.content), 0o644); err != nil {
							return nil, err
						}
						fmt.Fprintf(&tocBuf, "- [%s](%s/%s) (%d bytes)\n", sh.title, base+".shards", sName, len(sh.content))
					}
					if err := os.WriteFile(absFile, []byte(tocBuf.String()), 0o644); err != nil {
						return nil, err
					}
					indexLines = append(indexLines, fmt.Sprintf("- `%s` -- %s (sharded: %d sections, sha: `%s`)", filepath.ToSlash(relFile), m.Title, len(shards), shortSHA(m.SHA256)))
					continue
				}
			}

			if err := os.WriteFile(absFile, []byte(header+body+"\n"), 0o644); err != nil {
				return nil, err
			}
			indexLines = append(indexLines, fmt.Sprintf("- `%s` -- %s (%d bytes, sha: `%s`)", filepath.ToSlash(relFile), m.Title, len(body), shortSHA(m.SHA256)))
		}

		// Поля принадлежности позволяют различать изменения, использующие общий checkout.
		index := MaterialIndex{TaskDocPath: in.TaskDocPath, SpecSlug: in.SpecSlug}
		for _, item := range in.Materials {
			if strings.HasPrefix(item.Ref, "linked-") {
				continue
			}
			item.Body = truncateUTF8(item.Body, maxMaterialBytes)
			index.Items = append(index.Items, item)
		}
		encoded, err := json.Marshal(index)
		if err != nil {
			return nil, err
		}
		if err = os.WriteFile(filepath.Join(matDir, "index.json"), encoded, 0600); err != nil {
			return nil, err
		}
	}

	var brief strings.Builder
	brief.WriteString("# SDD Harness Context Brief\n\n")
	fmt.Fprintf(&brief, "- Session: `%s`\n", in.SessionID)
	fmt.Fprintf(&brief, "- Phase: `%s`\n", in.Phase)
	fmt.Fprintf(&brief, "- Synced Event Seq: `%d`\n", in.LatestSeq)
	fmt.Fprintf(&brief, "- Updated At: `%s`\n", time.Now().UTC().Format(time.RFC3339))
	if in.SpecSlug != "" {
		fmt.Fprintf(&brief, "- Pinned Spec: `%s` (%s) sha256=`%s`\n", in.SpecSlug, in.SpecTitle, in.SpecSHA256)
		brief.WriteString("- Spec File: `.ctx/spec.md`\n")
	}
	if strings.TrimSpace(in.TaskID) != "" {
		fmt.Fprintf(&brief, "- Task ID: `%s`\n", strings.TrimSpace(in.TaskID))
	}
	if in.TaskKey != "" || in.TaskTitle != "" {
		taskLabel := strings.TrimSpace(in.TaskKey + " " + in.TaskTitle)
		fmt.Fprintf(&brief, "- Linked Task: `%s`", taskLabel)
		if in.TaskRepoName != "" || in.TaskRepoRole != "" {
			fmt.Fprintf(&brief, " (repo=%s role=%s)", in.TaskRepoName, in.TaskRepoRole)
		}
		brief.WriteByte('\n')
	}
	if in.TaskDocPath != "" {
		fmt.Fprintf(&brief, "- Task Document: `%s`\n", in.TaskDocPath)
	}
	if in.TaskURI != "" {
		fmt.Fprintf(&brief, "- Task URI: `%s`\n", in.TaskURI)
	}
	if in.SpecDrifted {
		brief.WriteString("\n## WARNING: SPEC DRIFT DETECTED\n\nThe pinned specification has a newer revision in control-plane. Review `.ctx/spec.md` and re-align before finalizing implementation.\n")
	}
	if in.DeltaSummary != "" {
		brief.WriteString("\n## Latest Team Update\n\n")
		brief.WriteString(in.DeltaSummary)
		brief.WriteString("\n")
	}
	brief.WriteString("\n## Materialized Context Files\n\n")
	if len(indexLines) == 0 {
		brief.WriteString("(none)\n")
	} else {
		brief.WriteString(strings.Join(indexLines, "\n"))
		brief.WriteString("\n")
	}

	briefPath := filepath.Join(ctxDir, "brief.md")
	if err := os.WriteFile(briefPath, []byte(brief.String()), 0o644); err != nil {
		return nil, err
	}
	return &BriefResult{
		BriefPath:     briefPath,
		SpecPath:      specPath,
		MaterialsDir:  matDir,
		MaterialCount: materialCount,
		ShardedCount:  shardedCount,
	}, nil
}

func collectExistingMaterialIndex(worktreeRoot, ctxDir, matDir string) ([]string, int, int) {
	existingByRel := map[string]string{}
	if raw, err := os.ReadFile(filepath.Join(ctxDir, "brief.md")); err == nil {
		inSection := false
		for _, line := range strings.Split(string(raw), "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "## Materialized Context Files" {
				inSection = true
				continue
			}
			if inSection && strings.HasPrefix(trimmed, "## ") {
				break
			}
			if !inSection || !strings.HasPrefix(trimmed, "- `") {
				continue
			}
			rest := strings.TrimPrefix(trimmed, "- `")
			end := strings.IndexByte(rest, '`')
			if end > 0 {
				existingByRel[rest[:end]] = trimmed
			}
		}
	}

	entries, err := os.ReadDir(matDir)
	if err != nil {
		return nil, 0, 0
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	lines := make([]string, 0, len(names))
	shardedCount := 0
	for _, name := range names {
		rel := filepath.ToSlash(filepath.Join(StateDirName, "materials", name))
		if line, ok := existingByRel[rel]; ok {
			lines = append(lines, line)
			if strings.Contains(line, "(sharded:") {
				shardedCount++
			}
			continue
		}
		size := int64(0)
		if fi, err := os.Stat(filepath.Join(worktreeRoot, rel)); err == nil {
			size = fi.Size()
		}
		lines = append(lines, fmt.Sprintf("- `%s` (%d bytes)", rel, size))
	}
	return lines, len(names), shardedCount
}

// EnsureGitExclude добавляет запись в файл info/exclude репозитория или связанного worktree.
func EnsureGitExclude(worktreeRoot, entry string) error {
	excludePath, err := resolveGitExcludePath(worktreeRoot)
	if err != nil || excludePath == "" {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
		return err
	}
	existing, _ := os.ReadFile(excludePath)
	for _, line := range strings.Split(string(existing), "\n") {
		if strings.TrimSpace(line) == entry {
			return nil
		}
	}
	var buf bytes.Buffer
	buf.Write(existing)
	if len(existing) > 0 && !bytes.HasSuffix(existing, []byte("\n")) {
		buf.WriteByte('\n')
	}
	buf.WriteString(entry)
	buf.WriteString("\n")
	return os.WriteFile(excludePath, buf.Bytes(), 0o644)
}

func resolveGitExcludePath(worktreeRoot string) (string, error) {
	dotGit := filepath.Join(worktreeRoot, ".git")
	info, err := os.Stat(dotGit)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	if info.IsDir() {
		return filepath.Join(dotGit, "info", "exclude"), nil
	}
	raw, err := os.ReadFile(dotGit)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "gitdir:") {
			gitDir := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
			if !filepath.IsAbs(gitDir) {
				gitDir = filepath.Join(worktreeRoot, gitDir)
			}
			commonFile := filepath.Join(gitDir, "commondir")
			if commonRaw, err := os.ReadFile(commonFile); err == nil {
				common := strings.TrimSpace(string(commonRaw))
				if common != "" {
					if !filepath.IsAbs(common) {
						common = filepath.Join(gitDir, common)
					}
					return filepath.Join(common, "info", "exclude"), nil
				}
			}
			return filepath.Join(gitDir, "info", "exclude"), nil
		}
	}
	return "", nil
}

type mdShard struct {
	title   string
	content string
}

func splitByH2(body string) []mdShard {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	var shards []mdShard
	var curTitle string
	var curLines []string
	inFence := false

	flush := func() {
		if len(curLines) == 0 {
			return
		}
		t := curTitle
		if t == "" {
			t = "overview"
		}
		shards = append(shards, mdShard{title: t, content: strings.TrimSpace(strings.Join(curLines, "\n")) + "\n"})
		curLines = nil
	}

	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
		}
		if !inFence && strings.HasPrefix(line, "## ") {
			flush()
			curTitle = strings.TrimSpace(strings.TrimPrefix(line, "## "))
		}
		curLines = append(curLines, line)
	}
	flush()
	return shards
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = nonSlugRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 48 {
		end := 48
		for end > 0 && !utf8.RuneStart(s[end]) {
			end--
		}
		s = strings.TrimRight(s[:end], "-")
	}
	if s == "" {
		return "item"
	}
	return s
}

func shortSHA(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end] + "\n\n... (truncated)\n"
}
