package localstore

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/ctxpaths"
	"github.com/sdd-harness/sdd-harness/internal/security"
)

const (
	SourceOWA   = "owa"
	SourceAChat = "achat"
)

// Item — нормализованная запись из локального личного источника данных (OWA или А-Чат).
type Item struct {
	ID              string    `json:"id"`
	Source          string    `json:"source"`
	Group           string    `json:"group,omitempty"`
	Author          string    `json:"author,omitempty"`
	Title           string    `json:"title,omitempty"`
	Body            string    `json:"body,omitempty"`
	Ref             string    `json:"ref,omitempty"`
	ReplyTo         string    `json:"reply_to,omitempty"`
	Attachments     []string  `json:"attachments,omitempty"`
	OccurredAt      time.Time `json:"occurred_at"`
	SavedAt         time.Time `json:"saved_at"`
	Edited          bool      `json:"edited,omitempty"`
	RedactedSecrets int       `json:"redacted_secrets,omitempty"`
}

// Store управляет локальным защищенным помесячным JSONL-архивом (0700/0600).
type Store struct {
	RootDir string
	scanner *security.Scanner
}

// DefaultStateDir возвращает каталог локального архива ($SDD_SOURCES_STATE_DIR > ~/.ctx/sources),
// сохраняя read-fallback на legacy ~/.local/state/sdd-harness/sources, если новый каталог еще не создан.
func DefaultStateDir() string {
	if env := strings.TrimSpace(os.Getenv("SDD_SOURCES_STATE_DIR")); env != "" {
		return env
	}
	canonical := ctxpaths.SourcesDir()
	if _, err := os.Stat(canonical); err == nil {
		return canonical
	}
	if legacy := ctxpaths.LegacySourcesDir(); legacy != "" {
		if _, err := os.Stat(legacy); err == nil {
			return legacy
		}
	}
	return canonical
}

// Open создает или открывает локальное хранилище с fail-closed сканером секретов.
func Open(rootDir string) (*Store, error) {
	if strings.TrimSpace(rootDir) == "" {
		rootDir = DefaultStateDir()
	}
	sc, err := security.NewScanner()
	if err != nil {
		return nil, fmt.Errorf("init security scanner: %w", err)
	}
	if err := os.MkdirAll(rootDir, 0o700); err != nil {
		return nil, fmt.Errorf("create local sources dir: %w", err)
	}
	return &Store{RootDir: rootDir, scanner: sc}, nil
}

// StableID строит детерминированный идентификатор записи (<prefix>:<sha256[:16]>).
func StableID(prefix string, parts ...string) string {
	h := sha256.New()
	for i, p := range parts {
		if i > 0 {
			_, _ = h.Write([]byte{0})
		}
		_, _ = h.Write([]byte(p))
	}
	return prefix + ":" + hex.EncodeToString(h.Sum(nil))[:16]
}

// Upsert сохраняет запись в помесячный JSONL-файл с правами 0600, предварительно маскируя PII и секреты.
// Возвращает (saved, edited, error). Если идентичная запись уже есть, возвращает (false, false, nil).
func (s *Store) Upsert(item Item) (bool, bool, error) {
	if s == nil {
		return false, false, errors.New("nil localstore")
	}
	item.Source = strings.ToLower(strings.TrimSpace(item.Source))
	if item.Source != SourceOWA && item.Source != SourceAChat {
		return false, false, fmt.Errorf("unsupported source %q", item.Source)
	}
	item.ID = strings.TrimSpace(item.ID)
	if item.ID == "" {
		return false, false, errors.New("item id is required")
	}
	if item.OccurredAt.IsZero() {
		item.OccurredAt = time.Now().UTC()
	} else {
		item.OccurredAt = item.OccurredAt.UTC()
	}
	if item.SavedAt.IsZero() {
		item.SavedAt = time.Now().UTC()
	} else {
		item.SavedAt = item.SavedAt.UTC()
	}

	var secretCount int
	item.Title, secretCount = s.scrubField(item.Title)
	bodyClean, bodySecrets := s.scrubField(item.Body)
	item.Body = bodyClean
	item.RedactedSecrets = secretCount + bodySecrets
	item.ReplyTo = security.RedactPII(item.ReplyTo)

	srcDir := filepath.Join(s.RootDir, item.Source)
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		return false, false, fmt.Errorf("create source dir: %w", err)
	}
	monthPath := filepath.Join(srcDir, item.OccurredAt.Format("2006-01")+".jsonl")
	existing, err := loadLatestFromFile(monthPath)
	if err != nil {
		return false, false, err
	}
	if prev, ok := existing[item.ID]; ok {
		if prev.Title == item.Title && prev.Body == item.Body && prev.Group == item.Group {
			return false, false, nil
		}
		item.Edited = true
	}

	raw, err := json.Marshal(item)
	if err != nil {
		return false, false, err
	}
	f, err := os.OpenFile(monthPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return false, false, err
	}
	defer f.Close()
	if err := os.Chmod(monthPath, 0o600); err != nil {
		return false, false, err
	}
	if _, err := f.Write(append(raw, '\n')); err != nil {
		return false, false, err
	}
	return true, item.Edited, nil
}

func (s *Store) scrubField(text string) (string, int) {
	if strings.TrimSpace(text) == "" {
		return text, 0
	}
	findings := s.scanner.DetectSecrets(text)
	clean := security.RedactPII(text)
	if len(findings) == 0 {
		return clean, 0
	}
	lines := strings.Split(clean, "\n")
	for i, line := range lines {
		if len(s.scanner.DetectSecrets(line)) > 0 {
			lines[i] = "[REDACTED_SECRET]"
		}
	}
	res := strings.Join(lines, "\n")
	if len(s.scanner.DetectSecrets(res)) > 0 {
		res = "[REDACTED_SECRET]"
	}
	return res, len(findings)
}

// Search ищет актуальные (последние редакции) записи по подстроке, источнику и времени.
func (s *Store) Search(query, sourceFilter string, since time.Time, limit int) ([]Item, error) {
	if limit <= 0 {
		limit = 20
	}
	items, err := s.loadAllLatest(sourceFilter)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]Item, 0, limit)
	for _, it := range items {
		if !since.IsZero() && it.OccurredAt.Before(since) {
			continue
		}
		if q != "" {
			hay := strings.ToLower(it.Title + "\n" + it.Body + "\n" + it.Author + "\n" + it.Group + "\n" + it.ID)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, it)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// GetByID возвращает последнюю редакцию записи по точному ID (или уникальному префиксу).
func (s *Store) GetByID(id string) (Item, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Item{}, errors.New("id is required")
	}
	items, err := s.loadAllLatest("")
	if err != nil {
		return Item{}, err
	}
	var prefixMatch *Item
	prefixCount := 0
	for i := range items {
		if items[i].ID == id {
			return items[i], nil
		}
		if strings.HasPrefix(items[i].ID, id) {
			prefixMatch = &items[i]
			prefixCount++
		}
	}
	if prefixCount == 1 && prefixMatch != nil {
		return *prefixMatch, nil
	}
	return Item{}, os.ErrNotExist
}

func (s *Store) loadAllLatest(sourceFilter string) ([]Item, error) {
	sources := []string{SourceOWA, SourceAChat}
	sf := strings.ToLower(strings.TrimSpace(sourceFilter))
	if sf == SourceOWA || sf == SourceAChat {
		sources = []string{sf}
	}
	latest := make(map[string]Item)
	for _, src := range sources {
		pattern := filepath.Join(s.RootDir, src, "*.jsonl")
		files, err := filepath.Glob(pattern)
		if err != nil {
			return nil, err
		}
		sort.Strings(files)
		for _, f := range files {
			m, err := loadLatestFromFile(f)
			if err != nil {
				return nil, err
			}
			for k, v := range m {
				latest[k] = v
			}
		}
	}
	out := make([]Item, 0, len(latest))
	for _, v := range latest {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].OccurredAt.Equal(out[j].OccurredAt) {
			return out[i].OccurredAt.After(out[j].OccurredAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func loadLatestFromFile(path string) (map[string]Item, error) {
	res := make(map[string]Item)
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return res, nil
		}
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var it Item
		if err := json.Unmarshal([]byte(line), &it); err != nil {
			continue
		}
		if it.ID != "" {
			res[it.ID] = it
		}
	}
	return res, sc.Err()
}
