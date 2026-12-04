package workspacebridge

import (
	"context"
	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
	"net/http/httptest"
	"testing"
)

type testPublisher struct{}

func (testPublisher) Health(context.Context) error { return nil }
func (testPublisher) PutResource(context.Context, string, string, string, map[string]any) error {
	return nil
}

func TestTeamCycleAcrossCheckouts(t *testing.T) {
	repo := repository(t)
	_, err := ctxclient.ScaffoldOpenSpecChange(repo, "origin", "auth", "Auth", "Enable SSO")
	if err != nil {
		t.Fatal(err)
	}
	db := store.NewMemoryStore()
	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []contracts.Role{contracts.RoleMember, contracts.RoleAdmin} {
		actor := store.Actor{ID: string(role), Name: string(role), Role: role, TokenHash: store.HashToken(string(role)), Active: true}
		if err = db.UpsertActor(t.Context(), actor); err != nil {
			t.Fatal(err)
		}
	}
	router, _ := api.NewRouter(api.Dependencies{Repo: db, Scanner: scanner, OV: testPublisher{}})
	remote := httptest.NewServer(router)
	defer remote.Close()
	peerFor := func(path, token string) (*testPeer, string) {
		p := connectTest(t, newServer(t, Config{RepoDir: path, ControlPlaneURL: remote.URL, Token: token, ManagedRepos: []ctxclient.ManagedRepo{{Path: path, Role: ctxclient.RepoRoleArchitecture}}}), 1)
		list := resultAs[struct{ Tasks []ctxclient.WorkspaceTaskItem }](t, p.call("tasks.list", nil))
		for _, task := range list.Tasks {
			if task.ChangeName == "origin" {
				return p, task.ID
			}
		}
		t.Fatal("origin missing")
		return nil, ""
	}
	dev, task := peerFor(repo, "member")
	source, _, err := db.UpsertMaterial(t.Context(), store.UpsertMaterialInput{Title: "Guide", ExternalKey: "auth", Zone: contracts.ZoneConfirmed, BodyText: "Source version one"})
	if err != nil {
		t.Fatal(err)
	}
	resultAs[any](t, dev.call("task.pin", map[string]any{"task_id": task, "material_id": source.ID, "sha256": source.BlobSHA256}))
	git(t, repo, "add", "openspec")
	git(t, repo, "commit", "-m", "Share origin identity")
	clone := t.TempDir()
	git(t, clone, "clone", repo, ".")
	reviewer, second := peerFor(clone, "admin")
	type snapshot struct {
		Items   []store.PinnedMaterial
		Offline bool
	}
	pins := resultAs[snapshot](t, reviewer.call("task.pins", map[string]any{"task_id": second}))
	if len(pins.Items) != 1 || pins.Items[0].Body != source.BodyText {
		t.Fatalf("wrong cross-checkout pins: %v", pins)
	}
	proposal := resultAs[store.ProposalRecord](t, dev.call("team.propose", map[string]any{"task_id": task, "kind": "decision", "title": "SSO", "text": "Reuse this decision"}))
	linked := resultAs[[]store.ProposalRecord](t, reviewer.call("task.proposals", map[string]any{"task_id": second}))
	if len(linked) != 1 || linked[0].ID != proposal.ID {
		t.Fatal("proposal belongs to wrong task")
	}
	args := map[string]any{"proposal_id": proposal.ID, "sha256": proposal.BlobSHA256}
	if dev.call("team.approve", args).Error == nil {
		t.Fatal("member approval allowed")
	}
	approved := resultAs[store.ProposalRecord](t, reviewer.call("team.approve", args))
	hits := resultAs[[]store.SearchHit](t, dev.call("team.search", map[string]any{"query": "SSO"}))
	if len(hits) != 1 || hits[0].MaterialID != approved.PublishedMaterialID {
		t.Fatal("decision unavailable")
	}
	_, err = ctxclient.ScaffoldOpenSpecChange(repo, "followup", "second", "Use published decision", "Use SSO")
	if err != nil {
		t.Fatal(err)
	}
	available := resultAs[struct{ Tasks []ctxclient.WorkspaceTaskItem }](t, dev.call("tasks.list", nil))
	followup := ""
	for _, item := range available.Tasks {
		if item.ChangeName == "followup" {
			followup = item.ID
		}
	}
	if followup == "" {
		t.Fatal("missing second task")
	}
	resultAs[any](t, dev.call("task.pin", map[string]any{"task_id": followup, "material_id": hits[0].MaterialID, "sha256": hits[0].BlobSHA256}))
	reused := resultAs[snapshot](t, dev.call("task.pins", map[string]any{"task_id": followup}))
	if len(reused.Items) != 1 || reused.Items[0].Body != proposal.BodyText {
		t.Fatal("published decision did not reach second task")
	}
	remote.Close()
	cached := resultAs[snapshot](t, reviewer.call("task.pins", map[string]any{"task_id": second}))
	if !cached.Offline || len(cached.Items) != 1 || cached.Items[0].SHA != source.BlobSHA256 {
		t.Fatal("offline snapshot unavailable")
	}
}
