package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestDoneTaskHidesLiveAgentAndStalePublishingLabel(t *testing.T) {
	ctx := context.Background()
	ts, mem, adminToken := newSimplifyWebUITestServer(t)
	cookie, _ := actorLoginCookieSession(t, ts, adminToken)
	cookies := []*http.Cookie{cookie}

	// 1. Завершенная задача не должна показывать live-бейдж агента в /tasks.
	task, err := mem.CreateTask(ctx, store.CreateTaskInput{
		Title:     "Finished feature task",
		Status:    contracts.TaskStatusDone,
		Phase:     contracts.PhaseReview,
		CreatedBy: "admin-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mem.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:     "sdd-harness/feat/finished-feature",
		TaskID:          task.ID,
		RepoName:        "sdd-harness",
		Branch:          "feat/finished-feature",
		ActorID:         "admin-1",
		AgentKind:       "agy",
		SessionID:       "sess-done-ui",
		Phase:           contracts.PhaseReview,
		State:           store.AgentLeaseStateWaitingHuman,
		ActivitySummary: "waiting on checkpoint review",
		TaskProgress:    "2/2",
	}, 2*time.Minute, false, false); err != nil {
		t.Fatal(err)
	}

	code, _, body := editorialGetHTML(t, ts, "/tasks", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /tasks status=%d", code)
	}
	if !strings.Contains(body, "Finished feature task") {
		t.Fatalf("GET /tasks missing task title")
	}
	if strings.Contains(body, "waiting on checkpoint review") {
		t.Fatalf("GET /tasks must not show live agent activity on done task")
	}

	// 2. Статус proposalStatusLabelAt для зависшего (>5 мин) publishing -> "Публикация прервана".
	now := time.Now().UTC()
	if got := proposalStatusLabelAt(contracts.ProposalPublishing, now.Add(-1*time.Minute), now); got != "Публикуется" {
		t.Fatalf("fresh publishing label = %q, want Публикуется", got)
	}
	if got := proposalStatusLabelAt(contracts.ProposalPublishing, now.Add(-10*time.Minute), now); got != "Публикация прервана" {
		t.Fatalf("stale publishing label = %q, want Публикация прервана", got)
	}
}
