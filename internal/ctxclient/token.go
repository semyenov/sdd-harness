package ctxclient

import (
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// ResolveTokenWithSource возвращает bearer-токен control-plane и точный источник его получения
// без записи в UserConfig и без логирования, со строгим приоритетом:
//  1. Явно переданный токен (--token) -> "flag".
//  2. Переменная окружения CONTROL_PLANE_TOKEN -> "env:CONTROL_PLANE_TOKEN".
//  3. Переменная окружения AGENT_CONTROL_PLANE_TOKEN -> "env:AGENT_CONTROL_PLANE_TOKEN".
//  4. Активный профиль из credentials.json при совпадении нормализованного origin URL -> "profile:<name>".
//  5. Локальный deploy/docker/.env (строго только для loopback URL) -> "dotenv:<path>".
//  6. Иначе ("", "none").
func ResolveTokenWithSource(baseURL, explicitToken, searchDir string) (string, string) {
	if tok := strings.TrimSpace(explicitToken); tok != "" {
		return tok, "flag"
	}
	if tok := strings.TrimSpace(os.Getenv("CONTROL_PLANE_TOKEN")); tok != "" {
		return tok, "env:CONTROL_PLANE_TOKEN"
	}
	if tok := strings.TrimSpace(os.Getenv("AGENT_CONTROL_PLANE_TOKEN")); tok != "" {
		return tok, "env:AGENT_CONTROL_PLANE_TOKEN"
	}
	if store, err := LoadCredentials(); err == nil {
		if prof, ok := store.ActiveAuthProfile(); ok {
			if tok := strings.TrimSpace(prof.Token); tok != "" {
				if profileMatchesBaseURL(prof.URL, baseURL) {
					return tok, "profile:" + prof.Name
				}
			}
		}
	}
	if !isLoopbackURL(baseURL) {
		return "", "none"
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
				return tok, "dotenv:" + envPath
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	return "", "none"
}

// ResolveLocalToken возвращает bearer-токен control-plane, делегируя в ResolveTokenWithSource.
func ResolveLocalToken(baseURL, explicitToken, searchDir string) string {
	tok, _ := ResolveTokenWithSource(baseURL, explicitToken, searchDir)
	return tok
}

// ActiveProfileURL возвращает сохраненный URL активного профиля из credentials.json
// (или пустую строку, если активный профиль отсутствует или некорректен).
func ActiveProfileURL() string {
	store, err := LoadCredentials()
	if err != nil {
		return ""
	}
	prof, ok := store.ActiveAuthProfile()
	if !ok {
		return ""
	}
	norm, err := normalizeStoredProfileURL(prof.URL)
	if err != nil {
		return ""
	}
	return norm
}

func profileMatchesBaseURL(profileURL, baseURL string) bool {
	profOrigin, err := NormalizeOriginURL(profileURL)
	if err != nil {
		return false
	}
	if strings.TrimSpace(baseURL) == "" {
		return true
	}
	reqOrigin, err := NormalizeOriginURL(baseURL)
	if err != nil {
		return false
	}
	return profOrigin == reqOrigin
}

func isLoopbackURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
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
	for line := range strings.SplitSeq(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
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
