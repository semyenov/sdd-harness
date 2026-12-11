package openviking

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeWatchdogLister struct {
	materials []WatchdogMaterial
	err       error
}

func (f *fakeWatchdogLister) ListActiveMaterialsForWatchdog(_ context.Context) ([]WatchdogMaterial, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.materials, nil
}

type fakeWatchdogOV struct {
	mu               sync.Mutex
	healthErr        error
	treeEntries      []TreeEntry
	treeErr          error
	globURIs         []string
	statPresent      map[string]bool
	consistencyOK    bool
	consistencyCalls int
	reindexCalls     int
	waitCalls        int
	batchCalls       int
	putCalls         int
	publishedURIs    []string
	batchErr         error
}

func (f *fakeWatchdogOV) Health(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.healthErr
}

func (f *fakeWatchdogOV) PutResource(_ context.Context, vikingURI, _, _ string, _ map[string]any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.putCalls++
	f.publishedURIs = append(f.publishedURIs, vikingURI)
	return nil
}

func (f *fakeWatchdogOV) BatchPutResources(_ context.Context, _ string, items []BatchResource) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.batchErr != nil {
		return f.batchErr
	}
	f.batchCalls++
	for _, it := range items {
		f.publishedURIs = append(f.publishedURIs, it.URI)
	}
	return nil
}

func (f *fakeWatchdogOV) Stat(_ context.Context, vikingURI string) (*ResourceStat, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.statPresent != nil && f.statPresent[vikingURI] {
		return &ResourceStat{URI: vikingURI}, nil
	}
	return nil, ErrNotFound
}

func (f *fakeWatchdogOV) Ls(_ context.Context, _ string) ([]TreeEntry, error) { return nil, nil }
func (f *fakeWatchdogOV) Tree(_ context.Context, _ string) ([]TreeEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.treeErr != nil {
		return nil, f.treeErr
	}
	return f.treeEntries, nil
}
func (f *fakeWatchdogOV) Grep(_ context.Context, _, _ string) ([]GrepMatch, error) { return nil, nil }
func (f *fakeWatchdogOV) Glob(_ context.Context, _, _ string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.globURIs, nil
}

func (f *fakeWatchdogOV) CheckConsistency(_ context.Context, uri string) (*ConsistencyReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.consistencyCalls++
	return &ConsistencyReport{URI: uri, Consistent: f.consistencyOK}, nil
}

func (f *fakeWatchdogOV) Reindex(_ context.Context, uri string, _ ReindexOptions) (*ReindexResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reindexCalls++
	return &ReindexResult{URI: uri, Queued: true}, nil
}

func (f *fakeWatchdogOV) WaitProcessed(_ context.Context) (*WaitResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.waitCalls++
	return &WaitResult{}, nil
}

func passThroughSanitizer(raw string) (string, bool, string) {
	return raw, false, ""
}

func TestWatchdog_ConsistentIndexIsOK(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	lister := &fakeWatchdogLister{
		materials: []WatchdogMaterial{
			{ID: "m1", VikingURI: "viking://resources/git/repo/README.md", Title: "Readme", BodyText: "hello"},
			{ID: "m2", VikingURI: "viking://resources/specs/auth/spec.md", Title: "Auth", BodyText: "spec"},
		},
	}
	ov := &fakeWatchdogOV{
		consistencyOK: true,
		treeEntries: []TreeEntry{
			{URI: "viking://resources/git/repo/README.md"},
			{URI: "viking://resources/specs/auth/spec.md"},
		},
	}

	w := NewWatchdog(WatchdogConfig{
		Interval: 5 * time.Minute,
		Now:      func() time.Time { return now },
	}, lister, ov, passThroughSanitizer)

	w.RunOnce(context.Background())

	st := w.Status()
	if !st.Enabled || st.State != WatchdogStateOK {
		t.Fatalf("expected enabled ok, got %+v", st)
	}
	if st.ExpectedMaterials != 2 || st.IndexedMaterials != 2 || st.MissingMaterials != 0 {
		t.Fatalf("unexpected counts: %+v", st)
	}
	if ov.batchCalls != 0 || ov.putCalls != 0 {
		t.Fatalf("expected no writes on consistent index, got batch=%d put=%d", ov.batchCalls, ov.putCalls)
	}
}

func TestWatchdog_AutoHealMissingMaterialsInBatches(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	lister := &fakeWatchdogLister{
		materials: []WatchdogMaterial{
			{ID: "m1", VikingURI: "viking://resources/git/repo/a.md", Title: "A", BodyText: "body a", Zone: "confirmed"},
			{ID: "m2", VikingURI: "viking://resources/git/repo/b.md", Title: "B", BodyText: "body b", Zone: "confirmed"},
			{ID: "m3", VikingURI: "viking://resources/git/repo/c.md", Title: "C", BodyText: "body c", Zone: "confirmed"},
		},
	}
	ov := &fakeWatchdogOV{
		consistencyOK: true,
		treeEntries:   nil, // пустой индекс OpenViking
	}

	w := NewWatchdog(WatchdogConfig{
		Interval:  5 * time.Minute,
		BatchSize: 2,
		Now:       func() time.Time { return now },
	}, lister, ov, passThroughSanitizer)

	w.RunOnce(context.Background())

	st := w.Status()
	if st.State != WatchdogStateOK {
		t.Fatalf("expected state ok after heal, got %+v", st)
	}
	if st.LastHealAt == nil {
		t.Fatalf("expected LastHealAt to be set")
	}
	if st.MissingMaterials != 0 || st.IndexedMaterials != 3 {
		t.Fatalf("expected all 3 materials indexed, got %+v", st)
	}
	if ov.batchCalls != 2 {
		t.Fatalf("expected 2 batch calls (batchSize=2 for 3 items), got %d", ov.batchCalls)
	}
	if ov.waitCalls != 1 {
		t.Fatalf("expected WaitProcessed to be called once, got %d", ov.waitCalls)
	}
}

func TestWatchdog_HealCooldownPreventsRepeatedWrites(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	cur := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	lister := &fakeWatchdogLister{
		materials: []WatchdogMaterial{
			{ID: "m1", VikingURI: "viking://resources/git/repo/a.md", Title: "A", BodyText: "body a"},
		},
	}
	ov := &fakeWatchdogOV{consistencyOK: true}

	w := NewWatchdog(WatchdogConfig{
		Interval:     1 * time.Minute,
		HealCooldown: 5 * time.Minute,
		Now:          func() time.Time { return cur },
	}, lister, ov, passThroughSanitizer)

	// Первый запуск: восстанавливает.
	w.RunOnce(context.Background())
	if ov.batchCalls != 1 {
		t.Fatalf("expected 1 batch call on first heal, got %d", ov.batchCalls)
	}

	// Второй запуск через 1 минуту (< 5m cooldown), ресурс все еще отсутствует.
	cur = cur.Add(1 * time.Minute)
	w.RunOnce(context.Background())

	st := w.Status()
	if st.State != WatchdogStateDegraded || st.LastError != "heal_cooldown_active" {
		t.Fatalf("expected degraded with heal_cooldown_active, got %+v", st)
	}
	if ov.batchCalls != 1 {
		t.Fatalf("expected no additional batch calls during cooldown, got %d", ov.batchCalls)
	}
}

func TestWatchdog_FailClosedBlocksSecretWithoutLeaking(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	const secretVal = "SUPER_SECRET_TOKEN_XYZ_987654"

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))

	lister := &fakeWatchdogLister{
		materials: []WatchdogMaterial{
			{ID: "m-secret", VikingURI: "viking://resources/git/repo/secret.md", Title: "Secret", BodyText: "token=" + secretVal},
			{ID: "m-clean", VikingURI: "viking://resources/git/repo/clean.md", Title: "Clean", BodyText: "safe markdown"},
		},
	}
	ov := &fakeWatchdogOV{consistencyOK: true}

	w := NewWatchdog(WatchdogConfig{
		Interval: 5 * time.Minute,
		Logger:   logger,
		Now:      func() time.Time { return now },
	}, lister, ov, func(raw string) (string, bool, string) {
		if strings.Contains(raw, secretVal) {
			return "", true, "generic-secret"
		}
		return raw, false, ""
	})

	w.RunOnce(context.Background())

	st := w.Status()
	if st.BlockedMaterials != 1 {
		t.Fatalf("expected 1 blocked material, got %+v", st)
	}
	for _, uri := range ov.publishedURIs {
		if strings.Contains(uri, "secret.md") {
			t.Fatalf("secret material must not be published: %v", ov.publishedURIs)
		}
	}
	if strings.Contains(logBuf.String(), secretVal) || strings.Contains(st.LastError, secretVal) {
		t.Fatalf("secret value leaked into logs or last_error")
	}
}

func TestWatchdog_FailClosedWithoutScanner(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	lister := &fakeWatchdogLister{
		materials: []WatchdogMaterial{
			{ID: "m1", VikingURI: "viking://resources/git/repo/a.md", Title: "A", BodyText: "body"},
		},
	}
	ov := &fakeWatchdogOV{consistencyOK: true}

	w := NewWatchdog(WatchdogConfig{Interval: 5 * time.Minute}, lister, ov, nil)
	w.RunOnce(context.Background())

	st := w.Status()
	if st.State != WatchdogStateDegraded || st.LastError != "secret_scanner_unavailable" {
		t.Fatalf("expected fail-closed degraded status, got %+v", st)
	}
	if ov.batchCalls != 0 || ov.putCalls != 0 {
		t.Fatalf("expected no writes without scanner")
	}
}

func TestWatchdog_UnavailableOpenVikingDegradesWithoutWrites(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	lister := &fakeWatchdogLister{
		materials: []WatchdogMaterial{
			{ID: "m1", VikingURI: "viking://resources/git/repo/a.md", Title: "A", BodyText: "body"},
		},
	}
	ov := &fakeWatchdogOV{
		healthErr: errors.Join(ErrUnavailable, errors.New("connection refused")),
	}

	w := NewWatchdog(WatchdogConfig{Interval: 5 * time.Minute}, lister, ov, passThroughSanitizer)
	w.RunOnce(context.Background())

	st := w.Status()
	if st.State != WatchdogStateDegraded || st.LastError != "health: unavailable" {
		t.Fatalf("expected degraded health: unavailable, got %+v", st)
	}
	if ov.batchCalls != 0 || ov.putCalls != 0 {
		t.Fatalf("expected no writes when OpenViking is unavailable")
	}
}

func TestWatchdog_StaleThresholdTransitionsToStale(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	cur := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	lister := &fakeWatchdogLister{}
	ov := &fakeWatchdogOV{consistencyOK: true}

	w := NewWatchdog(WatchdogConfig{
		Interval:       5 * time.Minute,
		StaleThreshold: 10 * time.Minute,
		Now:            func() time.Time { return cur },
	}, lister, ov, passThroughSanitizer)

	w.RunOnce(context.Background())
	if st := w.Status(); st.State != WatchdogStateOK {
		t.Fatalf("expected ok right after check, got %+v", st)
	}

	cur = cur.Add(11 * time.Minute)
	if st := w.Status(); st.State != WatchdogStateStale {
		t.Fatalf("expected stale after threshold, got %+v", st)
	}
}

func TestWatchdog_TruncatedTreeGuardBlocksMassRepublish(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	lister := &fakeWatchdogLister{
		materials: []WatchdogMaterial{
			{ID: "m1", VikingURI: "viking://resources/repos/acme/app/specs/a/spec.md", Title: "A", BodyText: "body a"},
			{ID: "m2", VikingURI: "viking://resources/repos/acme/app/specs/b/spec.md", Title: "B", BodyText: "body b"},
		},
	}
	// Tree вернул только каталоги (урезан по глубине), Glob пустой, но Stat подтверждает наличие ресурса.
	ov := &fakeWatchdogOV{
		treeEntries: []TreeEntry{
			{URI: "viking://resources/repos", IsDir: true},
			{URI: "viking://resources/repos/acme", IsDir: true},
		},
		statPresent: map[string]bool{
			"viking://resources/repos/acme/app/specs/a/spec.md": true,
		},
		consistencyOK: true,
	}

	w := NewWatchdog(WatchdogConfig{Interval: 5 * time.Minute}, lister, ov, passThroughSanitizer)
	w.RunOnce(context.Background())

	st := w.Status()
	if st.State != WatchdogStateDegraded {
		t.Fatalf("expected degraded state on truncated tree, got %+v", st)
	}
	if ov.batchCalls != 0 || ov.putCalls != 0 || len(ov.publishedURIs) != 0 {
		t.Fatalf("expected zero republish calls on truncated tree, got batch=%d put=%d uris=%v", ov.batchCalls, ov.putCalls, ov.publishedURIs)
	}
}

func TestWatchdog_TruncatedTreeFallsBackToGlob(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	lister := &fakeWatchdogLister{
		materials: []WatchdogMaterial{
			{ID: "m1", VikingURI: "viking://resources/repos/acme/app/specs/a/spec.md", Title: "A", BodyText: "body a"},
		},
	}
	ov := &fakeWatchdogOV{
		treeEntries: []TreeEntry{
			{URI: "viking://resources/repos", IsDir: true},
		},
		globURIs:      []string{"viking://resources/repos/acme/app/specs/a/spec.md/"},
		consistencyOK: true,
	}

	w := NewWatchdog(WatchdogConfig{Interval: 5 * time.Minute}, lister, ov, passThroughSanitizer)
	w.RunOnce(context.Background())

	st := w.Status()
	if st.State != WatchdogStateOK || st.IndexedMaterials != 1 || st.MissingMaterials != 0 {
		t.Fatalf("expected OK via Glob fallback with normalized URI, got %+v", st)
	}
	if ov.batchCalls != 0 || ov.putCalls != 0 {
		t.Fatalf("expected no writes when Glob confirms material exists")
	}
}

func TestWatchdog_EmptyDirsWithMissingStatStillHeals(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	lister := &fakeWatchdogLister{
		materials: []WatchdogMaterial{
			{ID: "m1", VikingURI: "viking://resources/repos/acme/app/specs/a/spec.md", Title: "A", BodyText: "body a"},
		},
	}
	ov := &fakeWatchdogOV{
		treeEntries: []TreeEntry{
			{URI: "viking://resources/repos", IsDir: true},
		},
		statPresent:   map[string]bool{},
		consistencyOK: true,
	}

	w := NewWatchdog(WatchdogConfig{Interval: 5 * time.Minute}, lister, ov, passThroughSanitizer)
	w.RunOnce(context.Background())

	st := w.Status()
	if st.State != WatchdogStateOK || ov.batchCalls != 1 || len(ov.publishedURIs) == 0 || ov.publishedURIs[0] != "viking://resources/repos/acme/app/specs/a/spec.md" {
		t.Fatalf("expected normal heal when Stat returns ErrNotFound, state=%+v batch=%d published=%v", st, ov.batchCalls, ov.publishedURIs)
	}
}
