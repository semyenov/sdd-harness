package openviking

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"
	"unicode"
)

// DirectoryEntry описывает один опубликованный ресурс для детерминированной генерации каталогов L0/L1.
type DirectoryEntry struct {
	URI           string
	Title         string
	Zone          string
	SourceVersion string
}

// SkillPublisher -- опциональная возможность OpenViking для установки записей SKILL.md.
type SkillPublisher interface {
	PutSkill(ctx context.Context, skillMarkdown string) error
}

// Slugify формирует ASCII-слаг имени файла в нижнем регистре, подходящий для путей viking://.
func Slugify(input string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(input)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
			// Пропускать не-ASCII буквы, чтобы сегменты пути URI оставались переносимыми.
			continue
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
		if b.Len() >= 48 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "item"
	}
	return out
}

// PublishDirectoryOverviews записывает детерминированные сводки L0 (.abstract.md) и L1 (.overview.md)
// для каждого каталога с опубликованными ресурсами в viking://resources/.
// Это делает OpenViking Studio сразу информативным, даже если ключ VLM не настроен.
func PublishDirectoryOverviews(ctx context.Context, pub Publisher, entries []DirectoryEntry) error {
	if pub == nil || len(entries) == 0 {
		return nil
	}
	const prefix = "viking://resources/"
	dirFiles := make(map[string][]DirectoryEntry)
	dirSubdirs := make(map[string]map[string]struct{})

	for _, e := range entries {
		if !strings.HasPrefix(e.URI, prefix) {
			continue
		}
		rel := strings.TrimPrefix(e.URI, prefix)
		base := path.Base(rel)
		if strings.HasPrefix(base, ".") {
			continue
		}
		dir := path.Dir(rel)
		if dir == "." {
			dir = ""
		}
		dirFiles[dir] = append(dirFiles[dir], e)

		// Зарегистрировать родительские каталоги вплоть до viking://resources.
		cur := dir
		for cur != "" {
			parent := path.Dir(cur)
			if parent == "." {
				parent = ""
			}
			if dirSubdirs[parent] == nil {
				dirSubdirs[parent] = make(map[string]struct{})
			}
			dirSubdirs[parent][path.Base(cur)] = struct{}{}
			cur = parent
		}
	}

	allDirs := make(map[string]struct{})
	for d := range dirFiles {
		allDirs[d] = struct{}{}
	}
	for d := range dirSubdirs {
		allDirs[d] = struct{}{}
	}
	sortedDirs := make([]string, 0, len(allDirs))
	for d := range allDirs {
		sortedDirs = append(sortedDirs, d)
	}
	sort.Strings(sortedDirs)

	for _, dir := range sortedDirs {
		files := dirFiles[dir]
		sort.Slice(files, func(i, j int) bool { return files[i].URI < files[j].URI })
		var subs []string
		for s := range dirSubdirs[dir] {
			subs = append(subs, s)
		}
		sort.Strings(subs)

		dirURI := "viking://resources"
		if dir != "" {
			dirURI = prefix + dir
		}

		abstract := BuildDirectoryAbstract(dir, len(files), subs)
		if indexer, ok := pub.(DirectoryIndexer); ok {
			if err := indexer.EnsureDirectoryIndex(ctx, dirURI, abstract); err != nil {
				return err
			}
			continue
		}
		overview := BuildDirectoryOverview(dirURI, dir, files, subs)

		if err := pub.PutResource(ctx, dirURI+"/.abstract.md", "", abstract, nil); err != nil {
			return err
		}
		if err := pub.PutResource(ctx, dirURI+"/.overview.md", "", overview, nil); err != nil {
			return err
		}
	}
	return nil
}

// BuildDirectoryAbstract формирует детерминированную L0-сводку каталога viking://resources.
func BuildDirectoryAbstract(dir string, fileCount int, subdirs []string) string {
	switch dir {
	case "":
		return fmt.Sprintf("Shared SDD Harness team context root (%d sections: %s).", len(subdirs), strings.Join(subdirs, ", "))
	case "specs":
		return fmt.Sprintf("OpenSpec capability specifications synced from Git (%d capabilities).", len(subdirs))
	case "git":
		return fmt.Sprintf("Sanitized Git repository documentation and OpenSpec artifacts (%d repositories).", len(subdirs))
	case "team":
		return "Admin-approved team architecture decisions, notes, and specification deltas."
	case "team/decisions":
		return fmt.Sprintf("Approved team decisions and notes published via SHA-256 governance (%d documents).", fileCount)
	case "confluence":
		return fmt.Sprintf("Sanitized Confluence Data Center documentation synced by space (%d spaces).", len(subdirs))
	default:
		if len(subdirs) > 0 && fileCount > 0 {
			return fmt.Sprintf("Context directory %s (%d documents, %d subdirectories).", dir, fileCount, len(subdirs))
		}
		if len(subdirs) > 0 {
			return fmt.Sprintf("Context directory %s (%d subdirectories: %s).", dir, len(subdirs), strings.Join(subdirs, ", "))
		}
		return fmt.Sprintf("Context directory %s (%d documents).", dir, fileCount)
	}
}

// BuildDirectoryOverview формирует детерминированный L1-обзор каталога viking://resources.
func BuildDirectoryOverview(dirURI, dir string, files []DirectoryEntry, subdirs []string) string {
	var b strings.Builder
	heading := dir
	if heading == "" {
		heading = "Shared Team Context (viking://resources)"
	}
	fmt.Fprintf(&b, "# %s\n\n", heading)
	fmt.Fprintf(&b, "%s\n\n", BuildDirectoryAbstract(dir, len(files), subdirs))

	if len(subdirs) > 0 {
		b.WriteString("## Subdirectories\n\n")
		for _, s := range subdirs {
			fmt.Fprintf(&b, "- `%s/%s/`\n", dirURI, s)
		}
		b.WriteString("\n")
	}
	if len(files) > 0 {
		b.WriteString("## Documents\n\n")
		for _, f := range files {
			ver := f.SourceVersion
			if len(ver) > 12 {
				ver = ver[:12]
			}
			title := f.Title
			if title == "" {
				title = path.Base(f.URI)
			}
			if ver != "" {
				fmt.Fprintf(&b, "- **%s** (`%s`, version `%s`)\n", title, path.Base(f.URI), ver)
			} else {
				fmt.Fprintf(&b, "- **%s** (`%s`)\n", title, path.Base(f.URI))
			}
		}
	}
	return b.String()
}

// BuiltinSkills возвращает переиспользуемые навыки агентов SDD/OpenSpec, устанавливаемые в viking://agent/skills/.
func BuiltinSkills() []string {
	return []string{
		`---
name: openspec-authoring
description: Author, structure, and validate OpenSpec changes before coding in sdd-harness.
---
# OpenSpec Authoring Workflow

1. Read existing capabilities under ` + "`openspec/specs/`" + ` and active changes under ` + "`openspec/changes/`" + `.
2. Create ` + "`openspec/changes/<change-slug>/`" + ` with:
   - ` + "`proposal.md`" + ` (Why, What Changes, Non-Goals)
   - ` + "`design.md`" + ` (Architecture, Contracts, Risks)
   - ` + "`tasks.md`" + ` (Phased checklist with explicit verification commands)
   - ` + "`specs/<capability>/spec.md`" + ` with ` + "`## ADDED Requirements`" + ` and ` + "`#### Scenario:`" + ` (` + "`GIVEN`/`WHEN`/`THEN`" + `)
3. Run ` + "`ctx spec validate --dir .`" + ` until zero errors remain.
4. Keep production code untouched while worktree phase is ` + "`spec`" + `; switch to ` + "`implement`" + ` only after the spec is validated and approved.
`,
		`---
name: sdd-harness-verification
description: Run deterministic Stop-gate checks, avoid secret/PII leaks, and record verifiable admissions.
---
# SDD Harness Verification Rules

1. Never place credentials, tokens, private keys, or unredacted Russian PII (INN, OGRN, SNILS, passport, phone) in code, tests, docs, or proposals.
2. Keep ` + "`cmd/harness-hook`" + `, ` + "`internal/hookwire`" + `, and ` + "`internal/adapters/*`" + ` strictly Go standard-library only.
3. Before finishing an implementation task, run every command in ` + "`.harness/checks.json`" + ` (` + "`go vet ./...`" + `, ` + "`go test -race ./...`" + `).
4. Record deterministic admissions bound to ` + "`(spec_id, spec_sha256, commit_sha)`" + ` so reviewers can audit verification evidence.
`,
		`---
name: team-context-publishing
description: Query shared team context via MCP and propose verified architecture decisions for SHA-256 admin approval.
---
# Shared Team Context Protocol

1. Search confirmed documentation and team decisions first via ` + "`sdd_search_context`" + ` or OpenViking ` + "`viking://resources/`" + ` L0/L1/L2 endpoints.
2. Cite exact ` + "`viking://`" + ` URIs and ` + "`source_version`" + ` commit/page versions when making architectural recommendations.
3. Submit reusable team decisions or spec deltas via ` + "`sdd_propose_note`" + ` (` + "`POST /api/v1/proposals`" + `); never bypass admin SHA-256 review.
4. If a spec drifts (` + "`SPEC DRIFT DETECTED`" + ` in ` + "`.context/brief.md`" + `), re-sync context before continuing implementation.
`,
	}
}

// PublishBuiltinSkills устанавливает встроенные навыки SDD/OpenSpec, если pub поддерживает PutSkill.
func PublishBuiltinSkills(ctx context.Context, pub Publisher) error {
	sp, ok := pub.(SkillPublisher)
	if !ok || sp == nil {
		return nil
	}
	for _, skillMD := range BuiltinSkills() {
		if err := sp.PutSkill(ctx, skillMD); err != nil {
			return err
		}
	}
	return nil
}
