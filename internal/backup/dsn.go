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
	Host     string
	Port     string
	User     string
	Password string
	Database string
	SSLMode  string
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
	sslMode := strings.TrimSpace(u.Query().Get("sslmode"))
	return ConnParams{
		Host:     host,
		Port:     port,
		User:     user,
		Password: pass,
		Database: dbName,
		SSLMode:  sslMode,
	}, nil
}

// SafeEnv возвращает срез переменных окружения для pg_dump/pg_restore,
// наследуя базовое окружение (без прежних PG* переменных) и добавляя разобранные PG*.
func (p ConnParams) SafeEnv(baseEnv []string) []string {
	if baseEnv == nil {
		baseEnv = os.Environ()
	}
	out := make([]string, 0, len(baseEnv)+6)
	for _, kv := range baseEnv {
		key, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		switch key {
		case "PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE", "PGSSLMODE", "PGPASSFILE":
			continue
		default:
			out = append(out, kv)
		}
	}
	if p.Host != "" {
		out = append(out, "PGHOST="+p.Host)
	}
	if p.Port != "" {
		out = append(out, "PGPORT="+p.Port)
	}
	if p.User != "" {
		out = append(out, "PGUSER="+p.User)
	}
	if p.Password != "" {
		out = append(out, "PGPASSWORD="+p.Password)
	}
	if p.Database != "" {
		out = append(out, "PGDATABASE="+p.Database)
	}
	if p.SSLMode != "" {
		out = append(out, "PGSSLMODE="+p.SSLMode)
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
