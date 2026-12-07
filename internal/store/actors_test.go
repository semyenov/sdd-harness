package store

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestGenerateActorTokenEntropyAndFormat(t *testing.T) {
	raw1, hash1, err := GenerateActorToken()
	if err != nil {
		t.Fatalf("GenerateActorToken #1: %v", err)
	}
	raw2, hash2, err := GenerateActorToken()
	if err != nil {
		t.Fatalf("GenerateActorToken #2: %v", err)
	}
	if !strings.HasPrefix(raw1, "sdd_") || len(raw1) != 68 {
		t.Fatalf("unexpected token format: len=%d prefix=%q", len(raw1), raw1[:4])
	}
	if raw1 == raw2 || hash1 == hash2 {
		t.Fatalf("generated tokens must be distinct")
	}
	if hash1 != HashToken(raw1) {
		t.Fatalf("hash mismatch for generated token")
	}
}

func runActorLifecycleContractTest(t *testing.T, repo Repository, suffix string) {
	t.Helper()
	ctx := context.Background()

	admin1ID := "admin-a-" + suffix
	admin2ID := "admin-b-" + suffix
	memberID := "dev-" + suffix
	newID := "qa-" + suffix

	// 1. Safe bootstrap: UpsertActor вставляет отсутствующего актора и НЕ перезаписывает существующего.
	tokAdmin1 := "tok-admin1-" + suffix
	tokMember1 := "tok-member1-" + suffix
	if err := repo.UpsertActor(ctx, Actor{
		ID:        admin1ID,
		Name:      "Admin One",
		Role:      contracts.RoleAdmin,
		TokenHash: HashToken(tokAdmin1),
		Active:    true,
	}); err != nil {
		t.Fatalf("bootstrap admin1: %v", err)
	}
	if err := repo.UpsertActor(ctx, Actor{
		ID:        memberID,
		Name:      "Member One",
		Role:      contracts.RoleMember,
		TokenHash: HashToken(tokMember1),
		Active:    true,
	}); err != nil {
		t.Fatalf("bootstrap member: %v", err)
	}

	// Изменяем роль, токен и статус member в рантайме.
	if _, err := repo.UpdateActorRole(ctx, memberID, contracts.RoleViewer); err != nil {
		t.Fatalf("UpdateActorRole member -> viewer: %v", err)
	}
	rawRot, hashRot, err := GenerateActorToken()
	if err != nil {
		t.Fatalf("GenerateActorToken: %v", err)
	}
	if _, _, err := repo.RotateActorToken(ctx, memberID, hashRot); err != nil {
		t.Fatalf("RotateActorToken member: %v", err)
	}
	if _, _, err := repo.SetActorActive(ctx, memberID, false); err != nil {
		t.Fatalf("SetActorActive member false: %v", err)
	}

	// Повторный UpsertActor со стартовыми параметрами НЕ должен перезаписать рантайм-состояние.
	if err := repo.UpsertActor(ctx, Actor{
		ID:        memberID,
		Name:      "Overwritten Name",
		Role:      contracts.RoleMember,
		TokenHash: HashToken(tokMember1),
		Active:    true,
	}); err != nil {
		t.Fatalf("re-bootstrap member: %v", err)
	}
	gotMember, err := repo.GetActorByID(ctx, memberID)
	if err != nil {
		t.Fatalf("GetActorByID member: %v", err)
	}
	if gotMember.Role != contracts.RoleViewer || gotMember.Active || gotMember.TokenHash != hashRot || gotMember.Name != "Member One" {
		t.Fatalf("re-bootstrap overwrote runtime actor state: %+v", gotMember)
	}
	if _, err := repo.GetActorByTokenHash(ctx, HashToken(tokMember1)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old bootstrap token must remain invalid, got err=%v", err)
	}

	// Повторная активация возвращает доступ по ротированному токену, но не по старому.
	if _, _, err := repo.SetActorActive(ctx, memberID, true); err != nil {
		t.Fatalf("reactivate member: %v", err)
	}
	if gotByTok, err := repo.GetActorByTokenHash(ctx, HashToken(rawRot)); err != nil || gotByTok.ID != memberID {
		t.Fatalf("expected rotated token to authenticate after reactivate: got=%+v err=%v", gotByTok, err)
	}

	// 2. CreateActor + дубликат + валидация + ListAllActors без утечки TokenHash.
	rawNew, hashNew, err := GenerateActorToken()
	if err != nil {
		t.Fatalf("GenerateActorToken new: %v", err)
	}
	created, err := repo.CreateActor(ctx, newID, "QA Engineer", contracts.RoleMember, hashNew)
	if err != nil {
		t.Fatalf("CreateActor: %v", err)
	}
	if created.ID != newID || created.Role != contracts.RoleMember || !created.Active || created.TokenHash != "" {
		t.Fatalf("unexpected created actor: %+v", created)
	}
	if _, err := repo.CreateActor(ctx, newID, "Dup", contracts.RoleViewer, HashToken("dup-"+suffix)); !errors.Is(err, ErrActorAlreadyExists) {
		t.Fatalf("expected ErrActorAlreadyExists on duplicate id, got %v", err)
	}
	if _, err := repo.CreateActor(ctx, "Bad ID!", "Invalid", contracts.RoleMember, HashToken("bad-"+suffix)); !errors.Is(err, ErrInvalidActor) {
		t.Fatalf("expected ErrInvalidActor on invalid id, got %v", err)
	}
	if _, err := repo.CreateActor(ctx, "valid-bad-role-"+suffix, "Name", contracts.Role("superadmin"), HashToken("badrole-"+suffix)); !errors.Is(err, ErrInvalidActor) {
		t.Fatalf("expected ErrInvalidActor on invalid role, got %v", err)
	}
	if gotNew, err := repo.GetActorByTokenHash(ctx, HashToken(rawNew)); err != nil || gotNew.ID != newID {
		t.Fatalf("created actor token auth failed: %+v err=%v", gotNew, err)
	}

	// 3. Транзакционное удаление web_sessions при деактивации и ротации токена.
	sess1Hash := HashToken("sess-deact-" + suffix)
	if err := repo.CreateWebSession(ctx, contracts.WebSession{
		ID:        uuid.NewString(),
		ActorID:   newID,
		CSRFToken: "csrf-1",
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	}, sess1Hash); err != nil {
		t.Fatalf("CreateWebSession #1: %v", err)
	}
	deactActor, revokedDeact, err := repo.SetActorActive(ctx, newID, false)
	if err != nil || deactActor.Active || revokedDeact != 1 {
		t.Fatalf("SetActorActive(false): actor=%+v revoked=%d err=%v", deactActor, revokedDeact, err)
	}
	if _, _, err := repo.GetWebSessionByTokenHash(ctx, sess1Hash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected web session deleted on deactivate, got err=%v", err)
	}
	if _, err := repo.GetActorByTokenHash(ctx, HashToken(rawNew)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deactivated actor token must fail auth, got err=%v", err)
	}

	// ListAllActors включает и активных, и деактивированных, без TokenHash.
	allActors, err := repo.ListAllActors(ctx)
	if err != nil {
		t.Fatalf("ListAllActors: %v", err)
	}
	foundInactive := false
	for _, a := range allActors {
		if a.TokenHash != "" {
			t.Fatalf("ListAllActors leaked TokenHash for %s", a.ID)
		}
		if a.ID == newID && !a.Active {
			foundInactive = true
		}
	}
	if !foundInactive {
		t.Fatalf("ListAllActors did not include deactivated actor %s", newID)
	}

	// Повторно активируем newID, создаем 2 сессии и проверяем RotateActorToken.
	if _, _, err := repo.SetActorActive(ctx, newID, true); err != nil {
		t.Fatalf("reactivate newID: %v", err)
	}
	sess2Hash := HashToken("sess-rot-a-" + suffix)
	sess3Hash := HashToken("sess-rot-b-" + suffix)
	for _, h := range []string{sess2Hash, sess3Hash} {
		if err := repo.CreateWebSession(ctx, contracts.WebSession{
			ID:        uuid.NewString(),
			ActorID:   newID,
			CSRFToken: "csrf-rot",
			ExpiresAt: time.Now().UTC().Add(time.Hour),
		}, h); err != nil {
			t.Fatalf("CreateWebSession rot: %v", err)
		}
	}
	rawNew2, hashNew2, err := GenerateActorToken()
	if err != nil {
		t.Fatalf("GenerateActorToken new2: %v", err)
	}
	_, revokedRot, err := repo.RotateActorToken(ctx, newID, hashNew2)
	if err != nil || revokedRot != 2 {
		t.Fatalf("RotateActorToken: revoked=%d err=%v", revokedRot, err)
	}
	if _, _, err := repo.GetWebSessionByTokenHash(ctx, sess2Hash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected sess2 deleted on rotate, got err=%v", err)
	}
	if _, _, err := repo.GetWebSessionByTokenHash(ctx, sess3Hash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected sess3 deleted on rotate, got err=%v", err)
	}
	if _, err := repo.GetActorByTokenHash(ctx, HashToken(rawNew)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old token must fail after rotation, got err=%v", err)
	}
	if got2, err := repo.GetActorByTokenHash(ctx, HashToken(rawNew2)); err != nil || got2.ID != newID {
		t.Fatalf("new rotated token must work: got=%+v err=%v", got2, err)
	}

	// 4. Защита последнего активного администратора (понижение и деактивация -> ErrLastActiveAdmin).
	adminSessHash := HashToken("sess-admin1-" + suffix)
	if err := repo.CreateWebSession(ctx, contracts.WebSession{
		ID:        uuid.NewString(),
		ActorID:   admin1ID,
		CSRFToken: "csrf-admin",
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	}, adminSessHash); err != nil {
		t.Fatalf("CreateWebSession admin1: %v", err)
	}
	if _, err := repo.UpdateActorRole(ctx, admin1ID, contracts.RoleMember); !errors.Is(err, ErrLastActiveAdmin) {
		t.Fatalf("expected ErrLastActiveAdmin on demoting sole admin, got %v", err)
	}
	if _, _, err := repo.SetActorActive(ctx, admin1ID, false); !errors.Is(err, ErrLastActiveAdmin) {
		t.Fatalf("expected ErrLastActiveAdmin on deactivating sole admin, got %v", err)
	}
	// Сессия последнего админа не должна быть удалена при отказе.
	if _, _, err := repo.GetWebSessionByTokenHash(ctx, adminSessHash); err != nil {
		t.Fatalf("sole admin web session must remain intact after 409 guard: %v", err)
	}

	// 5. Конкурентная попытка деактивировать/понизить двух последних админов одновременно:
	// ровно одна операция проходит, вторая получает ErrLastActiveAdmin.
	_, hashAdmin2, err := GenerateActorToken()
	if err != nil {
		t.Fatalf("GenerateActorToken admin2: %v", err)
	}
	if _, err := repo.CreateActor(ctx, admin2ID, "Admin Two", contracts.RoleAdmin, hashAdmin2); err != nil {
		t.Fatalf("CreateActor admin2: %v", err)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, _, errs[0] = repo.SetActorActive(ctx, admin1ID, false)
	}()
	go func() {
		defer wg.Done()
		<-start
		_, errs[1] = repo.UpdateActorRole(ctx, admin2ID, contracts.RoleMember)
	}()
	close(start)
	wg.Wait()

	successes := 0
	lastAdminConflicts := 0
	for _, e := range errs {
		switch {
		case e == nil:
			successes++
		case errors.Is(e, ErrLastActiveAdmin):
			lastAdminConflicts++
		default:
			t.Fatalf("unexpected concurrent error: %v", e)
		}
	}
	if successes != 1 || lastAdminConflicts != 1 {
		t.Fatalf("expected exactly 1 success and 1 ErrLastActiveAdmin, got successes=%d conflicts=%d errs=%v", successes, lastAdminConflicts, errs)
	}

	// Проверяем, что в системе остался ровно один активный администратор.
	afterAll, err := repo.ListAllActors(ctx)
	if err != nil {
		t.Fatalf("ListAllActors after race: %v", err)
	}
	activeAdmins := 0
	for _, a := range afterAll {
		if a.Active && a.Role == contracts.RoleAdmin {
			activeAdmins++
		}
	}
	if activeAdmins < 1 {
		t.Fatalf("last-active-admin invariant violated: activeAdmins=%d", activeAdmins)
	}
}

func TestActorBootstrapPreservesRuntimeStateAndLifecycleMemory(t *testing.T) {
	m := NewMemoryStore()
	runActorLifecycleContractTest(t, m, "mem")
}
