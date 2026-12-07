package ctxclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	profileNamePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)
	// ErrCredentialsParse возвращается при поврежденном или пустом JSON в credentials.json.
	ErrCredentialsParse = errors.New("parse credentials")
)

// AuthProfile описывает один именованный профиль аутентификации control-plane,
// привязанный к конкретному origin URL.
type AuthProfile struct {
	Name        string    `json:"name"`
	URL         string    `json:"url"`
	Token       string    `json:"token"`
	ActorID     string    `json:"actor_id,omitempty"`
	DisplayName string    `json:"display_name,omitempty"`
	Role        string    `json:"role,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// CredentialsStore хранит именованные профили аутентификации в credentials.json (0600).
type CredentialsStore struct {
	ActiveProfile string                 `json:"active_profile,omitempty"`
	Profiles      map[string]AuthProfile `json:"profiles"`
}

// CredentialsPath возвращает путь к файлу credentials.json с приоритетом:
//  1. SDD_CREDENTIALS_PATH
//  2. $XDG_CONFIG_HOME/sdd-harness/credentials.json
//  3. ~/.config/sdd-harness/credentials.json
func CredentialsPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("SDD_CREDENTIALS_PATH")); p != "" {
		return p, nil
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "sdd-harness", "credentials.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return filepath.Join(home, ".config", "sdd-harness", "credentials.json"), nil
}

// ValidateProfileName проверяет допустимость имени профиля: ^[a-zA-Z0-9._-]{1,64}$.
func ValidateProfileName(name string) error {
	if !profileNamePattern.MatchString(name) {
		return fmt.Errorf("invalid profile name %q: must match ^[a-zA-Z0-9._-]{1,64}$", name)
	}
	return nil
}

// ValidateToken проверяет Bearer-токен перед использованием или сохранением:
// отклоняет пустые значения, переводы строк, NUL и любые ASCII-управляющие символы (< 0x20 или 0x7f).
func ValidateToken(raw string) (string, error) {
	for i := 0; i < len(raw); i++ {
		b := raw[i]
		if b < 0x20 || b == 0x7f {
			return "", errors.New("bearer token must not contain control characters or newlines")
		}
	}
	tok := strings.TrimSpace(raw)
	if tok == "" {
		return "", errors.New("bearer token must not be empty")
	}
	return tok, nil
}

// RedactURL маскирует userinfo (логин/пароль) в URL перед выводом в логи, отчеты или ошибки.
func RedactURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if u, err := url.Parse(trimmed); err == nil {
		return u.Redacted()
	}
	if schemeIdx := strings.Index(trimmed, "://"); schemeIdx >= 0 {
		rest := trimmed[schemeIdx+3:]
		if atIdx := strings.LastIndex(rest, "@"); atIdx >= 0 {
			return trimmed[:schemeIdx+3] + "xxxxx@" + rest[atIdx+1:]
		}
	}
	return trimmed
}

// SanitizeNetworkError убирает userinfo из URL внутри *url.Error перед выводом пользователю.
func SanitizeNetworkError(err error) string {
	if err == nil {
		return ""
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return fmt.Sprintf("%s %q: %v", urlErr.Op, RedactURL(urlErr.URL), urlErr.Err)
	}
	return err.Error()
}

// NormalizeOriginURL приводит URL к строгому нижнерегистровому origin виду scheme://host[:port].
// Отклоняет схемы кроме http/https, отсутствие хоста и встроенные учетные данные в URL.
func NormalizeOriginURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("empty control-plane URL")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			return "", fmt.Errorf("invalid control-plane URL %q: %v", RedactURL(trimmed), urlErr.Err)
		}
		return "", fmt.Errorf("invalid control-plane URL %q", RedactURL(trimmed))
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("unsupported URL scheme %q (expected http or https)", u.Scheme)
	}
	if u.User != nil {
		return "", errors.New("control-plane URL must not contain userinfo credentials")
	}
	hostname := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if hostname == "" || strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("control-plane URL %q has empty host", RedactURL(trimmed))
	}
	port := strings.TrimSpace(u.Port())
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	var hostPort string
	if port != "" {
		hostPort = net.JoinHostPort(hostname, port)
	} else if strings.Contains(hostname, ":") {
		hostPort = "[" + hostname + "]"
	} else {
		hostPort = hostname
	}
	return scheme + "://" + hostPort, nil
}

// NormalizeControlPlaneURL нормализует origin и сохраняет префикс пути без хвостового слеша.
func NormalizeControlPlaneURL(raw string) (string, error) {
	origin, err := NormalizeOriginURL(raw)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("invalid control-plane URL %q", RedactURL(raw))
	}
	cleanPath := strings.TrimRight(u.Path, "/")
	if cleanPath == "" {
		return origin, nil
	}
	return origin + cleanPath, nil
}

func normalizeStoredProfileURL(raw string) (string, error) {
	return NormalizeControlPlaneURL(raw)
}

// LoadCredentials читает credentials.json с диска.
// Отсутствующий файл возвращает пустое хранилище без ошибки.
func LoadCredentials() (*CredentialsStore, error) {
	path, err := CredentialsPath()
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &CredentialsStore{Profiles: map[string]AuthProfile{}}, nil
		}
		return nil, fmt.Errorf("stat credentials %s: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("credentials file %s must not be a symlink", path)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("credentials file %s must be a regular file", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &CredentialsStore{Profiles: map[string]AuthProfile{}}, nil
		}
		return nil, fmt.Errorf("read credentials %s: %w", path, err)
	}
	var store CredentialsStore
	if err := json.Unmarshal(raw, &store); err != nil {
		return nil, fmt.Errorf("%w %s: %v", ErrCredentialsParse, path, err)
	}
	if store.Profiles == nil {
		store.Profiles = map[string]AuthProfile{}
	}
	for key, p := range store.Profiles {
		p.Name = key
		store.Profiles[key] = p
	}
	return &store, nil
}

// SaveCredentials атомарно записывает credentials.json с правами 0600 в каталог 0700.
func SaveCredentials(store *CredentialsStore) error {
	if store == nil {
		store = &CredentialsStore{Profiles: map[string]AuthProfile{}}
	}
	if store.Profiles == nil {
		store.Profiles = map[string]AuthProfile{}
	}

	path, err := CredentialsPath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	_, statErr := os.Lstat(dir)
	existed := statErr == nil
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create credentials dir: %w", err)
	}
	dirInfo, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("stat credentials dir: %w", err)
	}
	if dirInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("credentials dir %s must not be a symlink", dir)
	}
	if !dirInfo.IsDir() {
		return fmt.Errorf("credentials dir %s is not a directory", dir)
	}
	if dirInfo.Mode()&os.ModeSticky == 0 && (!existed || filepath.Base(dir) == "sdd-harness") {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("chmod credentials dir: %w", err)
		}
	}
	if pathInfo, err := os.Lstat(path); err == nil {
		if pathInfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("credentials file %s must not be a symlink", path)
		}
		if !pathInfo.Mode().IsRegular() {
			return fmt.Errorf("credentials file %s must be a regular file", path)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat credentials file: %w", err)
	}

	raw, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal credentials: %w", err)
	}
	raw = append(raw, '\n')

	tmp, err := os.CreateTemp(dir, ".credentials-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp credentials file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp credentials file: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp credentials file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp credentials file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp credentials file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename temp credentials file: %w", err)
	}
	cleanup = false
	return nil
}

// SetProfile валидирует и сохраняет профиль в хранилище, при activate=true делает его активным.
func (s *CredentialsStore) SetProfile(profile AuthProfile, activate bool) error {
	if s == nil {
		return errors.New("credentials store is nil")
	}
	if err := ValidateProfileName(profile.Name); err != nil {
		return err
	}
	normURL, err := normalizeStoredProfileURL(profile.URL)
	if err != nil {
		return err
	}
	tok, err := ValidateToken(profile.Token)
	if err != nil {
		return err
	}
	profile.URL = normURL
	profile.Token = tok
	if profile.UpdatedAt.IsZero() {
		profile.UpdatedAt = time.Now().UTC()
	}
	if s.Profiles == nil {
		s.Profiles = map[string]AuthProfile{}
	}
	s.Profiles[profile.Name] = profile
	if activate || s.ActiveProfile == "" {
		s.ActiveProfile = profile.Name
	}
	return nil
}

// SwitchProfile переключает активный профиль на существующий профиль с именем name.
func (s *CredentialsStore) SwitchProfile(name string) (AuthProfile, error) {
	if s == nil {
		return AuthProfile{}, errors.New("credentials store is nil")
	}
	if err := ValidateProfileName(name); err != nil {
		return AuthProfile{}, err
	}
	p, ok := s.Profiles[name]
	if !ok {
		return AuthProfile{}, fmt.Errorf("profile %q not found", name)
	}
	s.ActiveProfile = name
	return p, nil
}

// DeleteProfile удаляет профиль с именем name (или активный профиль, если name пуст).
// Возвращает true, если профиль был найден и удален.
// Если active_profile указывает на удаляемый (даже отсутствующий) профиль, active_profile очищается.
func (s *CredentialsStore) DeleteProfile(name string) (bool, error) {
	if s == nil {
		return false, errors.New("credentials store is nil")
	}
	target := strings.TrimSpace(name)
	explicit := target != ""
	if target == "" {
		target = s.ActiveProfile
	}
	if target == "" {
		return false, nil
	}
	if explicit {
		if err := ValidateProfileName(target); err != nil {
			return false, err
		}
	}
	_, existed := s.Profiles[target]
	if existed {
		delete(s.Profiles, target)
	}
	if s.ActiveProfile == target {
		s.ActiveProfile = ""
	}
	return existed, nil
}

// ActiveAuthProfile возвращает текущий активный профиль, если он задан и существует.
func (s *CredentialsStore) ActiveAuthProfile() (AuthProfile, bool) {
	if s == nil || s.ActiveProfile == "" || s.Profiles == nil {
		return AuthProfile{}, false
	}
	p, ok := s.Profiles[s.ActiveProfile]
	return p, ok
}

// SortedProfiles возвращает сохраненные профили в детерминированном алфавитном порядке.
func (s *CredentialsStore) SortedProfiles() []AuthProfile {
	if s == nil || len(s.Profiles) == 0 {
		return nil
	}
	names := make([]string, 0, len(s.Profiles))
	for name := range s.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]AuthProfile, 0, len(names))
	for _, name := range names {
		out = append(out, s.Profiles[name])
	}
	return out
}
