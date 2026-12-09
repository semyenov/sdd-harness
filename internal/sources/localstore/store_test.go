package localstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStoreUpsertRedactionPermissionsAndSearch(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	id := StableID("mail", "owa-msg-1")
	secretToken := "ghp_" + "1a2B3c4D5e6F7g8H9i0J1k2L3m4N5o6P7q8R"

	saved, edited, err := st.Upsert(Item{
		ID:         id,
		Source:     SourceOWA,
		Group:      "Релиз BKI",
		Author:     "Иван Петров",
		Title:      "Релиз BKI и токен",
		Body:       "Привет!\nВот ключ: " + secretToken + "\nПочта: dev@example.com",
		Ref:        "inbox",
		OccurredAt: now,
	})
	if err != nil {
		t.Fatalf("Upsert 1: %v", err)
	}
	if !saved || edited {
		t.Fatalf("expected saved=true edited=false, got saved=%v edited=%v", saved, edited)
	}

	archivePath := filepath.Join(dir, SourceOWA, "2026-12.jsonl")
	info, err := os.Stat(archivePath)
	if err != nil {
		t.Fatalf("stat archive: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected file perm 0600, got %o", perm)
	}
	rawBytes, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("read archive: %v", err)
	}
	if strings.Contains(string(rawBytes), secretToken) {
		t.Fatalf("archive file leaked raw secret token!")
	}
	if !strings.Contains(string(rawBytes), "[REDACTED_SECRET]") {
		t.Fatalf("expected [REDACTED_SECRET] marker in archive")
	}

	saved2, edited2, err := st.Upsert(Item{
		ID:         id,
		Source:     SourceOWA,
		Group:      "Релиз BKI",
		Author:     "Иван Петров",
		Title:      "Релиз BKI и токен",
		Body:       "Привет!\nВот ключ: " + secretToken + "\nПочта: dev@example.com",
		Ref:        "inbox",
		OccurredAt: now,
	})
	if err != nil || saved2 || edited2 {
		t.Fatalf("expected identical upsert no-op, got saved=%v edited=%v err=%v", saved2, edited2, err)
	}

	saved3, edited3, err := st.Upsert(Item{
		ID:         id,
		Source:     SourceOWA,
		Group:      "Релиз BKI",
		Author:     "Иван Петров",
		Title:      "Релиз BKI обновлен",
		Body:       "Обновленный текст без секрета",
		Ref:        "inbox",
		OccurredAt: now,
	})
	if err != nil || !saved3 || !edited3 {
		t.Fatalf("expected saved=true edited=true, got saved=%v edited=%v err=%v", saved3, edited3, err)
	}

	found, err := st.Search("обновлен", SourceOWA, now.Add(-time.Hour), 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(found) != 1 || found[0].ID != id || !found[0].Edited {
		t.Fatalf("unexpected search results: %+v", found)
	}

	got, err := st.GetByID(id)
	if err != nil || got.Title != "Релиз BKI обновлен" {
		t.Fatalf("GetByID failed: item=%+v err=%v", got, err)
	}
}
