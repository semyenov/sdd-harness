package store

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestAgentSessionsLifecycleAndLeaseSync(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	if err := st.UpsertActor(ctx, Actor{
		ID:        "alice",
		Name:      "Alice",
		Role:      contracts.RoleMember,
		TokenHash: HashToken("alice-sess-tok"),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}

	// Несуществующий актор -> ErrNotFound; некорректный статус -> ErrAgentSessionInput.
	if _, err := st.UpsertAgentSession(ctx, AgentSession{ID: "sess-ghost", ActorID: "ghost"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unknown actor, got %v", err)
	}
	if _, err := st.UpsertAgentSession(ctx, AgentSession{ID: "sess-bad", ActorID: "alice", Status: "broken"}); !errors.Is(err, ErrAgentSessionInput) {
		t.Fatalf("expected ErrAgentSessionInput for invalid status, got %v", err)
	}

	// Захват lease автоматически создает активную запись agent_sessions.
	_, err := st.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: "sdd-harness/feat/demo",
		RepoName:    "sdd-harness",
		Branch:      "feat/demo",
		ActorID:     "alice",
		AgentKind:   "agy",
		SessionID:   "sess-1",
		Phase:       contracts.PhaseImplement,
		State:       AgentLeaseStateWorking,
	}, 2*time.Minute, false, false)
	if err != nil {
		t.Fatalf("AcquireOrHeartbeatAgentLease: %v", err)
	}

	sess, err := st.GetAgentSession(ctx, "sess-1")
	if err != nil {
		t.Fatalf("GetAgentSession: %v", err)
	}
	if sess.Status != AgentSessionStatusActive || sess.ActorID != "alice" || sess.WorktreeKey != "sdd-harness/feat/demo" || sess.EndedAt != nil {
		t.Fatalf("unexpected active session: %+v", sess)
	}

	activeList, err := st.ListAgentSessions(ctx, AgentSessionFilter{ActorID: "alice", ActiveOnly: true})
	if err != nil || len(activeList) != 1 {
		t.Fatalf("ListAgentSessions active: len=%d err=%v", len(activeList), err)
	}

	// Освобождение lease переводит agent_sessions в idle.
	if _, err := st.ReleaseAgentLease(ctx, "sdd-harness/feat/demo", "alice", false); err != nil {
		t.Fatalf("ReleaseAgentLease: %v", err)
	}
	sessIdle, err := st.GetAgentSession(ctx, "sess-1")
	if err != nil || sessIdle.Status != AgentSessionStatusIdle || sessIdle.EndedAt != nil {
		t.Fatalf("expected idle session after release, got %+v err=%v", sessIdle, err)
	}

	// Явное завершение сессии переводит ее в ended и заполняет ended_at.
	sessEnded, err := st.EndAgentSession(ctx, "sess-1")
	if err != nil || sessEnded.Status != AgentSessionStatusEnded || sessEnded.EndedAt == nil {
		t.Fatalf("expected ended session with ended_at, got %+v err=%v", sessEnded, err)
	}

	activeAfterEnd, err := st.ListAgentSessions(ctx, AgentSessionFilter{ActorID: "alice", ActiveOnly: true})
	if err != nil || len(activeAfterEnd) != 0 {
		t.Fatalf("expected 0 active sessions after EndAgentSession, got %d err=%v", len(activeAfterEnd), err)
	}

	// Защита от перехвата чужого session_id другим актором.
	if err := st.UpsertActor(ctx, Actor{
		ID:        "bob",
		Name:      "Bob",
		Role:      contracts.RoleMember,
		TokenHash: HashToken("bob-sess-tok"),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertAgentSession(ctx, AgentSession{ID: "sess-1", ActorID: "bob"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict when bob hijacks alice's session_id, got %v", err)
	}
}

func TestPGStoreAgentSessionsAndFKIntegrity(t *testing.T) {
	dsn := os.Getenv("SDD_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SDD_TEST_POSTGRES_DSN not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer pool.Close()

	if err := RunMigrations(ctx, pool); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}

	pg := NewPGStore(pool)
	suffix := uuid.NewString()[:8]
	actorID := "pg-w2-" + suffix
	sessID := "sess-w2-" + suffix
	wtKey := "sdd-harness/feat/w2-" + suffix
	if err := pg.UpsertActor(ctx, Actor{
		ID:        actorID,
		Name:      "PG W2",
		Role:      contracts.RoleMember,
		TokenHash: HashToken("tok-w2-" + suffix),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM agent_leases WHERE worktree_key = $1`, wtKey)
		_, _ = pool.Exec(ctx, `DELETE FROM agent_sessions WHERE id = $1`, sessID)
		_, _ = pool.Exec(ctx, `DELETE FROM actors WHERE id = $1`, actorID)
	}()

	// 1. Захват lease -> active, release -> idle, EndAgentSession -> ended.
	if _, err := pg.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: wtKey,
		RepoName:    "sdd-harness",
		Branch:      "feat/w2-" + suffix,
		ActorID:     actorID,
		AgentKind:   "agy",
		SessionID:   sessID,
		Phase:       contracts.PhaseImplement,
		State:       AgentLeaseStateWorking,
	}, 2*time.Minute, false, false); err != nil {
		t.Fatalf("AcquireOrHeartbeatAgentLease: %v", err)
	}
	sess, err := pg.GetAgentSession(ctx, sessID)
	if err != nil || sess.Status != AgentSessionStatusActive {
		t.Fatalf("expected active PG session, got %+v err=%v", sess, err)
	}
	if _, err := pg.ReleaseAgentLease(ctx, wtKey, actorID, false); err != nil {
		t.Fatalf("ReleaseAgentLease: %v", err)
	}
	sess, err = pg.GetAgentSession(ctx, sessID)
	if err != nil || sess.Status != AgentSessionStatusIdle {
		t.Fatalf("expected idle PG session, got %+v err=%v", sess, err)
	}
	sess, err = pg.EndAgentSession(ctx, sessID)
	if err != nil || sess.Status != AgentSessionStatusEnded || sess.EndedAt == nil {
		t.Fatalf("expected ended PG session, got %+v err=%v", sess, err)
	}

	// 2. action_pages.recipient_actor_id: "" хранится как NULL, ghost-actor отклоняется FK (23503).
	page, created, err := pg.CreateActionPage(ctx, ActionPage{
		Kind:             ActionPageKindQuestion,
		CreatedBy:        actorID,
		RecipientActorID: "",
		Audience:         AudienceTeam,
		Title:            "Nullable recipient check",
		BodyMarkdown:     "Body",
		Mode:             ActionPageModeSingle,
		Options:          []ActionPageOption{{ID: "A", Label: "OK"}},
	})
	if err != nil || !created || page.RecipientActorID != "" {
		t.Fatalf("CreateActionPage empty recipient: page=%+v created=%v err=%v", page, created, err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM action_pages WHERE id = $1::uuid`, page.ID)
	}()

	var rawRecip *string
	if err := pool.QueryRow(ctx, `SELECT recipient_actor_id FROM action_pages WHERE id = $1::uuid`, page.ID).Scan(&rawRecip); err != nil {
		t.Fatal(err)
	}
	if rawRecip != nil {
		t.Fatalf("expected recipient_actor_id IS NULL in DB, got %q", *rawRecip)
	}

	_, err = pool.Exec(ctx, `
		INSERT INTO action_pages (id, created_by, recipient_actor_id, title, body_markdown, mode, options_json, content_sha256)
		VALUES ($1::uuid, $2, 'ghost-actor', 'Bad FK', 'Body', 'confirm', '[]'::jsonb, 'sha')
	`, uuid.NewString(), actorID)
	if !isForeignKeyViolation(err) {
		t.Fatalf("expected SQLSTATE 23503 for ghost recipient_actor_id, got %v", err)
	}

	// 3. materials.current_version_id и publication_intents.blob_sha256 защищены FK (23503).
	matID := "mat-w2-" + suffix
	uri := "viking://resources/team/" + matID + ".md"
	_, err = pool.Exec(ctx, `
		INSERT INTO materials (id, source_id, external_key, zone, exposure, viking_uri, revision)
		VALUES ($1, NULL, $2, 'team', 'active', $3, 1)
	`, matID, "w2:"+suffix, uri)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM materials WHERE id = $1`, matID)
	}()

	_, err = pool.Exec(ctx, `UPDATE materials SET current_version_id = 'missing-ver' WHERE id = $1`, matID)
	if !isForeignKeyViolation(err) {
		t.Fatalf("expected SQLSTATE 23503 for missing current_version_id, got %v", err)
	}

	_, err = pool.Exec(ctx, `
		INSERT INTO uri_ownership (viking_uri, source_id, external_key, material_id, desired_generation)
		VALUES ($1, 'local', $2, $3, 1)
	`, uri, "w2:"+suffix, matID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO publication_intents (id, transition_key, viking_uri, material_id, material_version_id, blob_sha256, generation, status)
		VALUES ($1, $2, $3, $4, NULL, 'nonexistent-blob-sha', 1, 'pending')
	`, "intent-w2-"+suffix, "tkey-w2-"+suffix, uri, matID)
	if !isForeignKeyViolation(err) {
		t.Fatalf("expected SQLSTATE 23503 for missing publication_intents.blob_sha256, got %v", err)
	}
}
