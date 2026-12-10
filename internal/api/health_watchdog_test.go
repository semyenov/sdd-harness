package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type stubWatchdogProvider struct {
	st openviking.WatchdogStatus
}

func (s stubWatchdogProvider) Status() openviking.WatchdogStatus {
	return s.st
}

func TestHealthIncludesOpenVikingWatchdog(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	router, _ := NewRouter(Dependencies{
		Repo: store.NewMemoryStore(),
		OVWatchdog: stubWatchdogProvider{
			st: openviking.WatchdogStatus{
				Enabled:           true,
				State:             openviking.WatchdogStateOK,
				LastCheckAt:       &now,
				ExpectedMaterials: 12,
				IndexedMaterials:  12,
				MissingMaterials:  0,
			},
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}

	var body HealthBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode health response: %v", err)
	}
	if body.OpenVikingWatchdog == nil {
		t.Fatalf("expected openviking_watchdog in /health response")
	}
	if !body.OpenVikingWatchdog.Enabled || body.OpenVikingWatchdog.State != openviking.WatchdogStateOK {
		t.Fatalf("unexpected watchdog status: %+v", body.OpenVikingWatchdog)
	}
	if body.OpenVikingWatchdog.ExpectedMaterials != 12 || body.OpenVikingWatchdog.IndexedMaterials != 12 {
		t.Fatalf("unexpected watchdog counts: %+v", body.OpenVikingWatchdog)
	}
}
