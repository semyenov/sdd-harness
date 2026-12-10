package openspec

import (
	"strings"
	"testing"
)

func sampleExportManifest() *ArchitectureManifest {
	return &ArchitectureManifest{
		SchemaVersion: ArchitectureSchemaVersionV1,
		RepoID:        "semyenov/sdd-harness",
		DisplayName:   "CTX",
		Kind:          "platform",
		Stack:         "go",
		C1: C1Context{
			System:          "CTX",
			ExternalActors:  []string{"team-admin", "developer"},
			ExternalSystems: []string{"postgres-17", "openviking"},
		},
		Containers: []C2Container{
			{
				ID:          "ctx-hub",
				Kind:        "service",
				Stack:       "go",
				Description: "HTTP API and SSR UI",
				Exposes: []ContractExpose{
					{Slug: "action-pages", Kind: "contract"},
				},
				DependsOn: []ContractPin{
					{ProviderRepoID: "org/auth-svc", ContractSlug: "oidc-v1"},
				},
			},
			{
				ID:          "ctx",
				Kind:        "cli",
				Stack:       "go",
				Description: "Developer CLI",
			},
		},
		Components: []C3Component{
			{
				ID:             "api",
				Description:    "HTTP handlers",
				Packages:       []string{"internal/api"},
				AllowedImports: []string{"store", "contracts"},
			},
			{
				ID:          "store",
				Description: "PostgreSQL store",
				Packages:    []string{"internal/store"},
			},
			{
				ID:          "contracts",
				Description: "Shared DTOs",
				Packages:    []string{"internal/contracts"},
			},
		},
	}
}

func TestExportArchitectureStructurizr(t *testing.T) {
	m := sampleExportManifest()
	got, err := ExportArchitectureStructurizr(m)
	if err != nil {
		t.Fatalf("ExportArchitectureStructurizr() error = %v", err)
	}
	for _, want := range []string{
		`workspace "CTX" "semyenov/sdd-harness"`,
		"model {",
		`actor_developer = person "developer"`,
		`actor_team_admin = person "team-admin"`,
		`ext_openviking = softwareSystem "openviking"`,
		`ext_postgres_17 = softwareSystem "postgres-17"`,
		`dep_org_auth_svc = softwareSystem "org/auth-svc"`,
		`c2_ctx = container "ctx" "Developer CLI" "cli/go"`,
		`c2_ctx_hub = container "ctx-hub" "HTTP API and SSR UI" "service/go"`,
		`c3_api = component "api" "HTTP handlers" "internal/api"`,
		`c3_api -> c3_contracts "Imports"`,
		`c3_api -> c3_store "Imports"`,
		`c2_ctx_hub -> dep_org_auth_svc "Depends on oidc-v1"`,
		"views {",
		`systemContext sys_ctx "SystemContext"`,
		`container sys_ctx "Containers"`,
		`component c2_components "Components"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Structurizr DSL output missing %q\nfull output:\n%s", want, got)
		}
	}
}

func TestExportArchitectureStructurizrDeterministic(t *testing.T) {
	m1 := sampleExportManifest()
	m2 := sampleExportManifest()
	// Reverse all slices in m2.
	m2.C1.ExternalActors = []string{"developer", "team-admin"}
	m2.C1.ExternalSystems = []string{"openviking", "postgres-17"}
	m2.Containers = []C2Container{m1.Containers[1], m1.Containers[0]}
	m2.Components = []C3Component{m1.Components[2], m1.Components[1], m1.Components[0]}
	m2.Components[2].AllowedImports = []string{"contracts", "store"}

	out1, err := ExportArchitectureStructurizr(m1)
	if err != nil {
		t.Fatalf("out1 error = %v", err)
	}
	out2, err := ExportArchitectureStructurizr(m2)
	if err != nil {
		t.Fatalf("out2 error = %v", err)
	}
	if out1 != out2 {
		t.Fatalf("Structurizr DSL export is not deterministic:\n--- out1 ---\n%s\n--- out2 ---\n%s", out1, out2)
	}
}

func TestExportArchitectureMermaid(t *testing.T) {
	m := sampleExportManifest()
	m.Containers[0].Description = "HTTP \"API\"\nwith quotes"
	got, err := ExportArchitectureMermaid(m)
	if err != nil {
		t.Fatalf("ExportArchitectureMermaid() error = %v", err)
	}
	for _, want := range []string{
		"C4Container",
		"title CTX (semyenov/sdd-harness)",
		`Person(actor_developer, "developer")`,
		`System_Ext(ext_postgres_17, "postgres-17")`,
		`System_Boundary(sys_ctx, "CTX")`,
		`Container(c2_ctx_hub, "ctx-hub", "service/go", "HTTP 'API' with quotes")`,
		`Rel(actor_developer, c2_ctx, "Uses")`,
		`Rel(c2_ctx, ext_postgres_17, "Integrates with")`,
		`Rel(c2_ctx_hub, dep_org_auth_svc, "Depends on oidc-v1")`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Mermaid C4 output missing %q\nfull output:\n%s", want, got)
		}
	}
}

func TestExportArchitectureMermaidDeterministic(t *testing.T) {
	m1 := sampleExportManifest()
	m2 := sampleExportManifest()
	m2.C1.ExternalActors = []string{"developer", "team-admin"}
	m2.C1.ExternalSystems = []string{"openviking", "postgres-17"}
	m2.Containers = []C2Container{m1.Containers[1], m1.Containers[0]}

	out1, err := ExportArchitectureMermaid(m1)
	if err != nil {
		t.Fatalf("out1 error = %v", err)
	}
	out2, err := ExportArchitectureMermaid(m2)
	if err != nil {
		t.Fatalf("out2 error = %v", err)
	}
	if out1 != out2 {
		t.Fatalf("Mermaid C4 export is not deterministic:\n--- out1 ---\n%s\n--- out2 ---\n%s", out1, out2)
	}
}

func TestExportArchitectureErrors(t *testing.T) {
	if _, err := ExportArchitectureStructurizr(nil); err == nil {
		t.Error("expected error for nil manifest in ExportArchitectureStructurizr")
	}
	if _, err := ExportArchitectureMermaid(nil); err == nil {
		t.Error("expected error for nil manifest in ExportArchitectureMermaid")
	}
	if _, err := ExportArchitecture(sampleExportManifest(), "graphviz"); err == nil {
		t.Error("expected error for unsupported export format")
	}
}
