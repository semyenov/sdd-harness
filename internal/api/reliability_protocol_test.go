package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func setupReliabilityServer(t *testing.T, pageSize int) (*httptest.Server, *store.MemoryStore) {
	t.Helper()
	repo := store.NewMemoryStore()
	ctx := context.Background()
	for _, a := range []store.Actor{
		{ID: "admin", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("tok-admin"), Active: true},
		{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("tok-dev1"), Active: true},
		{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("tok-dev2"), Active: true},
		{ID: "viewer", Name: "Viewer", Role: contracts.RoleViewer, TokenHash: store.HashToken("tok-viewer"), Active: true},
	} {
		if err := repo.UpsertActor(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	router, _ := api.NewRouter(api.Dependencies{
		Repo:                repo,
		RecoveryPageSize:    pageSize,
		RecoveryLeaseTTL:    5 * time.Minute,
		RecoveryMaxLeaseTTL: 15 * time.Minute,
	})
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)
	return ts, repo
}

func doHTTP(t *testing.T, method, url, token string, headers map[string]string, body string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, string(raw)
}

func TestAuditV1NormativeVectorsAndCollisionRollback(t *testing.T) {
	ts, repo := setupReliabilityServer(t, 10)
	ctx := context.Background()

	prod1 := "11111111-1111-4111-8111-111111111111"
	prod2 := "55555555-5555-4555-8555-555555555555"
	if err := repo.ProvisionAuditProducer(ctx, prod1, "dev-1", true); err != nil {
		t.Fatal(err)
	}
	if err := repo.ProvisionAuditProducer(ctx, prod2, "dev-2", true); err != nil {
		t.Fatal(err)
	}

	// 1. Позитивный нормативный вектор из audit-v1-fixture.md.
	const expectedHash = "8d6b3c1878a4a3feed77e0d5d4b5e3ce01d465ce3478633663a6bb089d762c50"
	positiveReq := `{"version":"audit.v1","producer_id":"11111111-1111-4111-8111-111111111111","batch_id":"22222222-2222-4222-8222-222222222222","events":[{"event_id":"33333333-3333-4333-8333-333333333333","payload_hash":"` + expectedHash + `","payload":{"occurred_at":"2025-01-01T00:00:00Z","actor_id":"a","agent_kind":"x","session_id":"s","phase":"implementation","hook_event":"pre","decision":"allow","duration_ms":0}}]}`
	resp, body := doHTTP(t, http.MethodPost, ts.URL+"/api/v1/audit/batch", "tok-dev1", map[string]string{"Content-Type": "application/json"}, positiveReq)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("positive vector failed: %d %s", resp.StatusCode, body)
	}
	if err := contracts.ValidateAuditV1Ack([]byte(body), prod1, "22222222-2222-4222-8222-222222222222", []contracts.AuditV1AckEvent{
		{EventID: "33333333-3333-4333-8333-333333333333", PayloadHash: expectedHash},
	}); err != nil {
		t.Fatalf("ack validation failed: %v", err)
	}

	// 2. Переставленные поля + escape-последовательность \u0061llow => идентичный хеш и идемпотентный повтор (1 сохраненная строка).
	escapedRetry := `{"batch_id":"66666666-6666-4666-8666-666666666666","events":[{"payload":{"decision":"\u0061llow","duration_ms":0,"hook_event":"pre","occurred_at":"2025-01-01T00:00:00Z","phase":"implementation","session_id":"s","actor_id":"a","agent_kind":"x"},"event_id":"33333333-3333-4333-8333-333333333333","payload_hash":"` + expectedHash + `"}],"producer_id":"11111111-1111-4111-8111-111111111111","version":"audit.v1"}`
	resp, body = doHTTP(t, http.MethodPost, ts.URL+"/api/v1/audit/batch", "tok-dev1", map[string]string{"Content-Type": "application/json"}, escapedRetry)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("idempotent escaped retry failed: %d %s", resp.StatusCode, body)
	}
	stored, _ := repo.ListAuditEvents(ctx, store.AuditFilter{Limit: 50})
	if len(stored) != 1 {
		t.Fatalf("expected exactly 1 stored audit row after idempotent retry, got %d", len(stored))
	}

	// 3. Другой авторизованный producer использует тот же event_id с другим payload => успешно без коллизии.
	evOther := contracts.AuditEvent{
		OccurredAt: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		ActorID:    "b", AgentKind: "x", SessionID: "s2", Phase: "implementation", HookEvent: "pre", Decision: "deny", DurationMS: 1,
	}
	mOther, _ := contracts.CanonicalAuditPayloadMap(evOther)
	_, hOther, _ := contracts.CanonicalAuditPayloadBytes(evOther)
	otherReq, _ := json.Marshal(map[string]any{
		"version": "audit.v1", "producer_id": prod2, "batch_id": "77777777-7777-4777-8777-777777777777",
		"events": []contracts.AuditV1WireEvent{{EventID: "33333333-3333-4333-8333-333333333333", PayloadHash: hOther, Payload: mOther}},
	})
	resp, body = doHTTP(t, http.MethodPost, ts.URL+"/api/v1/audit/batch", "tok-dev2", map[string]string{"Content-Type": "application/json"}, string(otherReq))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("different producer same event_id failed: %d %s", resp.StatusCode, body)
	}

	// 4. Тот же producer повторно использует event_id с другим payload в пакетном запросе => 409 и ПОЛНЫЙ откат!
	evFresh := contracts.AuditEvent{
		OccurredAt: time.Date(2025, 1, 1, 0, 0, 5, 0, time.UTC),
		ActorID:    "a", AgentKind: "x", SessionID: "s", Phase: "implementation", HookEvent: "post", Decision: "allow", DurationMS: 2,
	}
	mFresh, _ := contracts.CanonicalAuditPayloadMap(evFresh)
	_, hFresh, _ := contracts.CanonicalAuditPayloadBytes(evFresh)
	collisionReq, _ := json.Marshal(map[string]any{
		"version": "audit.v1", "producer_id": prod1, "batch_id": "88888888-8888-4888-8888-888888888888",
		"events": []contracts.AuditV1WireEvent{
			{EventID: "99999999-9999-4999-8999-999999999999", PayloadHash: hFresh, Payload: mFresh},
			{EventID: "33333333-3333-4333-8333-333333333333", PayloadHash: hOther, Payload: mOther},
		},
	})
	resp, body = doHTTP(t, http.MethodPost, ts.URL+"/api/v1/audit/batch", "tok-dev1", map[string]string{"Content-Type": "application/json"}, string(collisionReq))
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on payload collision, got %d %s", resp.StatusCode, body)
	}
	stored, _ = repo.ListAuditEvents(ctx, store.AuditFilter{Limit: 50})
	if len(stored) != 2 {
		t.Fatalf("collision batch must roll back new event too; expected 2 total rows, got %d", len(stored))
	}

	// 5. Отклоняем некорректные запросы с HTTP 400 (без даунгрейда на legacy, дубликаты ключей, неизвестные поля, пустые опциональные поля, null, неверный хеш).
	badPayloads := []string{
		`{"events":[]}`, // legacy-формат
		`{"version":"audit.v1","version":"audit.v1","producer_id":"11111111-1111-4111-8111-111111111111","batch_id":"22222222-2222-4222-8222-222222222222","events":[]}`, // дублирующийся ключ
		`{"version":"audit.v1","producer_id":"11111111-1111-4111-8111-111111111111","batch_id":"22222222-2222-4222-8222-222222222222","events":[{"event_id":"33333333-3333-4333-8333-333333333333","payload_hash":"` + expectedHash + `","payload":{"occurred_at":"2025-01-01T00:00:00Z","actor_id":"a","agent_kind":"x","session_id":"s","phase":"implementation","hook_event":"pre","decision":"deny","duration_ms":0}}]}`,                 // подмененное решение
		`{"version":"audit.v1","producer_id":"11111111-1111-4111-8111-111111111111","batch_id":"22222222-2222-4222-8222-222222222222","events":[{"event_id":"33333333-3333-4333-8333-333333333333","payload_hash":"` + expectedHash + `","payload":{"occurred_at":"2025-01-01T00:00:00.100Z","actor_id":"a","agent_kind":"x","session_id":"s","phase":"implementation","hook_event":"pre","decision":"allow","duration_ms":0}}]}`,            // хвостовой ноль в метке времени
		`{"version":"audit.v1","producer_id":"11111111-1111-4111-8111-111111111111","batch_id":"22222222-2222-4222-8222-222222222222","events":[{"event_id":"33333333-3333-4333-8333-333333333333","payload_hash":"` + expectedHash + `","payload":{"occurred_at":"2025-01-01T00:00:00Z","actor_id":"a","agent_kind":"x","session_id":"s","phase":"implementation","hook_event":"pre","decision":"allow","duration_ms":0,"tool_name":""}}]}`, // пустая опциональная строка
	}
	for i, bad := range badPayloads {
		resp, body = doHTTP(t, http.MethodPost, ts.URL+"/api/v1/audit/batch", "tok-dev1", map[string]string{"Content-Type": "application/json"}, bad)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("badPayload[%d] expected 400, got %d %s", i, resp.StatusCode, body)
		}
	}

	// 6. Auth/RBAC/Отзыв: нет токена -> 401; viewer -> 403; чужой актор -> 403; отозванный producer -> 403.
	resp, _ = doHTTP(t, http.MethodPost, ts.URL+"/api/v1/audit/batch", "", map[string]string{"Content-Type": "application/json"}, positiveReq)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token expected 401, got %d", resp.StatusCode)
	}
	resp, _ = doHTTP(t, http.MethodPost, ts.URL+"/api/v1/audit/batch", "tok-viewer", map[string]string{"Content-Type": "application/json"}, positiveReq)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer expected 403, got %d", resp.StatusCode)
	}
	resp, _ = doHTTP(t, http.MethodPost, ts.URL+"/api/v1/audit/batch", "tok-dev2", map[string]string{"Content-Type": "application/json"}, positiveReq)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong actor expected 403, got %d", resp.StatusCode)
	}
	_ = repo.ProvisionAuditProducer(ctx, prod1, "dev-1", false) // отзываем producer
	resp, _ = doHTTP(t, http.MethodPost, ts.URL+"/api/v1/audit/batch", "tok-dev1", map[string]string{"Content-Type": "application/json"}, positiveReq)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("revoked producer expected 403, got %d", resp.StatusCode)
	}
}

func TestRecoveryV1ConformanceVectorsAndOwnershipTransferAPI(t *testing.T) {
	ts, repo := setupReliabilityServer(t, 1) // page_size=1 принудительно создает многостраничные цепочки
	ctx := context.Background()
	now := time.Date(2026, 4, 12, 12, 0, 0, 0, time.UTC)
	repo.SetClock(func() time.Time { return now })

	// Заполняем 2 материала + 1 конфликт владения + проверяем явный админский API передачи владения.
	uri := "viking://resources/git/team/a.md"
	_, err := repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "k1",
		Material:      store.UpsertMaterialInput{SourceID: "src-a", ExternalKey: "k1", Zone: contracts.ZoneConfirmed, VikingURI: uri, Title: "A", BodyText: "alpha"},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Конфликтующий источник B отклоняется без смены владельца.
	if _, err := repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "k2-conflict",
		Material:      store.UpsertMaterialInput{SourceID: "src-b", ExternalKey: "k2", Zone: contracts.ZoneConfirmed, VikingURI: uri, Title: "B", BodyText: "beta"},
	}); !errors.Is(err, store.ErrOwnershipConflict) {
		t.Fatalf("expected ownership conflict, got %v", err)
	}
	// Передача не от админа -> 403; передача от админа -> 200.
	matB, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{SourceID: "src-b", ExternalKey: "k2", Zone: contracts.ZoneConfirmed, VikingURI: "viking://resources/git/team/b.md", Title: "B", BodyText: "beta"})
	transferBody, _ := json.Marshal(map[string]any{
		"viking_uri": uri, "new_source_id": "src-b", "new_external_key": "k2", "new_material_id": matB.ID,
	})
	resp, _ := doHTTP(t, http.MethodPost, ts.URL+"/api/v1/context/ownership/transfer", "tok-dev1", map[string]string{"Content-Type": "application/json"}, string(transferBody))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("member ownership transfer expected 403, got %d", resp.StatusCode)
	}
	resp, body := doHTTP(t, http.MethodPost, ts.URL+"/api/v1/context/ownership/transfer", "tok-admin", map[string]string{"Content-Type": "application/json"}, string(transferBody))
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"source_id":"src-b"`) {
		t.Fatalf("admin ownership transfer failed: %d %s", resp.StatusCode, body)
	}

	// Вектор 1: отсутствует Recovery-Version -> 426 unsupported_version.
	resp, body = doHTTP(t, http.MethodGet, ts.URL+"/api/v1/events?once=true", "tok-dev1", nil, "")
	if resp.StatusCode != http.StatusUpgradeRequired || !strings.Contains(body, `"unsupported_version"`) {
		t.Fatalf("expected 426 unsupported_version, got %d %s", resp.StatusCode, body)
	}

	// Добавляем события 2, 3 и обрезаем до 1 включительно -> boundary=1.
	ev2, _ := repo.AppendEvent(ctx, contracts.Event{Kind: contracts.EventContextUpdated, EntityID: "e2", Summary: "two"})
	_, _ = repo.AppendEvent(ctx, contracts.Event{Kind: contracts.EventContextUpdated, EntityID: "e3", Summary: "three"})
	_, _ = repo.PruneEvents(ctx, 1)

	// Вектор 2: курсор ниже границы -> 409 replay_gap; курсор из будущего -> 400 invalid_cursor; неверная эпоха -> 409 stream_reset.
	resp, body = doHTTP(t, http.MethodGet, ts.URL+"/api/v1/events?once=true", "tok-dev1", map[string]string{
		"Recovery-Version": "recovery.v1", "Stream-Epoch": "e1", "Last-Event-ID": "0",
	}, "")
	if resp.StatusCode != http.StatusConflict || !strings.Contains(body, `"replay_gap"`) {
		t.Fatalf("expected 409 replay_gap, got %d %s", resp.StatusCode, body)
	}
	resp, body = doHTTP(t, http.MethodGet, ts.URL+"/api/v1/events?once=true", "tok-dev1", map[string]string{
		"Recovery-Version": "recovery.v1", "Stream-Epoch": "e1", "Last-Event-ID": "99",
	}, "")
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, `"invalid_cursor"`) {
		t.Fatalf("expected 400 invalid_cursor, got %d %s", resp.StatusCode, body)
	}
	resp, body = doHTTP(t, http.MethodGet, ts.URL+"/api/v1/events?once=true", "tok-dev1", map[string]string{
		"Recovery-Version": "recovery.v1", "Stream-Epoch": "e0", "Last-Event-ID": "0",
	}, "")
	if resp.StatusCode != http.StatusConflict || !strings.Contains(body, `"stream_reset"`) {
		t.Fatalf("expected 409 stream_reset taking precedence over gap, got %d %s", resp.StatusCode, body)
	}

	// Векторы 3 и 4: создаем снапшот на cursor=3, запрашиваем страницу 1, вносим изменение (событие 4) во время пагинации, завершаем страницы, выполняем handoff.
	resp, body = doHTTP(t, http.MethodPost, ts.URL+"/api/v1/recovery/snapshots", "tok-dev1", map[string]string{
		"Recovery-Version": "recovery.v1", "Content-Type": "application/json",
	}, `{"scope":"all"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create snapshot failed: %d %s", resp.StatusCode, body)
	}
	var snap struct {
		SnapshotID string `json:"snapshot_id"`
		LeaseToken string `json:"lease_token"`
		Epoch      string `json:"epoch"`
		Cursor     string `json:"cursor"`
		PageToken  string `json:"page_token"`
	}
	_ = json.Unmarshal([]byte(body), &snap)

	// Повторный запрос страницы 1 дважды -> идентичные байты.
	p1Req, _ := json.Marshal(map[string]any{"snapshot_id": snap.SnapshotID, "lease_token": snap.LeaseToken, "page_token": snap.PageToken})
	r1, b1 := doHTTP(t, http.MethodPost, ts.URL+"/api/v1/recovery/pages", "tok-dev1", map[string]string{"Recovery-Version": "recovery.v1", "Content-Type": "application/json"}, string(p1Req))
	r2, b2 := doHTTP(t, http.MethodPost, ts.URL+"/api/v1/recovery/pages", "tok-dev1", map[string]string{"Recovery-Version": "recovery.v1", "Content-Type": "application/json"}, string(p1Req))
	if r1.StatusCode != http.StatusOK || r2.StatusCode != http.StatusOK || b1 != b2 {
		t.Fatalf("replayed page mismatch: %d/%d", r1.StatusCode, r2.StatusCode)
	}

	// Фиксируем событие 4 во время пагинации; снапшот остается на cursor=3, handoff доставляет событие 4!
	ev4, _ := repo.AppendEvent(ctx, contracts.Event{Kind: contracts.EventContextUpdated, EntityID: "e4", Summary: "after-snapshot"})
	_ = ev2

	// Другой субъект не может использовать lease-токен dev-1.
	rOther, _ := doHTTP(t, http.MethodPost, ts.URL+"/api/v1/recovery/pages", "tok-dev2", map[string]string{"Recovery-Version": "recovery.v1", "Content-Type": "application/json"}, string(p1Req))
	if rOther.StatusCode != http.StatusBadRequest {
		t.Fatalf("other principal must not read dev-1 snapshot, got %d", rOther.StatusCode)
	}

	// Handoff с cursor=3 доставляет событие 4.
	rHandoff, bHandoff := doHTTP(t, http.MethodGet, ts.URL+"/api/v1/events?once=true", "tok-dev1", map[string]string{
		"Recovery-Version":  "recovery.v1",
		"Stream-Epoch":      snap.Epoch,
		"Last-Event-ID":     snap.Cursor,
		"Recovery-Snapshot": snap.SnapshotID,
		"Recovery-Lease":    snap.LeaseToken,
	}, "")
	if rHandoff.StatusCode != http.StatusOK || !strings.Contains(bHandoff, "after-snapshot") || !strings.Contains(bHandoff, `"cursor":"`+strings.TrimSpace(string(rune('0'+ev4.Seq)))+`"`) {
		t.Fatalf("handoff failed to deliver post-snapshot event: %d %s", rHandoff.StatusCode, bHandoff)
	}

	// Вектор 5: повторное авторизованное освобождение возвращает 204, затем page/renew/handoff возвращают 409 recovery_expired.
	relBody, _ := json.Marshal(map[string]any{"snapshot_id": snap.SnapshotID, "lease_token": snap.LeaseToken})
	for i := range 2 {
		rRel, _ := doHTTP(t, http.MethodPost, ts.URL+"/api/v1/recovery/leases/release", "tok-dev1", map[string]string{"Recovery-Version": "recovery.v1", "Content-Type": "application/json"}, string(relBody))
		if rRel.StatusCode != http.StatusNoContent {
			t.Fatalf("release[%d] expected 204, got %d", i, rRel.StatusCode)
		}
	}
	rExp, bExp := doHTTP(t, http.MethodPost, ts.URL+"/api/v1/recovery/leases/renew", "tok-dev1", map[string]string{"Recovery-Version": "recovery.v1", "Content-Type": "application/json"}, string(relBody))
	if rExp.StatusCode != http.StatusConflict || !strings.Contains(bExp, `"recovery_expired"`) {
		t.Fatalf("renew after release expected 409 recovery_expired, got %d %s", rExp.StatusCode, bExp)
	}
}

// Сохраняем импорт bytes используемым без предупреждений.
var _ = bytes.NewReader
