package openviking

import (
	"context"
	"errors"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const (
	defaultBM25K1       = 1.2
	defaultBM25B        = 0.75
	maxBM25SummaryBytes = 2048
)

// BM25Document описывает локально кэшированный материал уровня L0/L1 для degraded BM25-поиска.
type BM25Document struct {
	URI      string
	Title    string
	Abstract string
	Overview string
	Tags     []string
	Level    int
}

type bm25Entry struct {
	doc    BM25Document
	tf     map[string]int
	length int
	tagSet map[string]struct{}
}

// BM25Index реализует компактный потокобезопасный pure-Go in-memory Okapi BM25 индекс
// поверх кэшированных L0/L1 материалов без CGO и внешних зависимостей.
type BM25Index struct {
	mu          sync.RWMutex
	k1          float64
	b           float64
	docs        map[string]*bm25Entry
	df          map[string]int
	totalLength int
}

// NewBM25Index создает пустой in-memory BM25 индекс с параметрами Okapi BM25 по умолчанию (k1=1.2, b=0.75).
func NewBM25Index() *BM25Index {
	return &BM25Index{
		k1:   defaultBM25K1,
		b:    defaultBM25B,
		docs: make(map[string]*bm25Entry),
		df:   make(map[string]int),
	}
}

// Len возвращает количество проиндексированных документов.
func (idx *BM25Index) Len() int {
	if idx == nil {
		return 0
	}
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return len(idx.docs)
}

// Upsert добавляет или обновляет документ в локальном BM25 индексе по его URI.
func (idx *BM25Index) Upsert(doc BM25Document) {
	if idx == nil {
		return
	}
	uri := strings.TrimSpace(doc.URI)
	if uri == "" {
		return
	}
	doc.URI = uri
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.upsertLocked(doc)
}

// UpsertBatch добавляет или обновляет пакет документов под одной блокировкой.
func (idx *BM25Index) UpsertBatch(docs []BM25Document) {
	if idx == nil || len(docs) == 0 {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	for _, doc := range docs {
		uri := strings.TrimSpace(doc.URI)
		if uri == "" {
			continue
		}
		doc.URI = uri
		idx.upsertLocked(doc)
	}
}

// Delete удаляет документ из локального индекса по точному URI.
func (idx *BM25Index) Delete(uri string) {
	if idx == nil {
		return
	}
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.deleteLocked(uri)
}

// DeletePrefix удаляет документ по точному URI и все дочерние документы с данным префиксом.
func (idx *BM25Index) DeletePrefix(prefix string) {
	if idx == nil {
		return
	}
	prefix = strings.TrimRight(strings.TrimSpace(prefix), "/")
	if prefix == "" {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	var toDelete []string
	for uri := range idx.docs {
		if uri == prefix || strings.HasPrefix(uri, prefix+"/") {
			toDelete = append(toDelete, uri)
		}
	}
	for _, uri := range toDelete {
		idx.deleteLocked(uri)
	}
}

func (idx *BM25Index) upsertLocked(doc BM25Document) {
	if existing, ok := idx.docs[doc.URI]; ok {
		// Сохраняем ранее известные непустые поля, если обновление пришло частично (например, только L0).
		if doc.Title == "" {
			doc.Title = existing.doc.Title
		}
		if doc.Abstract == "" {
			doc.Abstract = existing.doc.Abstract
		}
		if doc.Overview == "" {
			doc.Overview = existing.doc.Overview
		}
		if len(doc.Tags) == 0 {
			doc.Tags = existing.doc.Tags
		}
		idx.deleteLocked(doc.URI)
	}

	tf, docLen := indexBM25Document(doc)
	tagSet := make(map[string]struct{}, len(doc.Tags))
	for _, t := range doc.Tags {
		if clean := strings.TrimSpace(t); clean != "" {
			tagSet[clean] = struct{}{}
		}
	}

	entry := &bm25Entry{
		doc:    doc,
		tf:     tf,
		length: docLen,
		tagSet: tagSet,
	}
	idx.docs[doc.URI] = entry
	idx.totalLength += docLen
	for term := range tf {
		idx.df[term]++
	}
}

func (idx *BM25Index) deleteLocked(uri string) {
	entry, ok := idx.docs[uri]
	if !ok {
		return
	}
	delete(idx.docs, uri)
	idx.totalLength -= entry.length
	if idx.totalLength < 0 {
		idx.totalLength = 0
	}
	for term := range entry.tf {
		idx.df[term]--
		if idx.df[term] <= 0 {
			delete(idx.df, term)
		}
	}
}

// Search выполняет ранжированный Okapi BM25 поиск по локальному индексу.
// Все возвращаемые результаты помечены флагом Degraded=true.
func (idx *BM25Index) Search(query string, opts FindOptions) []SemanticHit {
	if idx == nil {
		return nil
	}
	queryTerms := uniqueTerms(tokenizeBM25(query))
	if len(queryTerms) == 0 {
		return nil
	}

	limit := opts.Limit
	if limit <= 0 || limit > 25 {
		limit = 10
	}

	var targetPrefixes []string
	for _, raw := range opts.TargetURIs {
		clean := strings.TrimRight(strings.TrimSpace(raw), "/")
		if clean != "" {
			targetPrefixes = append(targetPrefixes, clean)
		}
	}

	var requiredTags []string
	for _, t := range opts.Tags {
		if clean := strings.TrimSpace(t); isSafeFilterTag(clean) {
			requiredTags = append(requiredTags, clean)
		}
	}

	var allowedLevels []int
	for _, lv := range opts.Level {
		if lv >= 0 && lv <= 2 {
			allowedLevels = append(allowedLevels, lv)
		}
	}

	idx.mu.RLock()
	defer idx.mu.RUnlock()

	n := len(idx.docs)
	if n == 0 {
		return nil
	}
	avgDocLen := float64(idx.totalLength) / float64(n)
	if avgDocLen <= 0 {
		avgDocLen = 1.0
	}

	type scored struct {
		entry *bm25Entry
		score float64
	}
	var matches []scored

	for _, entry := range idx.docs {
		if !matchesTargetPrefixes(entry.doc.URI, targetPrefixes) {
			continue
		}
		if !matchesRequiredTags(entry.tagSet, requiredTags) {
			continue
		}
		if len(allowedLevels) > 0 && !slices.Contains(allowedLevels, entry.doc.Level) {
			continue
		}

		score := 0.0
		docLen := float64(entry.length)
		for _, term := range queryTerms {
			tf := float64(entry.tf[term])
			if tf == 0 {
				continue
			}
			df := float64(idx.df[term])
			idf := math.Log((float64(n)-df+0.5)/(df+0.5) + 1.0)
			denom := tf + idx.k1*(1.0-idx.b+idx.b*(docLen/avgDocLen))
			score += idf * (tf * (idx.k1 + 1.0)) / denom
		}

		if score <= 0 {
			continue
		}
		matches = append(matches, scored{entry: entry, score: score})
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].entry.doc.URI < matches[j].entry.doc.URI
	})

	if len(matches) > limit {
		matches = matches[:limit]
	}

	hits := make([]SemanticHit, 0, len(matches))
	for _, m := range matches {
		abstract := m.entry.doc.Abstract
		if abstract == "" {
			abstract = m.entry.doc.Title
		}
		hits = append(hits, SemanticHit{
			URI:      m.entry.doc.URI,
			Score:    m.score,
			Abstract: abstract,
			Overview: m.entry.doc.Overview,
			Level:    m.entry.doc.Level,
			Degraded: true,
		})
	}
	return hits
}

func indexBM25Document(doc BM25Document) (map[string]int, int) {
	tf := make(map[string]int)
	total := 0
	addTokens := func(text string, weight int) {
		for _, tok := range tokenizeBM25(text) {
			tf[tok] += weight
			total += weight
		}
	}
	// Title получает повышенный вес 2x для точного ранжирования L0/L1.
	addTokens(doc.Title, 2)
	addTokens(doc.Abstract, 1)
	addTokens(doc.Overview, 1)
	addTokens(strings.TrimPrefix(doc.URI, resourceURIPrefix), 1)
	return tf, total
}

func tokenizeBM25(s string) []string {
	var tokens []string
	var cur []rune
	flush := func() {
		if len(cur) >= 2 {
			tokens = append(tokens, string(cur))
		}
		cur = cur[:0]
	}
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur = append(cur, r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

func uniqueTerms(tokens []string) []string {
	if len(tokens) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(tokens))
	out := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		if _, ok := seen[tok]; ok {
			continue
		}
		seen[tok] = struct{}{}
		out = append(out, tok)
	}
	return out
}

func matchesTargetPrefixes(uri string, prefixes []string) bool {
	if len(prefixes) == 0 {
		return true
	}
	cleanURI := strings.TrimRight(uri, "/")
	for _, p := range prefixes {
		if cleanURI == p || strings.HasPrefix(cleanURI, p+"/") {
			return true
		}
	}
	return false
}

func matchesRequiredTags(docTags map[string]struct{}, required []string) bool {
	if len(required) == 0 {
		return true
	}
	for _, req := range required {
		if _, ok := docTags[req]; !ok {
			return false
		}
	}
	return true
}

func isFallbackEligibleErr(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, ErrInvalidURI) {
		return false
	}
	return errors.Is(err, ErrUnavailable) || errors.Is(err, ErrPathBusy)
}

func summarizeForBM25(markdown string) string {
	trimmed := strings.TrimSpace(markdown)
	if len(trimmed) <= maxBM25SummaryBytes {
		return trimmed
	}
	cut := maxBM25SummaryBytes
	for cut > 0 && !utf8.RuneStart(trimmed[cut]) {
		cut--
	}
	return trimmed[:cut]
}
