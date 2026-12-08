package store

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestMultiRepoSpecIsolation(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	// Same slug across legacy (""), riskint/ri-schemas, and riskint/ri-platform.
	sLegacy, changed, err := st.UpsertSpec(ctx, "auth-contract", "Legacy Auth", "", "sha-legacy")
	if err != nil || !changed {
		t.Fatalf("UpsertSpec legacy: err=%v changed=%v", err, changed)
	}
	sSchemas, changed, err := st.UpsertSpecForRepo(ctx, "riskint/ri-schemas", "auth-contract", "Schemas Auth", "", "sha-schemas", "contract")
	if err != nil || !changed {
		t.Fatalf("UpsertSpecForRepo schemas: err=%v changed=%v", err, changed)
	}
	sPlatform, changed, err := st.UpsertSpecForRepo(ctx, "riskint/ri-platform", "auth-contract", "Platform Auth", "", "sha-platform", "internal")
	if err != nil || !changed {
		t.Fatalf("UpsertSpecForRepo platform: err=%v changed=%v", err, changed)
	}

	// Approve only riskint/ri-schemas.
	approved, err := st.ApproveSpecForRepo(ctx, "riskint/ri-schemas", "auth-contract", "sha-schemas", sSchemas.Revision, "alice")
	if err != nil {
		t.Fatalf("ApproveSpecForRepo: %v", err)
	}
	if approved.Status != contracts.SpecApproved || approved.ApprovedSHA256 != "sha-schemas" {
		t.Fatalf("unexpected approved spec: %+v", approved)
	}

	// Verify legacy ("") and riskint/ri-platform remain draft and untouched.
	gotLegacy, err := st.GetSpecBySlug(ctx, "auth-contract")
	if err != nil {
		t.Fatalf("GetSpecBySlug: %v", err)
	}
	if gotLegacy.Status != contracts.SpecDraft || gotLegacy.CurrentSHA256 != sLegacy.CurrentSHA256 {
		t.Fatalf("legacy spec must remain draft: %+v", gotLegacy)
	}
	gotPlatform, err := st.GetSpecByRepoSlug(ctx, "riskint/ri-platform", "auth-contract")
	if err != nil {
		t.Fatalf("GetSpecByRepoSlug platform: %v", err)
	}
	if gotPlatform.Status != contracts.SpecDraft || gotPlatform.CurrentSHA256 != sPlatform.CurrentSHA256 {
		t.Fatalf("platform spec must remain draft: %+v", gotPlatform)
	}

	// Legacy ListSpecs must strictly return repo_name = "".
	legacyList, err := st.ListSpecs(ctx)
	if err != nil {
		t.Fatalf("ListSpecs: %v", err)
	}
	if len(legacyList) != 1 || legacyList[0].RepoName != "" {
		t.Fatalf("ListSpecs must only return repo_name='', got %+v", legacyList)
	}
}

func TestRepositoryRegistryAndContractDrift(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	// Register provider + two consumers.
	_, err := st.UpsertRepository(ctx, RepositoryRecord{
		RepoID:             "riskint/ri-schemas",
		DisplayName:        "RI Schemas",
		DefaultBranch:      "develop",
		Kind:               "schemas",
		Stack:              "jvm",
		RemoteURLs:         []string{"git@git.example.local:riskint/ri-schemas.git", "https://git.example.local/riskint/ri-schemas.git"},
		ArchitectureJSON:   json.RawMessage(`{"schema_version":"v1","repo_id":"riskint/ri-schemas"}`),
		ArchitectureSHA256: "arch-sha-1",
	})
	if err != nil {
		t.Fatalf("UpsertRepository schemas: %v", err)
	}
	_, err = st.UpsertRepository(ctx, RepositoryRecord{
		RepoID:        "riskint/ri-adapter-bki-formats",
		DefaultBranch: "develop",
		Kind:          "service",
		Stack:         "jvm",
	})
	if err != nil {
		t.Fatalf("UpsertRepository adapter: %v", err)
	}
	_, err = st.UpsertRepository(ctx, RepositoryRecord{
		RepoID:        "riskint/ri-platform",
		DefaultBranch: "develop",
		Kind:          "service",
		Stack:         "jvm",
	})
	if err != nil {
		t.Fatalf("UpsertRepository platform: %v", err)
	}

	// ResolveRepositoryByRemote across SSH and HTTPS aliases.
	for _, remote := range []string{
		"git@git.example.local:riskint/ri-schemas.git",
		"https://git.example.local/RiskInt/RI-Schemas/",
		"ssh://git@git.example.local:7999/riskint/ri-schemas.git",
	} {
		rec, err := st.ResolveRepositoryByRemote(ctx, remote)
		if err != nil {
			t.Fatalf("ResolveRepositoryByRemote(%q): %v", remote, err)
		}
		if rec.RepoID != "riskint/ri-schemas" {
			t.Fatalf("ResolveRepositoryByRemote(%q) = %q, want riskint/ri-schemas", remote, rec.RepoID)
		}
	}

	// Pin dependencies: adapter has old SHA, platform has new SHA.
	if err := st.ReplaceRepoDependencies(ctx, "riskint/ri-adapter-bki-formats", []RepoDependency{
		{ProviderRepoID: "riskint/ri-schemas", ContractSlug: "bki-event", PinnedSHA256: "sha-v1"},
	}); err != nil {
		t.Fatalf("ReplaceRepoDependencies adapter: %v", err)
	}
	if err := st.ReplaceRepoDependencies(ctx, "riskint/ri-platform", []RepoDependency{
		{ProviderRepoID: "riskint/ri-schemas", ContractSlug: "bki-event", PinnedSHA256: "sha-v2"},
	}); err != nil {
		t.Fatalf("ReplaceRepoDependencies platform: %v", err)
	}

	affected, err := st.MarkContractDrift(ctx, "riskint/ri-schemas", "bki-event", "sha-v2")
	if err != nil {
		t.Fatalf("MarkContractDrift: %v", err)
	}
	if len(affected) != 2 {
		t.Fatalf("expected 2 affected dependencies, got %d", len(affected))
	}
	byConsumer := map[string]bool{}
	for _, d := range affected {
		byConsumer[d.ConsumerRepoID] = d.Drifted
	}
	if !byConsumer["riskint/ri-adapter-bki-formats"] {
		t.Fatalf("expected stale consumer adapter to be drifted=true")
	}
	if byConsumer["riskint/ri-platform"] {
		t.Fatalf("expected up-to-date consumer platform to remain drifted=false")
	}

	// Task repositories M:N.
	if err := st.UpsertActor(ctx, Actor{ID: "alice", Name: "Alice", Role: contracts.RoleMember, Active: true}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}
	task, err := st.CreateTask(ctx, CreateTaskInput{
		Title:     "Upgrade BKI schema",
		CreatedBy: "alice",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := st.SetTaskRepositories(ctx, task.ID, []TaskRepositoryLink{
		{RepoID: "riskint/ri-schemas", Role: "provider"},
		{RepoID: "riskint/ri-adapter-bki-formats", Role: "consumer"},
	}); err != nil {
		t.Fatalf("SetTaskRepositories: %v", err)
	}
	links, err := st.ListTaskRepositories(ctx, task.ID)
	if err != nil {
		t.Fatalf("ListTaskRepositories: %v", err)
	}
	if len(links) != 2 {
		t.Fatalf("expected 2 task repo links, got %d", len(links))
	}
}
