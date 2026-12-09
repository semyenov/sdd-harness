package ctxclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/gitops"
)

const (
	codexMCPBeginMarker       = "# BEGIN ctx-mcp"
	codexMCPEndMarker         = "# END ctx-mcp"
	legacyCodexMCPBeginMarker = "# BEGIN sdd-harness-mcp"
	legacyCodexMCPEndMarker   = "# END sdd-harness-mcp"
)

func configureMCPClients(homeDir, baseURL, token string) (string, string, error) {
	mcpURL := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/mcp"

	// 1. agy: ~/.gemini/config/mcp_config.json (preserving existing MCP servers)
	agyPath := filepath.Join(homeDir, ".gemini", "config", "mcp_config.json")
	if err := os.MkdirAll(filepath.Dir(agyPath), 0o755); err != nil {
		return "", "", err
	}
	doc := map[string]any{}
	if raw, err := os.ReadFile(agyPath); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		_ = json.Unmarshal(raw, &doc)
	}
	servers, ok := doc["mcpServers"].(map[string]any)
	if !ok || servers == nil {
		servers = map[string]any{}
	}
	entry := map[string]any{
		"serverUrl": mcpURL,
	}
	if strings.TrimSpace(token) != "" {
		entry["headers"] = map[string]string{
			"Authorization": "Bearer " + strings.TrimSpace(token),
		}
	}
	delete(servers, "sdd-control-plane")
	servers["ctx"] = entry
	doc["mcpServers"] = servers
	rawJSON, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", "", err
	}
	rawJSON = append(rawJSON, '\n')
	if err := os.WriteFile(agyPath, rawJSON, 0o600); err != nil {
		return "", "", err
	}

	// 2. codex: ~/.codex/config.toml (idempotent managed block; migrates legacy sdd-harness-mcp block)
	codexPath := filepath.Join(homeDir, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(codexPath), 0o755); err != nil {
		return "", "", err
	}
	existing := ""
	if raw, err := os.ReadFile(codexPath); err == nil {
		existing = string(raw)
	}
	block := strings.Join([]string{
		codexMCPBeginMarker,
		"[mcp_servers.ctx]",
		fmt.Sprintf("url = %q", mcpURL),
		`bearer_token_env_var = "CONTROL_PLANE_TOKEN"`,
		codexMCPEndMarker,
	}, "\n")
	if strings.Contains(existing, legacyCodexMCPBeginMarker) && !strings.Contains(existing, codexMCPBeginMarker) {
		existing = upsertManagedBlock(existing, legacyCodexMCPBeginMarker, legacyCodexMCPEndMarker, block)
	} else {
		existing = upsertManagedBlock(existing, codexMCPBeginMarker, codexMCPEndMarker, block)
	}
	if err := os.WriteFile(codexPath, []byte(existing), 0o600); err != nil {
		return "", "", err
	}
	return agyPath, codexPath, nil
}

func upsertManagedBlock(content, beginMarker, endMarker, block string) string {
	start := strings.Index(content, beginMarker)
	end := strings.Index(content, endMarker)
	if start >= 0 && end >= start {
		end += len(endMarker)
		out := content[:start] + block + content[end:]
		if !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		return out
	}
	trimmed := strings.TrimRight(content, "\n")
	if trimmed == "" {
		return block + "\n"
	}
	return trimmed + "\n\n" + block + "\n"
}

func ensureGitInfoExclude(repoDir string, patterns []string) (string, error) {
	gitCommon := filepath.Join(repoDir, ".git")
	if out, _, err := gitops.RunReadOnly(context.Background(), repoDir, "rev-parse", "--git-common-dir"); err == nil && strings.TrimSpace(out) != "" {
		p := strings.TrimSpace(out)
		if !filepath.IsAbs(p) {
			p = filepath.Join(repoDir, p)
		}
		gitCommon = filepath.Clean(p)
	}
	excludePath := filepath.Join(gitCommon, "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
		return "", err
	}
	existing := ""
	if raw, err := os.ReadFile(excludePath); err == nil {
		existing = string(raw)
	}
	lines := strings.Split(existing, "\n")
	seen := make(map[string]bool, len(lines))
	for _, l := range lines {
		seen[strings.TrimSpace(l)] = true
	}
	var toAdd []string
	for _, pat := range patterns {
		if !seen[pat] {
			toAdd = append(toAdd, pat)
		}
	}
	if len(toAdd) == 0 {
		return excludePath, nil
	}
	var b strings.Builder
	b.WriteString(strings.TrimRight(existing, "\n"))
	if b.Len() > 0 {
		b.WriteString("\n")
	}
	for _, pat := range toAdd {
		b.WriteString(pat)
		b.WriteString("\n")
	}
	if err := os.WriteFile(excludePath, []byte(b.String()), 0o644); err != nil {
		return "", err
	}
	return excludePath, nil
}

// CleanStaleGitLocks удаляет только 0-байтные файлы index.lock старше minAge в .git/ и .git/worktrees/*/.
func CleanStaleGitLocks(repoDir string, minAge time.Duration) ([]string, error) {
	if minAge <= 0 {
		minAge = 10 * time.Minute
	}
	absDir, err := filepath.Abs(repoDir)
	if err != nil {
		return nil, err
	}
	gitDir := filepath.Join(absDir, ".git")
	if out, _, err := gitops.RunReadOnly(context.Background(), absDir, "rev-parse", "--git-common-dir"); err == nil && strings.TrimSpace(out) != "" {
		p := strings.TrimSpace(out)
		if !filepath.IsAbs(p) {
			p = filepath.Join(absDir, p)
		}
		gitDir = filepath.Clean(p)
	}
	candidates := []string{filepath.Join(gitDir, "index.lock")}
	if wtEntries, err := os.ReadDir(filepath.Join(gitDir, "worktrees")); err == nil {
		for _, e := range wtEntries {
			if e.IsDir() {
				candidates = append(candidates, filepath.Join(gitDir, "worktrees", e.Name(), "index.lock"))
			}
		}
	}
	cutoff := time.Now().Add(-minAge)
	var removed []string
	for _, lockPath := range candidates {
		info, err := os.Stat(lockPath)
		if err != nil || info.IsDir() {
			continue
		}
		if info.Size() == 0 && info.ModTime().Before(cutoff) {
			if err := os.Remove(lockPath); err == nil {
				removed = append(removed, lockPath)
			}
		}
	}
	return removed, nil
}

// CheckServerVersion возвращает версию сервера ctx-serve из /api/v1/version (best-effort).
func CheckServerVersion(ctx context.Context, baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return ""
	}
	cl := &http.Client{Timeout: 2 * time.Second}
	ver, err := fetchServerVersion(ctx, cl, base)
	if err != nil || ver == nil {
		return ""
	}
	return strings.TrimSpace(ver.Version)
}
