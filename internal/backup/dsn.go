package backup

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

// ConnParams содержит разобранные параметры подключения к PostgreSQL
// для безопасной передачи через переменные окружения PG*.
type ConnParams struct {
	Host           string
	Port           string
	User           string
	Password       string
	Database       string
	SSLMode        string
	SSLRootCert    string
	SSLCert        string
	SSLKey         string
	ChannelBinding string

	rawPassword string
}

func extractRawDSNPassword(trimmed string) string {
	_, afterScheme, ok := strings.Cut(trimmed, "://")
	if !ok {
		return ""
	}
	authority, _, _ := strings.Cut(afterScheme, "/")
	authority, _, _ = strings.Cut(authority, "?")
	authority, _, _ = strings.Cut(authority, "#")
	at := strings.LastIndex(authority, "@")
	if at <= 0 {
		return ""
	}
	userinfo := authority[:at]
	_, rawPass, hasPass := strings.Cut(userinfo, ":")
	if !hasPass {
		return ""
	}
	return rawPass
}

// ParseDSN разбирает postgres:// или postgresql:// DSN в ConnParams.
// Ошибки никогда не содержат сырой пароль.
func ParseDSN(rawDSN string) (ConnParams, error) {
	trimmed := strings.TrimSpace(rawDSN)
	if trimmed == "" {
		return ConnParams{}, errors.New("DATABASE_URL is empty")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return ConnParams{}, errors.New("invalid DATABASE_URL format")
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "postgres" && scheme != "postgresql" {
		return ConnParams{}, fmt.Errorf("unsupported DATABASE_URL scheme %q", scheme)
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return ConnParams{}, errors.New("DATABASE_URL missing host")
	}
	port := strings.TrimSpace(u.Port())
	if port == "" {
		port = "5432"
	}
	dbName := strings.TrimPrefix(strings.TrimSpace(u.Path), "/")
	if dbName == "" {
		return ConnParams{}, errors.New("DATABASE_URL missing database name")
	}
	var user, pass string
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}
	q := u.Query()
	return ConnParams{
		Host:           host,
		Port:           port,
		User:           user,
		Password:       pass,
		Database:       dbName,
		SSLMode:        strings.TrimSpace(q.Get("sslmode")),
		SSLRootCert:    strings.TrimSpace(q.Get("sslrootcert")),
		SSLCert:        strings.TrimSpace(q.Get("sslcert")),
		SSLKey:         strings.TrimSpace(q.Get("sslkey")),
		ChannelBinding: strings.TrimSpace(q.Get("channel_binding")),
		rawPassword:    extractRawDSNPassword(trimmed),
	}, nil
}

// StripPGEnv возвращает копию окружения без каких-либо переменных с префиксом PG.
func StripPGEnv(baseEnv []string) []string {
	if baseEnv == nil {
		baseEnv = os.Environ()
	}
	out := make([]string, 0, len(baseEnv))
	for _, kv := range baseEnv {
		key, _, ok := strings.Cut(kv, "=")
		if !ok || strings.HasPrefix(key, "PG") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// SafeEnv возвращает срез переменных окружения для pg_dump/pg_restore,
// очищая все прежние PG* переменные и добавляя разобранные параметры подключения.
func (p ConnParams) SafeEnv(baseEnv []string) []string {
	out := StripPGEnv(baseEnv)
	pairs := [][2]string{
		{"PGHOST", p.Host},
		{"PGPORT", p.Port},
		{"PGUSER", p.User},
		{"PGPASSWORD", p.Password},
		{"PGDATABASE", p.Database},
		{"PGSSLMODE", p.SSLMode},
		{"PGSSLROOTCERT", p.SSLRootCert},
		{"PGSSLCERT", p.SSLCert},
		{"PGSSLKEY", p.SSLKey},
		{"PGCHANNELBINDING", p.ChannelBinding},
	}
	for _, kv := range pairs {
		if kv[1] != "" {
			out = append(out, kv[0]+"="+kv[1])
		}
	}
	return out
}

// RedactSecret удаляет пароль (включая percent-encoded формы) из текста ошибок/вывода.
func (p ConnParams) RedactSecret(text string) string {
	if (p.Password == "" && p.rawPassword == "") || text == "" {
		return text
	}
	candidates := make([]string, 0, 4)
	addCandidate := func(s string) {
		if s == "" {
			return
		}
		for _, existing := range candidates {
			if existing == s {
				return
			}
		}
		candidates = append(candidates, s)
	}
	addCandidate(p.rawPassword)
	if p.Password != "" {
		addCandidate(url.QueryEscape(p.Password))
		addCandidate(url.PathEscape(p.Password))
		addCandidate(p.Password)
	}
	// Заменяем от самой длинной формы к более короткой, чтобы не оставлять частичные фрагменты.
	for i := 0; i < len(candidates); i++ {
		for j := i + 1; j < len(candidates); j++ {
			if len(candidates[j]) > len(candidates[i]) {
				candidates[i], candidates[j] = candidates[j], candidates[i]
			}
		}
	}
	out := text
	for _, secret := range candidates {
		out = strings.ReplaceAll(out, secret, "[REDACTED]")
	}
	return out
}
