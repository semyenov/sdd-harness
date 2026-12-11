package store

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestPGStoreTransactionalMaterialTiersAndRevertReactivation(t *testing.T) {
	pg, pool := openIsolatedPostgresStoreWithPool(t)
	defer pg.Close()
	ctx := context.Background()

	if err := pg.UpsertSource(ctx, Source{ID: "src-tier", Name: "repo-tier", Kind: "git", Enabled: true}); err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}

	// 1. UpsertMaterial must persist abstract_l0 and overview_l1 inside tx.
	mat, changed, err := pg.UpsertMaterial(ctx, UpsertMaterialInput{
		SourceID:    "src-tier",
		ExternalKey: "git:repo-tier:docs/upsert.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/git/repo-tier/docs/upsert.md",
		Title:       "Upsert Guide",
		BodyText:    "# Upsert Guide\n\nTransactional tier summary.\n\n## Details\n\nMore text.\n",
	})
	if err != nil || !changed {
		t.Fatalf("UpsertMaterial: changed=%v err=%v", changed, err)
	}
	var l0, l1 string
	if err := pool.QueryRow(ctx, `SELECT COALESCE(abstract_l0, ''), COALESCE(overview_l1, '') FROM material_versions WHERE id = $1`, mat.CurrentVersionID).Scan(&l0, &l1); err != nil {
		t.Fatalf("query material_versions for UpsertMaterial: %v", err)
	}
	if strings.TrimSpace(l0) == "" || strings.TrimSpace(l1) == "" {
		t.Fatalf("expected non-empty abstract_l0 and overview_l1 from UpsertMaterial, got l0=%q l1=%q", l0, l1)
	}

	// 2. CommitSourceVersion must persist abstract_l0 and overview_l1 inside tx.
	const uri = "viking://resources/git/repo-tier/docs/revert.md"
	const body = "# Revert Guide\n\nStable body text for git revert test.\n"
	res1, err := pg.CommitSourceVersion(ctx, AtomicIngestInput{
		Material: UpsertMaterialInput{
			SourceID:    "src-tier",
			ExternalKey: "git:repo-tier:docs/revert.md",
			Zone:        contracts.ZoneConfirmed,
			VikingURI:   uri,
			Title:       "Revert Guide",
			BodyText:    body,
		},
	})
	if err != nil {
		t.Fatalf("CommitSourceVersion v1: %v", err)
	}
	l0, l1 = "", ""
	if err := pool.QueryRow(ctx, `SELECT COALESCE(abstract_l0, ''), COALESCE(overview_l1, '') FROM material_versions WHERE id = $1`, res1.Material.CurrentVersionID).Scan(&l0, &l1); err != nil {
		t.Fatalf("query material_versions for CommitSourceVersion: %v", err)
	}
	if strings.TrimSpace(l0) == "" || strings.TrimSpace(l1) == "" {
		t.Fatalf("expected non-empty abstract_l0 and overview_l1 from CommitSourceVersion, got l0=%q l1=%q", l0, l1)
	}

	// 3. RevokeMaterial followed by CommitSourceVersion with IDENTICAL SHA-256 (git revert):
	//    exposure must return to 'active' and pending_delete intent must be superseded.
	if err := pg.RevokeMaterial(ctx, res1.Material.ID); err != nil {
		t.Fatalf("RevokeMaterial: %v", err)
	}
	revokedMat, err := pg.GetMaterial(ctx, res1.Material.ID)
	if err != nil || revokedMat.Exposure != contracts.ExposureRevoked {
		t.Fatalf("expected revoked material, got %+v err=%v", revokedMat, err)
	}

	res2, err := pg.CommitSourceVersion(ctx, AtomicIngestInput{
		Material: UpsertMaterialInput{
			SourceID:    "src-tier",
			ExternalKey: "git:repo-tier:docs/revert.md",
			Zone:        contracts.ZoneConfirmed,
			VikingURI:   uri,
			Title:       "Revert Guide",
			BodyText:    body,
		},
	})
	if err != nil {
		t.Fatalf("CommitSourceVersion revert restore: %v", err)
	}
	restoredMat, err := pg.GetMaterial(ctx, res1.Material.ID)
	if err != nil || restoredMat.Exposure != contracts.ExposureActive {
		t.Fatalf("expected restored material exposure=active, got %+v err=%v", restoredMat, err)
	}
	active, err := pg.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneConfirmed})
	if err != nil {
		t.Fatalf("ListActiveMaterials: %v", err)
	}
	foundRestored := false
	for _, m := range active {
		if m.ID == res1.Material.ID {
			foundRestored = true
			break
		}
	}
	if !foundRestored {
		t.Fatalf("expected restored material %s in ListActiveMaterials", res1.Material.ID)
	}

	pending, err := pg.ListPendingPublicationIntents(ctx, 50)
	if err != nil {
		t.Fatalf("ListPendingPublicationIntents: %v", err)
	}
	for _, it := range pending {
		if it.VikingURI == uri && it.Status == PublicationPendingDelete {
			t.Fatalf("stale pending_delete intent was not superseded: %+v", it)
		}
	}
	foundNewPending := false
	for _, it := range pending {
		if it.ID == res2.Intent.ID && it.Status == PublicationPending {
			foundNewPending = true
		}
	}
	if !foundNewPending {
		t.Fatalf("expected new pending intent %s in ListPendingPublicationIntents, got %+v", res2.Intent.ID, pending)
	}
}

func TestPGStoreRecoverySnapshotMultirepoUniqueSpecURIs(t *testing.T) {
	pg := openIsolatedPostgresStore(t)
	defer pg.Close()
	ctx := context.Background()

	if err := pg.UpsertActor(ctx, Actor{ID: "dev-snap", Name: "Dev Snap", Role: contracts.RoleMember, TokenHash: HashToken("tok-snap"), Active: true}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}
	mat, _, err := pg.UpsertMaterial(ctx, UpsertMaterialInput{
		ExternalKey: "snap-mat",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/specs/auth/spec.md",
		Title:       "Auth Spec",
		BodyText:    "# Auth\n",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial: %v", err)
	}

	if _, _, err := pg.UpsertSpecForRepo(ctx, "repo-a", "auth", "Auth A", mat.ID, HashBytes([]byte("a")), "internal"); err != nil {
		t.Fatalf("UpsertSpecForRepo repo-a: %v", err)
	}
	if _, _, err := pg.UpsertSpecForRepo(ctx, "repo-b", "auth", "Auth B", mat.ID, HashBytes([]byte("b")), "internal"); err != nil {
		t.Fatalf("UpsertSpecForRepo repo-b: %v", err)
	}
	if _, _, err := pg.UpsertSpecForRepo(ctx, "", "legacy", "Legacy", mat.ID, HashBytes([]byte("c")), "internal"); err != nil {
		t.Fatalf("UpsertSpecForRepo legacy: %v", err)
	}

	snap, err := pg.CreateRecoverySnapshot(ctx, "dev-snap", "all", 50, 5*time.Minute, 15*time.Minute)
	if err != nil {
		t.Fatalf("CreateRecoverySnapshot failed (possible 23505 on multirepo specs): %v", err)
	}
	page, err := pg.GetRecoveryPage(ctx, "dev-snap", snap.SnapshotID, snap.LeaseToken, snap.PageToken, 50)
	if err != nil {
		t.Fatalf("GetRecoveryPage: %v", err)
	}
	uris := make(map[string]bool)
	for _, it := range page.Items {
		if it.Kind == "spec" {
			uris[it.URI] = true
		}
	}
	for _, want := range []string{"spec://repo-a/auth", "spec://repo-b/auth", "spec://legacy"} {
		if !uris[want] {
			t.Fatalf("missing expected spec URI %q in recovery page: %+v", want, uris)
		}
	}
}

func TestPGStoreAcceptTaskHandoffUpsertsSessionAndGrantsACL(t *testing.T) {
	pg := openIsolatedPostgresStore(t)
	defer pg.Close()
	ctx := context.Background()

	for _, id := range []string{"handoff-from", "handoff-to"} {
		if err := pg.UpsertActor(ctx, Actor{ID: id, Name: id, Role: contracts.RoleMember, TokenHash: HashToken("tok-" + id), Active: true}); err != nil {
			t.Fatalf("UpsertActor %s: %v", id, err)
		}
	}
	task, err := pg.CreateTask(ctx, CreateTaskInput{
		Title:           "Handoff ACL Task",
		TicketKey:       "HND-ACL1",
		AssigneeActorID: "handoff-from",
		CreatedBy:       "handoff-from",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if _, _, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "handoff-from",
		AuthorKind:    TaskMessageAuthorHuman,
		Kind:          TaskMessageKindStatusNote,
		Audience:      AudienceRestricted,
		BodyMarkdown:  "Restricted handoff note",
	}, nil); err != nil {
		t.Fatalf("PostTaskMessage restricted: %v", err)
	}

	const wk = "repo/handoff-fk-test"
	if _, err := pg.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: wk,
		TaskID:      task.ID,
		ActorID:     "handoff-from",
		AgentKind:   "codex",
		SessionID:   "sess-from-1",
		Phase:       contracts.PhaseImplement,
		State:       AgentLeaseStateWorking,
	}, 5*time.Minute, false, false); err != nil {
		t.Fatalf("AcquireOrHeartbeatAgentLease: %v", err)
	}

	h, _, err := pg.CreateTaskHandoff(ctx, TaskHandoff{
		TaskID:        task.ID,
		FromActorID:   "handoff-from",
		ToActorID:     "handoff-to",
		WorktreeKey:   wk,
		TransferLease: true,
		Summary:       "Transfer lease with brand-new session",
	})
	if err != nil {
		t.Fatalf("CreateTaskHandoff: %v", err)
	}

	// Cross-actor session hijack must return ErrConflict and roll back.
	if _, err := pg.AcceptTaskHandoff(ctx, AcceptTaskHandoffInput{
		HandoffID:     h.ID,
		ActingActorID: "handoff-to",
		AgentKind:     "agy",
		SessionID:     "sess-from-1",
		LeaseTTL:      5 * time.Minute,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for foreign session takeover, got %v", err)
	}

	// Brand-new session must succeed without FK 23503 and subscribe handoff-to for ACL.
	res, err := pg.AcceptTaskHandoff(ctx, AcceptTaskHandoffInput{
		HandoffID:     h.ID,
		ActingActorID: "handoff-to",
		AgentKind:     "agy",
		SessionID:     "sess-to-brand-new",
		LeaseTTL:      5 * time.Minute,
	})
	if err != nil {
		t.Fatalf("AcceptTaskHandoff with brand-new session failed: %v", err)
	}
	if !res.LeaseTransferred {
		t.Fatalf("expected LeaseTransferred=true, got %+v", res)
	}

	subs, err := pg.ListTaskSubscriptions(ctx, task.ID)
	if err != nil {
		t.Fatalf("ListTaskSubscriptions: %v", err)
	}
	foundSub := false
	for _, sub := range subs {
		if sub.ActorID == "handoff-to" {
			foundSub = true
			break
		}
	}
	if !foundSub {
		t.Fatalf("expected handoff-to in task_subscriptions, got %+v", subs)
	}

	msgs, err := pg.ListTaskMessages(ctx, TaskMessageFilter{
		TaskID:        task.ID,
		EnforceACL:    true,
		ViewerActorID: "handoff-to",
		Limit:         10,
	})
	if err != nil || len(msgs) != 1 {
		t.Fatalf("expected handoff-to to read restricted task message via ACL, got len=%d err=%v", len(msgs), err)
	}
}

func TestPGStoreInsertAuditV1BatchRejectsActorSpoofing(t *testing.T) {
	pg := openIsolatedPostgresStore(t)
	defer pg.Close()
	ctx := context.Background()

	if err := pg.UpsertActor(ctx, Actor{ID: "audit-dev", Name: "Audit Dev", Role: contracts.RoleMember, TokenHash: HashToken("tok-audit"), Active: true}); err != nil {
		t.Fatal(err)
	}
	prodID := uuid.NewString()
	if err := pg.ProvisionAuditProducer(ctx, prodID, "audit-dev", true); err != nil {
		t.Fatal(err)
	}

	validEv := contracts.AuditEvent{
		OccurredAt: time.Now().UTC().Truncate(time.Second),
		ActorID:    "audit-dev", AgentKind: "agy", SessionID: "s1", Phase: contracts.PhaseImplement,
		HookEvent: "pre_tool", Decision: "allow", DurationMS: 1,
	}
	spoofedEv := validEv
	spoofedEv.ActorID = "other-admin"
	_, h1, _ := contracts.CanonicalAuditPayloadBytes(validEv)
	_, h2, _ := contracts.CanonicalAuditPayloadBytes(spoofedEv)

	_, err := pg.InsertAuditV1Batch(ctx, prodID, "audit-dev", []AuditV1EventItem{
		{EventID: uuid.NewString(), PayloadHash: h1, Event: validEv},
		{EventID: uuid.NewString(), PayloadHash: h2, Event: spoofedEv},
	})
	if !errors.Is(err, ErrProducerForbidden) {
		t.Fatalf("expected ErrProducerForbidden on spoofed ev.ActorID, got %v", err)
	}

	stored, err := pg.ListAuditEvents(ctx, AuditFilter{SessionID: "s1", Limit: 10})
	if err != nil {
		t.Fatalf("ListAuditEvents: %v", err)
	}
	if len(stored) != 0 {
		t.Fatalf("expected atomic rollback of full batch on spoofed actor, got %d rows", len(stored))
	}
}

func TestPGStoreSingleConnPoolNoSelfDeadlock(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SDD_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("SDD_TEST_POSTGRES_DSN not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Create an isolated schema first using the standard harness helper.
	adminCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	adminPool, err := pgxpool.NewWithConfig(ctx, adminCfg)
	if err != nil {
		t.Fatalf("NewWithConfig admin: %v", err)
	}
	defer adminPool.Close()

	pgExtInitMu.Lock()
	_, extErr := adminPool.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS pg_trgm")
	pgExtInitMu.Unlock()
	if extErr != nil {
		t.Fatalf("CREATE EXTENSION pg_trgm: %v", extErr)
	}
	schemaName := makeIsolatedSchemaName(t.Name())
	ident := pgx.Identifier{schemaName}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+ident); err != nil {
		t.Fatalf("CREATE SCHEMA: %v", err)
	}
	defer func() {
		dropCtx, dropCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer dropCancel()
		_, _ = adminPool.Exec(dropCtx, "DROP SCHEMA IF EXISTS "+ident+" CASCADE")
	}()

	// Open a strict MaxConns=1 pool against that schema.
	oneCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("ParseConfig single: %v", err)
	}
	oneCfg.MaxConns = 1
	oneCfg.MinConns = 1
	if oneCfg.ConnConfig.RuntimeParams == nil {
		oneCfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	oneCfg.ConnConfig.RuntimeParams["search_path"] = schemaName + ",public"

	onePool, err := pgxpool.NewWithConfig(ctx, oneCfg)
	if err != nil {
		t.Fatalf("NewWithConfig single: %v", err)
	}
	defer onePool.Close()

	if err := RunMigrations(ctx, onePool); err != nil {
		t.Fatalf("RunMigrations on MaxConns=1: %v", err)
	}
	pg := NewPGStore(onePool)
	defer pg.Close()

	for _, id := range []string{"u1", "u2"} {
		if err := pg.UpsertActor(ctx, Actor{ID: id, Name: id, Role: contracts.RoleMember, TokenHash: HashToken("tok-" + id), Active: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := pg.UpsertSource(ctx, Source{ID: "src-one", Name: "one", Kind: "git", Enabled: true}); err != nil {
		t.Fatal(err)
	}

	// 1. UpsertMaterial on MaxConns=1 (would deadlock if writeMaterial called s.pool.Exec inside tx).
	opCtx, opCancel := context.WithTimeout(ctx, 3*time.Second)
	if _, _, err := pg.UpsertMaterial(opCtx, UpsertMaterialInput{
		SourceID: "src-one", ExternalKey: "k-upsert", Zone: contracts.ZoneConfirmed,
		VikingURI: "viking://resources/git/one/u.md", Title: "U", BodyText: "# U\n",
	}); err != nil {
		opCancel()
		t.Fatalf("UpsertMaterial on MaxConns=1 failed/deadlocked: %v", err)
	}
	opCancel()

	// 2. CommitSourceVersion deduplication on MaxConns=1.
	ingestIn := AtomicIngestInput{
		TransitionKey: "dedup-single-conn-key",
		Material: UpsertMaterialInput{
			SourceID: "src-one", ExternalKey: "k-commit", Zone: contracts.ZoneConfirmed,
			VikingURI: "viking://resources/git/one/c.md", Title: "C", BodyText: "# C\n",
		},
		SpecRepoName: "one",
		SpecSlug:     "cap-one",
		SpecTitle:    "Cap One",
	}
	opCtx, opCancel = context.WithTimeout(ctx, 3*time.Second)
	if _, err := pg.CommitSourceVersion(opCtx, ingestIn); err != nil {
		opCancel()
		t.Fatalf("CommitSourceVersion first call: %v", err)
	}
	opCancel()

	opCtx, opCancel = context.WithTimeout(ctx, 3*time.Second)
	dedupRes, err := pg.CommitSourceVersion(opCtx, ingestIn)
	opCancel()
	if err != nil || !dedupRes.Deduplicated || dedupRes.Material == nil || dedupRes.Spec == nil {
		t.Fatalf("CommitSourceVersion dedup on MaxConns=1 failed/deadlocked: res=%+v err=%v", dedupRes, err)
	}

	// 3. AcquireOrHeartbeatAgentLease conflict path on MaxConns=1.
	if _, err := pg.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: "one/wt", ActorID: "u1", AgentKind: "agy", SessionID: "s-u1",
		Phase: contracts.PhaseImplement, State: AgentLeaseStateWorking,
	}, 5*time.Minute, false, false); err != nil {
		t.Fatalf("AcquireOrHeartbeatAgentLease u1: %v", err)
	}
	opCtx, opCancel = context.WithTimeout(ctx, 3*time.Second)
	_, err = pg.AcquireOrHeartbeatAgentLease(opCtx, AgentLease{
		WorktreeKey: "one/wt", ActorID: "u2", AgentKind: "agy", SessionID: "s-u2",
		Phase: contracts.PhaseImplement, State: AgentLeaseStateWorking,
	}, 5*time.Minute, false, false)
	opCancel()
	if !errors.Is(err, ErrLeaseConflict) {
		t.Fatalf("AcquireOrHeartbeatAgentLease conflict on MaxConns=1: expected ErrLeaseConflict, got %v", err)
	}

	// 4. ReleaseAgentLease forbidden path on MaxConns=1.
	opCtx, opCancel = context.WithTimeout(ctx, 3*time.Second)
	_, err = pg.ReleaseAgentLease(opCtx, "one/wt", "u2", false)
	opCancel()
	if !errors.Is(err, ErrLeaseForbidden) {
		t.Fatalf("ReleaseAgentLease forbidden on MaxConns=1: expected ErrLeaseForbidden, got %v", err)
	}
}

func TestPGStoreConcurrentRunMigrationsNoRace(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SDD_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("SDD_TEST_POSTGRES_DSN not set")
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, label := range []string{"conc_a", "conc_b"} {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			pg, _, cleanup, err := openIsolatedPostgresStoreFromDSN(ctx, dsn, name)
			if err != nil {
				errs <- err
				return
			}
			pg.Close()
			cleanup()
		}(label)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent RunMigrations failed: %v", err)
	}
}
