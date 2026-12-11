package api

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestResolveADRC4Ref_StructuredBareAndUnsafe(t *testing.T) {
	archJSON, err := json.Marshal(archManifestDTO{
		Containers: []archContainerDTO{
			{ID: "payments-api", Kind: "service"},
		},
		Components: []archComponentDTO{
			{ID: "api", ContainerID: "payments-api", Specs: []string{"payments-contract"}},
			{ID: "shared", ContainerID: ""},
		},
	})
	if err != nil {
		t.Fatalf("marshal archJSON: %v", err)
	}

	repos := []store.RepositoryRecord{
		{
			RepoID:           "acme/payments",
			ProjectID:        "acme",
			RepoSlug:         "payments",
			ArchitectureJSON: archJSON,
		},
	}
	specs := []store.SpecRecord{
		{
			ID:        "spec-1",
			ProjectID: "acme",
			RepoName:  "acme/payments",
			Slug:      "payments-contract",
		},
	}

	tests := []struct {
		name         string
		raw          string
		wantResolved bool
		wantKind     string
		wantURL      string
	}{
		{
			name:         "structured repo",
			raw:          "repo:acme/payments",
			wantResolved: true,
			wantKind:     "repo",
			wantURL:      "/acme/payments/architecture",
		},
		{
			name:         "structured c2",
			raw:          "c2:acme/payments:payments-api",
			wantResolved: true,
			wantKind:     "c2",
			wantURL:      "/acme/payments/architecture?container=payments-api&view=c3#c3-components",
		},
		{
			name:         "structured c3 with declared container",
			raw:          "c3:acme/payments:api",
			wantResolved: true,
			wantKind:     "c3",
			wantURL:      "/acme/payments/architecture?container=payments-api&view=c3#c3-components",
		},
		{
			name:         "structured c3 without container",
			raw:          "c3:acme/payments:shared",
			wantResolved: true,
			wantKind:     "c3",
			wantURL:      "/acme/payments/architecture?view=c3#c3-components",
		},
		{
			name:         "structured spec",
			raw:          "spec:acme/payments:payments-contract",
			wantResolved: true,
			wantKind:     "spec",
			wantURL:      "/acme/payments/specs/payments-contract",
		},
		{
			name:         "bare c2 container",
			raw:          "payments-api",
			wantResolved: true,
			wantKind:     "c2",
			wantURL:      "/acme/payments/architecture?container=payments-api&view=c3#c3-components",
		},
		{
			name:         "bare c3 component",
			raw:          "api",
			wantResolved: true,
			wantKind:     "c3",
			wantURL:      "/acme/payments/architecture?container=payments-api&view=c3#c3-components",
		},
		{
			name:         "bare spec slug",
			raw:          "payments-contract",
			wantResolved: true,
			wantKind:     "spec",
			wantURL:      "/acme/payments/specs/payments-contract",
		},
		{
			name:         "bare repo slug",
			raw:          "payments",
			wantResolved: true,
			wantKind:     "repo",
			wantURL:      "/acme/payments/architecture",
		},
		{
			name:         "unknown bare ref stays unlinked",
			raw:          "unknown-widget",
			wantResolved: false,
			wantKind:     "unknown",
			wantURL:      "",
		},
		{
			name:         "unsafe path traversal rejected",
			raw:          "spec:acme/payments:../../etc",
			wantResolved: false,
			wantKind:     "unknown",
			wantURL:      "",
		},
		{
			name:         "unsafe javascript scheme rejected",
			raw:          "javascript:alert(1)",
			wantResolved: false,
			wantKind:     "unknown",
			wantURL:      "",
		},
		{
			name:         "unsafe external host rejected",
			raw:          "https://evil.example/x",
			wantResolved: false,
			wantKind:     "unknown",
			wantURL:      "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveADRC4Ref(tc.raw, "acme/payments", "acme", repos, specs)
			if got.Resolved != tc.wantResolved {
				t.Fatalf("ResolveADRC4Ref(%q).Resolved = %v, want %v (got %+v)", tc.raw, got.Resolved, tc.wantResolved, got)
			}
			if got.Kind != tc.wantKind {
				t.Fatalf("ResolveADRC4Ref(%q).Kind = %q, want %q", tc.raw, got.Kind, tc.wantKind)
			}
			if got.URLPath != tc.wantURL {
				t.Fatalf("ResolveADRC4Ref(%q).URLPath = %q, want %q", tc.raw, got.URLPath, tc.wantURL)
			}
		})
	}
}

func TestResolveADRTicketURL_CaseInsensitiveProjectLookup(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	if err := repo.UpsertActor(ctx, store.Actor{
		ID: "admin", Name: "Admin", Role: contracts.RoleAdmin, Active: true,
	}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:        "acme/payments",
		ProjectID:     "acme",
		RepoSlug:      "payments",
		DefaultBranch: "main",
		Kind:          "service",
		Stack:         "go",
	}); err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}
	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey:    "acme",
		PrimaryRepoID: "acme/payments",
		TicketKey:     "SDD-90",
		Title:         "Ticket target",
		Status:        contracts.TaskStatusInProgress,
		Phase:         contracts.PhaseImplement,
		CreatedBy:     "admin",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := repo.SetTaskRepositories(ctx, task.ID, []store.TaskRepositoryLink{{TaskID: task.ID, RepoID: "acme/payments", Role: "primary"}}); err != nil {
		t.Fatalf("SetTaskRepositories: %v", err)
	}

	got := ResolveADRTicketURL(ctx, repo, "acme", "sdd-90")
	if got != "/acme/tasks/SDD-90" {
		t.Fatalf("ResolveADRTicketURL(sdd-90) = %q, want /acme/tasks/SDD-90", got)
	}
	if missing := ResolveADRTicketURL(ctx, repo, "acme", "SDD-999"); missing != "" {
		t.Fatalf("expected empty URL for unknown ticket, got %q", missing)
	}
	if unsafe := ResolveADRTicketURL(ctx, repo, "acme", "../etc/passwd"); unsafe != "" {
		t.Fatalf("expected empty URL for unsafe ticket, got %q", unsafe)
	}
}

func TestADRMatchesRepo_BareShortNameRespectsProjectIsolation(t *testing.T) {
	betaADR := contracts.ADR{
		ProjectID: "beta",
		RepoName:  "beta/api",
		AffectsC4: []string{"api"},
	}
	if adrMatchesRepo(betaADR, "acme/api") {
		t.Fatalf("beta ADR with bare 'api' must not match acme/api")
	}
	if !adrMatchesRepo(betaADR, "beta/api") {
		t.Fatalf("beta ADR must match beta/api")
	}
}
