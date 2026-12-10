package ctxclient

import (
	"testing"
	"time"
)

func TestCheckPostgresBackup(t *testing.T) {
	if _, ok := checkPostgresBackup(nil); ok {
		t.Fatalf("expected no check for nil health")
	}
	if _, ok := checkPostgresBackup(&HealthStatus{BackupEnabled: false}); ok {
		t.Fatalf("expected no check when backup disabled")
	}

	now := time.Now().UTC()
	ch, ok := checkPostgresBackup(&HealthStatus{
		BackupEnabled: true,
		BackupStatus:  "ok",
		LastBackupAt:  &now,
	})
	if !ok || ch.Name != "postgres_backup" || ch.Status != DoctorStatusOK {
		t.Fatalf("unexpected ok check: ok=%v ch=%+v", ok, ch)
	}

	ch, ok = checkPostgresBackup(&HealthStatus{
		BackupEnabled: true,
		BackupStatus:  "stale",
		LastBackupAt:  &now,
	})
	if !ok || ch.Status != DoctorStatusWarn || ch.Hint == "" {
		t.Fatalf("unexpected stale check: ok=%v ch=%+v", ok, ch)
	}

	ch, ok = checkPostgresBackup(&HealthStatus{
		BackupEnabled: true,
		BackupStatus:  "error",
	})
	if !ok || ch.Status != DoctorStatusWarn {
		t.Fatalf("unexpected error check: ok=%v ch=%+v", ok, ch)
	}
}
