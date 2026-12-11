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

// RedactSecret удаляет пароль из текста ошибок/вывода, если он вдруг туда попал.
func (p ConnParams) RedactSecret(text string) string {
	if p.Password == "" || text == "" {
		return text
	}
	return strings.ReplaceAll(text, p.Password, "[REDACTED]")
}
