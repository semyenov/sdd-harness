package openspec

import (
	"strings"
	"testing"
)

func TestRenderC4L0SummaryCompactAndDeterministic(t *testing.T) {
	if got := RenderC4L0Summary(nil); got != "" {
		t.Fatalf("expected empty string for nil manifest, got %q", got)
	}

	m := &ArchitectureManifest{
		SchemaVersion: ArchitectureSchemaVersionV1,
		RepoID:        "org/payments-hub",
		DisplayName:   "Payments Hub",
		Kind:          "platform",
		Stack:         "go",
		C1: C1Context{
			System:          "Payments",
			ExternalActors:  []string{"operator", "developer", "developer"},
			ExternalSystems: []string{"postgres-17", "kafka"},
		},
		Containers: []C2Container{
			{
				ID:    "payments-worker",
				Kind:  "service",
				Stack: "go",
			},
			{
				ID:    "payments-api",
				Kind:  "service",
				Stack: "go",
				Exposes: []ContractExpose{
					{Slug: "payments-v1", Kind: "api"},
					{Slug: "ledger-events", Kind: "event"},
				},
			},
		},
	}

	got := RenderC4L0Summary(m)
	for _, want := range []string{
		"C4 L0: Payments (org/payments-hub, platform/go)",
		"Actors: developer, operator",
		"External: kafka, postgres-17",
		"- payments-api (service/go) exposes: ledger-events (event), payments-v1 (api)",
		"- payments-worker (service/go)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("RenderC4L0Summary missing %q\ngot:\n%s", want, got)
		}
	}
	if len(got) > 700 {
		t.Errorf("expected compact L0 summary (<=700 bytes), got %d bytes:\n%s", len(got), got)
	}
	// Verify deterministic container ordering: payments-api before payments-worker.
	if strings.Index(got, "- payments-api") > strings.Index(got, "- payments-worker") {
		t.Errorf("expected sorted container order, got:\n%s", got)
	}
}

func TestRenderC4L1OverviewContractsBoundariesAndDeterminism(t *testing.T) {
	if got := RenderC4L1Overview(nil); got != "" {
		t.Fatalf("expected empty string for nil manifest, got %q", got)
	}

	m1 := &ArchitectureManifest{
		SchemaVersion: ArchitectureSchemaVersionV1,
		RepoID:        "org/billing",
		DisplayName:   "Billing",
		Kind:          "service",
		Stack:         "go",
		Exposes: []ContractExpose{
			{Slug: "billing-contract", Kind: "contract"},
		},
		DependsOn: []ContractPin{
			{ProviderRepoID: "org/users", ContractSlug: "user-profile"},
		},
		Containers: []C2Container{
			{
				ID:    "billing-worker",
				Kind:  "service",
				Stack: "go",
				DependsOn: []ContractPin{
					{ProviderRepoID: "org/ledger", ContractSlug: "ledger-v1"},
				},
			},
			{
				ID:    "billing-api",
				Kind:  "service",
				Stack: "go",
				Exposes: []ContractExpose{
					{Slug: "invoices-api", Kind: "api"},
				},
			},
		},
		Components: []C3Component{
			{
				ID:             "store",
				Packages:       []string{"internal/store/pg", "internal/store"},
				AllowedImports: []string{"contracts"},
			},
			{
				ID:         "wire",
				Packages:   []string{"internal/wire"},
				StdlibOnly: true,
			},
		},
	}

	// Same manifest with reversed slice ordering to verify byte-for-byte determinism.
	m2 := &ArchitectureManifest{
		SchemaVersion: ArchitectureSchemaVersionV1,
		RepoID:        "org/billing",
		DisplayName:   "Billing",
		Kind:          "service",
		Stack:         "go",
		Exposes: []ContractExpose{
			{Slug: "billing-contract", Kind: "contract"},
		},
		DependsOn: []ContractPin{
			{ProviderRepoID: "org/users", ContractSlug: "user-profile"},
		},
		Containers: []C2Container{
			m1.Containers[1],
			m1.Containers[0],
		},
		Components: []C3Component{
			m1.Components[1],
			{
				ID:             "store",
				Packages:       []string{"internal/store", "internal/store/pg"},
				AllowedImports: []string{"contracts"},
			},
		},
	}

	out1 := RenderC4L1Overview(m1)
	out2 := RenderC4L1Overview(m2)
	if out1 != out2 {
		t.Fatalf("expected deterministic output regardless of input order\nout1:\n%s\nout2:\n%s", out1, out2)
	}

	for _, want := range []string{
		"C4 L1: Billing (org/billing, service/go)",
		"Repo Contracts: exposes=[billing-contract (contract)] depends_on=[org/users:user-profile]",
		"- billing-api (service/go) exposes=[invoices-api (api)]",
		"- billing-worker (service/go) depends_on=[org/ledger:ledger-v1]",
		"- store: pkgs=[internal/store, internal/store/pg] allowed=[contracts]",
		"- wire: pkgs=[internal/wire] allowed=[] stdlib_only",
	} {
		if !strings.Contains(out1, want) {
			t.Errorf("RenderC4L1Overview missing %q\ngot:\n%s", want, out1)
		}
	}
}
