package ctxclient

import (
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// ResolveLocalToken возвращает bearer-токен control-plane без записи в UserConfig и без логирования:
//  1. Явно переданный токен (--token / CONTROL_PLANE_TOKEN).
//  2. Переменная окружения AGENT_CONTROL_PLANE_TOKEN.
//  3. Локальный deploy/docker/.env (поиск вверх от searchDir и каталога бинарника) --
//     строго только если baseURL указывает на loopback (127.0.0.1, localhost, ::1).
func ResolveLocalToken(baseURL, explicitToken, searchDir string) string {
	if tok := strings.TrimSpace(explicitToken); tok != "" {
		return tok
	}
	if tok := strings.TrimSpace(os.Getenv("CONTROL_PLANE_TOKEN")); tok != "" {
		return tok
	}
	if tok := strings.TrimSpace(os.Getenv("AGENT_CONTROL_PLANE_TOKEN")); tok != "" {
		return tok
	}
	if !isLoopbackURL(baseURL) {
		return ""
	}
	var roots []string
	if d := strings.TrimSpace(searchDir); d != "" {
		roots = append(roots, d)
	}
	if cwd, err := os.Getwd(); err == nil && cwd != "" {
		roots = append(roots, cwd)
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		if realExe, err := filepath.EvalSymlinks(exe); err == nil {
			exe = realExe
		}
		roots = append(roots, filepath.Dir(exe))
	}
	seen := make(map[string]bool)
	for _, start := range roots {
		cur := canonicalPath(start)
		for i := 0; i < 8 && cur != ""; i++ {
			if seen[cur] {
				break
			}
			seen[cur] = true
			envPath := filepath.Join(cur, "deploy", "docker", ".env")
			if tok := readTokenFromDotEnv(envPath); tok != "" {
				return tok
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	return ""
}

func isLoopbackURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func readTokenFromDotEnv(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var found string
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, val, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key != "AGENT_CONTROL_PLANE_TOKEN" && key != "CONTROL_PLANE_TOKEN" {
			continue
		}
		val = strings.TrimSpace(val)
		val = strings.Trim(val, `"'`)
		if val != "" {
			found = val
		}
	}
	return found
}
