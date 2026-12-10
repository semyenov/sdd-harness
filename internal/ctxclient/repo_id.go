package ctxclient

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"gopkg.in/yaml.v3"
)

// HeaderRepoID -- HTTP-заголовок для передачи идентификатора репозитория в control-plane и MCP.
const HeaderRepoID = "X-CTX-Repo-ID"

// SanitizeRepoID очищает идентификатор репозитория от пробелов и управляющих символов.
func SanitizeRepoID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// ResolveRepoID детерминированно определяет идентификатор репозитория по приоритету:
// 1) явный параметр explicit (флаг --repo),
// 2) поле repo_id в openspec/architecture.yaml,
// 3) поле repo_id в .ctx/session.json,
// 4) имя корневого каталога git-репозитория.
func ResolveRepoID(dir, explicit string) string {
	if id := SanitizeRepoID(explicit); id != "" {
		return id
	}
	target := strings.TrimSpace(dir)
	if target == "" {
		target = "."
	}
	absDir, err := filepath.Abs(target)
	if err != nil {
		absDir = target
	}

	gitRoot := resolveGitRoot(absDir)
	searchDirs := []string{absDir}
	if gitRoot != "" && gitRoot != absDir {
		searchDirs = []string{gitRoot, absDir}
	}

	for _, d := range searchDirs {
		if id := readRepoIDFromArchitecture(d); id != "" {
			return id
		}
	}

	if id := readRepoIDFromSession(absDir, gitRoot); id != "" {
		return id
	}

	if gitRoot != "" {
		if id := repoIDFromGitDir(absDir, gitRoot); id != "" {
			return id
		}
	}
	return ""
}

func readRepoIDFromArchitecture(dir string) string {
	path := filepath.Join(dir, openspec.ArchitectureManifestRelPath)
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var doc struct {
		RepoID string `yaml:"repo_id"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return ""
	}
	return SanitizeRepoID(doc.RepoID)
}

func readRepoIDFromSession(startDir, stopDir string) string {
	cur := startDir
	for {
		for _, rel := range []string{filepath.Join(".ctx", "session.json"), filepath.Join(".context", "session.json")} {
			raw, err := os.ReadFile(filepath.Join(cur, rel))
			if err != nil {
				continue
			}
			var sess struct {
				RepoID   string `json:"repo_id"`
				RepoName string `json:"repo_name"`
			}
			if err := json.Unmarshal(raw, &sess); err != nil {
				continue
			}
			if id := SanitizeRepoID(sess.RepoID); id != "" {
				return id
			}
			if id := SanitizeRepoID(sess.RepoName); id != "" {
				return id
			}
		}
		if stopDir != "" && cur == stopDir {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}

func resolveGitRoot(dir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--show-toplevel")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return ""
	}
	root := strings.TrimSpace(out.String())
	if root == "" {
		return ""
	}
	if abs, err := filepath.Abs(root); err == nil {
		return abs
	}
	return root
}

func repoIDFromGitDir(dir, gitRoot string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--git-common-dir")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err == nil {
		common := strings.TrimSpace(out.String())
		if common != "" {
			if !filepath.IsAbs(common) {
				common = filepath.Join(dir, common)
			}
			common = filepath.Clean(common)
			if filepath.Base(common) == ".git" {
				if base := SanitizeRepoID(filepath.Base(filepath.Dir(common))); base != "" && base != "." && base != string(filepath.Separator) {
					return base
				}
			}
		}
	}
	base := SanitizeRepoID(filepath.Base(gitRoot))
	if base == "." || base == string(filepath.Separator) {
		return ""
	}
	return base
}
