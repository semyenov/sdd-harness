package openviking

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// ErrTemporalRecordNotFound is returned when a temporal operation targets a missing URI.
var ErrTemporalRecordNotFound = errors.New("openviking: temporal record not found")

// TemporalRecord represents a bi-temporal memory entry with a half-open
// validity interval [ValidFrom, ValidUntil) and an optional supersession link.
type TemporalRecord struct {
	URI          string     `json:"uri"`
	Title        string     `json:"title"`
	Summary      string     `json:"summary"`
	ValidFrom    time.Time  `json:"valid_from"`
	ValidUntil   *time.Time `json:"valid_until,omitempty"`
	SupersededBy string     `json:"superseded_by,omitempty"`
}

// IsActiveAt reports whether the record is valid at point-in-time at:
// ValidFrom <= at && (ValidUntil == nil || at < *ValidUntil).
func (r TemporalRecord) IsActiveAt(at time.Time) bool {
	if at.Before(r.ValidFrom) {
		return false
	}
	if r.ValidUntil != nil && !at.Before(*r.ValidUntil) {
		return false
	}
	return true
}

func cloneTemporalRecord(rec TemporalRecord) TemporalRecord {
	if rec.ValidUntil != nil {
		ts := *rec.ValidUntil
		rec.ValidUntil = &ts
	}
	return rec
}

// TemporalStore is a thread-safe in-memory store for bi-temporal memory records.
type TemporalStore struct {
	mu      sync.RWMutex
	records map[string]TemporalRecord
}

// NewTemporalStore creates an empty TemporalStore.
func NewTemporalStore() *TemporalStore {
	return &TemporalStore{
		records: make(map[string]TemporalRecord),
	}
}

// Upsert inserts or replaces a TemporalRecord keyed by rec.URI.
func (s *TemporalStore) Upsert(rec TemporalRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.records == nil {
		s.records = make(map[string]TemporalRecord)
	}
	s.records[rec.URI] = cloneTemporalRecord(rec)
}

// Supersede marks oldURI as valid until at (exclusive) and links it to newURI.
func (s *TemporalStore) Supersede(oldURI, newURI string, at time.Time) error {
	if strings.TrimSpace(oldURI) == "" {
		return errors.New("openviking: supersede requires non-empty oldURI")
	}
	if strings.TrimSpace(newURI) == "" {
		return errors.New("openviking: supersede requires non-empty newURI")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[oldURI]
	if !ok {
		return fmt.Errorf("%w: %s", ErrTemporalRecordNotFound, oldURI)
	}
	ts := at
	rec.ValidUntil = &ts
	rec.SupersededBy = newURI
	s.records[oldURI] = rec
	return nil
}

// ActiveAt returns all records active at point-in-time at, sorted by URI.
func (s *TemporalStore) ActiveAt(at time.Time) []TemporalRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()

	active := make([]TemporalRecord, 0, len(s.records))
	for _, rec := range s.records {
		if rec.IsActiveAt(at) {
			active = append(active, cloneTemporalRecord(rec))
		}
	}
	sort.Slice(active, func(i, j int) bool {
		return active[i].URI < active[j].URI
	})
	return active
}
