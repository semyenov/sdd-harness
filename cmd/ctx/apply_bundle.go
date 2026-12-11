package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// BundleCopyOp описывает один файл, переносимый из openspec/changes/<slug>/bundle/.
type BundleCopyOp struct {
	RelSrc  string `json:"rel_src"`
	RelDst  string `json:"rel_dst"`
	SrcPath string `json:"src_path"`
	DstPath string `json:"dst_path"`
}

// BundleApplyPlan описывает детерминированный план переноса комплекта bundle/.
type BundleApplyPlan struct {
	Slug        string         `json:"slug"`
	WorktreeDir string         `json:"worktree_dir"`
	BundleDir   string         `json:"bundle_dir"`
	ApplyScript string         `json:"apply_script,omitempty"`
	Files       []BundleCopyOp `json:"files"`
}

type bundleCandidate struct {
	Slug        string
	WorktreeDir string
	ChangeDir   string
	BundleDir   string
}

func runApplyBundle(ctx context.Context, cli *CLI, c *ApplyCmd) error {
	repoDir, err := filepath.Abs(c.Dir)
	if err != nil {
		return err
	}
	candidates, err := discoverPendingBundles(ctx, repoDir, strings.TrimSpace(c.Change))
	if err != nil {
		return err
	}
	if len(candidates) == 0 {
		if slug := strings.TrimSpace(c.Change); slug != "" {
			return fmt.Errorf("комплект openspec/changes/%s/bundle/ не найден в %s и связанных worktrees", slug, repoDir)
		}
		if c.JSON {
			raw, _ := json.MarshalIndent(map[string]any{"status": "none", "bundles": []any{}}, "", "  ")
			fmt.Fprintln(cli.stdout(), string(raw))
			return nil
		}
		fmt.Fprintln(cli.stdout(), "Нет ожидающих комплектов bundle/ в текущем репозитории и worktrees.")
		return nil
	}
	if len(candidates) > 1 {
		var labels []string
		for _, cand := range candidates {
			labels = append(labels, fmt.Sprintf("%s (%s)", cand.Slug, cand.WorktreeDir))
		}
		return fmt.Errorf("найдено несколько комплектов bundle/ (%d): %s; уточните нужный через `ctx apply --bundle --change <slug>`",
			len(candidates), strings.Join(labels, ", "))
	}

	plan, err := planBundleCopy(candidates[0])
	if err != nil {
		return err
	}

	if c.DryRun {
		if c.JSON {
			raw, _ := json.MarshalIndent(map[string]any{"status": "dry_run", "plan": plan}, "", "  ")
			fmt.Fprintln(cli.stdout(), string(raw))
			return nil
		}
		printBundleApplyPlan(cli, plan, true)
		return nil
	}

	if err := executeBundlePlan(plan); err != nil {
		return err
	}

	if c.JSON {
		raw, _ := json.MarshalIndent(map[string]any{"status": "applied", "plan": plan}, "", "  ")
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Комплект %s применен в %s (файлов: %d); bundle/ удален.\n",
		plan.Slug, plan.WorktreeDir, len(plan.Files))
	for _, f := range plan.Files {
		fmt.Fprintf(cli.stdout(), "  - %s\n", f.RelDst)
	}
	return nil
}

func printBundleApplyPlan(cli *CLI, plan BundleApplyPlan, dryRun bool) {
	header := "План ctx apply --bundle"
	if dryRun {
		header = "План ctx apply --bundle (dry-run)"
	}
	fmt.Fprintf(cli.stdout(), "%s: %s (%s)\n", header, plan.Slug, plan.WorktreeDir)
	for _, f := range plan.Files {
		fmt.Fprintf(cli.stdout(), "  - %s -> %s\n", f.RelSrc, f.RelDst)
	}
	if plan.ApplyScript != "" {
		fmt.Fprintf(cli.stdout(), "  - удалить bundle/ и %s\n", filepath.Base(plan.ApplyScript))
	} else {
		fmt.Fprintln(cli.stdout(), "  - удалить bundle/")
	}
}

func discoverPendingBundles(ctx context.Context, repoDir, changeFilter string) ([]bundleCandidate, error) {
	roots := listGitWorktreeRoots(ctx, repoDir)
	seenRoot := make(map[string]bool, len(roots)+1)
	var orderedRoots []string
	addRoot := func(dir string) {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return
		}
		key := filepath.Clean(abs)
		if resolved, rErr := filepath.EvalSymlinks(key); rErr == nil {
			key = filepath.Clean(resolved)
		}
		if seenRoot[key] {
			return
		}
		seenRoot[key] = true
		orderedRoots = append(orderedRoots, key)
	}
	addRoot(repoDir)
	for _, r := range roots {
		addRoot(r)
	}

	var out []bundleCandidate
	for _, root := range orderedRoots {
		changesDir := filepath.Join(root, "openspec", "changes")
		entries, err := os.ReadDir(changesDir)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			name := ent.Name()
			if !ent.IsDir() || name == "archive" || strings.HasPrefix(name, ".") {
				continue
			}
			if changeFilter != "" && name != changeFilter {
				continue
			}
			changeDir := filepath.Join(changesDir, name)
			bundleDir := filepath.Join(changeDir, "bundle")
			info, sErr := os.Lstat(bundleDir)
			if sErr != nil {
				continue
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("небезопасный symlink вместо каталога bundle: %s", bundleDir)
			}
			if !info.IsDir() {
				continue
			}
			out = append(out, bundleCandidate{
				Slug:        name,
				WorktreeDir: root,
				ChangeDir:   changeDir,
				BundleDir:   bundleDir,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Slug != out[j].Slug {
			return out[i].Slug < out[j].Slug
		}
		return out[i].WorktreeDir < out[j].WorktreeDir
	})
	return out, nil
}

func listGitWorktreeRoots(ctx context.Context, repoDir string) []string {
	cmd := exec.CommandContext(ctx, "git", "worktree", "list", "--porcelain")
	cmd.Dir = repoDir
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var roots []string
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if after, ok := strings.CutPrefix(line, "worktree "); ok {
			p := strings.TrimSpace(after)
			if p != "" {
				roots = append(roots, p)
			}
		}
	}
	return roots
}

func planBundleCopy(cand bundleCandidate) (BundleApplyPlan, error) {
	wtDir := filepath.Clean(cand.WorktreeDir)
	if resolved, err := filepath.EvalSymlinks(wtDir); err == nil {
		wtDir = filepath.Clean(resolved)
	}
	ownedPaths := parseProposalOwnedPaths(filepath.Join(cand.ChangeDir, "proposal.md"))
	hasSkillMD := false
	if st, err := os.Lstat(filepath.Join(cand.BundleDir, "SKILL.md")); err == nil && st.Mode().IsRegular() {
		hasSkillMD = true
	}

	var relFiles []string
	err := filepath.WalkDir(cand.BundleDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("символическая ссылка запрещена в bundle/: %s", p)
		}
		if p == cand.BundleDir {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("неподдерживаемый тип файла в bundle/: %s", p)
		}
		rel, rErr := filepath.Rel(cand.BundleDir, p)
		if rErr != nil {
			return rErr
		}
		relSlash := filepath.ToSlash(rel)
		if !isSafeBundleRelPath(relSlash) {
			return fmt.Errorf("небезопасный относительный путь в bundle/: %s", relSlash)
		}
		relFiles = append(relFiles, relSlash)
		return nil
	})
	if err != nil {
		return BundleApplyPlan{}, err
	}
	if len(relFiles) == 0 {
		return BundleApplyPlan{}, fmt.Errorf("комплект %s пуст (нет файлов для переноса)", cand.BundleDir)
	}
	sort.Strings(relFiles)

	ops := make([]BundleCopyOp, 0, len(relFiles))
	for _, relSlash := range relFiles {
		dstRel, rErr := resolveBundleTargetRelPath(wtDir, relSlash, ownedPaths, hasSkillMD)
		if rErr != nil {
			return BundleApplyPlan{}, fmt.Errorf("файл %s: %w", relSlash, rErr)
		}
		dstAbs := filepath.Clean(filepath.Join(wtDir, filepath.FromSlash(dstRel)))
		if err := ensureTargetWithinWorktree(wtDir, dstAbs); err != nil {
			return BundleApplyPlan{}, err
		}
		ops = append(ops, BundleCopyOp{
			RelSrc:  relSlash,
			RelDst:  dstRel,
			SrcPath: filepath.Join(cand.BundleDir, filepath.FromSlash(relSlash)),
			DstPath: dstAbs,
		})
	}

	plan := BundleApplyPlan{
		Slug:        cand.Slug,
		WorktreeDir: wtDir,
		BundleDir:   cand.BundleDir,
		Files:       ops,
	}
	applyScript := filepath.Join(cand.ChangeDir, "apply.sh")
	if st, sErr := os.Lstat(applyScript); sErr == nil && st.Mode().IsRegular() {
		plan.ApplyScript = applyScript
	}
	return plan, nil
}

func parseProposalOwnedPaths(proposalPath string) []string {
	raw, err := os.ReadFile(proposalPath)
	if err != nil {
		return nil
	}
	lines := strings.Split(string(raw), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil
	}
	var owned []string
	inOwned := false
	for i := 1; i < len(lines); i++ {
		line := strings.TrimRight(lines[i], "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "---" {
			break
		}
		if rest, ok := strings.CutPrefix(trimmed, "owned_paths:"); ok {
			inOwned = true
			rest = strings.TrimSpace(rest)
			if strings.HasPrefix(rest, "[") && strings.HasSuffix(rest, "]") {
				inner := strings.TrimSpace(rest[1 : len(rest)-1])
				for part := range strings.SplitSeq(inner, ",") {
					if v := cleanOwnedPathToken(part); v != "" {
						owned = append(owned, v)
					}
				}
				inOwned = false
			}
			continue
		}
		if inOwned {
			if item, ok := strings.CutPrefix(trimmed, "-"); ok {
				if v := cleanOwnedPathToken(item); v != "" {
					owned = append(owned, v)
				}
				continue
			}
			if trimmed != "" && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
				inOwned = false
			}
		}
	}
	return owned
}

func cleanOwnedPathToken(raw string) string {
	v := strings.TrimSpace(raw)
	v = strings.Trim(v, `"'`)
	v = strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(v)), "./")
	v = strings.TrimSuffix(v, "/")
	if !isSafeBundleRelPath(v) {
		return ""
	}
	return v
}

func isSafeBundleRelPath(relSlash string) bool {
	if relSlash == "" || strings.HasPrefix(relSlash, "/") || strings.Contains(relSlash, "\\") {
		return false
	}
	cleaned := path.Clean(relSlash)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return false
	}
	for seg := range strings.SplitSeq(cleaned, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

func resolveBundleTargetRelPath(wtDir, relSlash string, ownedPaths []string, hasSkillMD bool) (string, error) {
	// 1. Если путь внутри bundle/ уже repo-относительный и совпадает с owned_paths (например, .agents/skills/ctx/SKILL.md).
	for _, op := range ownedPaths {
		if relSlash == op || strings.HasPrefix(relSlash, op+"/") {
			return path.Clean(relSlash), nil
		}
	}
	// 2. Если в owned_paths указан ровно один целевой каталог (например, .agents/skills/ctx).
	if len(ownedPaths) == 1 {
		op := ownedPaths[0]
		absOp := filepath.Join(wtDir, filepath.FromSlash(op))
		if st, err := os.Stat(absOp); (err == nil && st.IsDir()) || filepath.Ext(op) == "" {
			return path.Clean(path.Join(op, relSlash)), nil
		}
	}
	// 3. Fallback для skill-комплектов с корневым SKILL.md.
	if hasSkillMD {
		return path.Clean(path.Join(".agents/skills/ctx", relSlash)), nil
	}
	return "", errors.New("не удалось однозначно определить целевой каталог для bundle/ (проверьте owned_paths в proposal.md)")
}

func ensureTargetWithinWorktree(wtDir, dstAbs string) error {
	rel, err := filepath.Rel(wtDir, dstAbs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("целевой путь %s выходит за границы worktree %s", dstAbs, wtDir)
	}
	// Проверяем, что ни сам целевой файл, ни его существующие родительские каталоги не являются symlink за пределы worktree.
	cur := dstAbs
	for {
		if st, sErr := os.Lstat(cur); sErr == nil {
			if st.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("целевой путь проходит через symlink: %s", cur)
			}
			if resolved, rErr := filepath.EvalSymlinks(cur); rErr == nil {
				rRel, relErr := filepath.Rel(wtDir, filepath.Clean(resolved))
				if relErr != nil || rRel == ".." || strings.HasPrefix(rRel, ".."+string(filepath.Separator)) {
					return fmt.Errorf("целевой путь %s выходит за границы worktree через symlink", dstAbs)
				}
			}
		}
		if cur == wtDir {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return nil
}

func executeBundlePlan(plan BundleApplyPlan) error {
	for _, op := range plan.Files {
		if err := copyFileAtomically(op.SrcPath, op.DstPath); err != nil {
			return fmt.Errorf("копирование %s -> %s: %w", op.RelSrc, op.RelDst, err)
		}
	}
	if err := os.RemoveAll(plan.BundleDir); err != nil {
		return fmt.Errorf("удаление %s: %w", plan.BundleDir, err)
	}
	if plan.ApplyScript != "" {
		if err := os.Remove(plan.ApplyScript); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("удаление %s: %w", plan.ApplyScript, err)
		}
	}
	return nil
}

func copyFileAtomically(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return fmt.Errorf("неподдерживаемый источник: %s", src)
	}
	dstDir := filepath.Dir(dst)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp, err := os.CreateTemp(dstDir, ".ctx-bundle-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}
