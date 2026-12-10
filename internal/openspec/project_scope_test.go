package openspec

import "testing"

func TestResolveProjectID(t *testing.T) {
	tests := []struct {
		name   string
		cfg    *Config
		arch   *ArchitectureManifest
		repoID string
		want   string
	}{
		{
			name:   "config takes highest precedence",
			cfg:    &Config{ProjectID: "Payments"},
			arch:   &ArchitectureManifest{ProjectID: "Platform"},
			repoID: "acme/billing-api",
			want:   "payments",
		},
		{
			name:   "architecture used when config omits project_id",
			cfg:    &Config{},
			arch:   &ArchitectureManifest{ProjectID: "CorePlatform"},
			repoID: "acme/billing-api",
			want:   "coreplatform",
		},
		{
			name:   "repo namespace fallback",
			cfg:    &Config{},
			arch:   &ArchitectureManifest{},
			repoID: "AlfaOrg/checkout-service",
			want:   "alfaorg",
		},
		{
			name:   "default fallback when repo has no slash",
			cfg:    nil,
			arch:   nil,
			repoID: "standalone-repo",
			want:   "default",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ResolveProjectID(tc.cfg, tc.arch, tc.repoID); got != tc.want {
				t.Fatalf("ResolveProjectID() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAnalyticsClassificationAndArchiveFiltering(t *testing.T) {
	cfg := &Config{
		RepoRole:     RepoRoleAnalytics,
		ArchivePaths: []string{"notes/архив/**"},
		IgnorePaths:  []string{"tmp/**"},
	}

	if !IsArchivedOrIgnoredPath("notes/архив/2025/old-spec.md", cfg) {
		t.Fatal("expected archived path to be excluded")
	}
	if _, _, excluded := ClassifyAnalyticsPath("notes/архив/2025/old-spec.md", cfg); !excluded {
		t.Fatal("expected archived path to be excluded by ClassifyAnalyticsPath")
	}

	ticket, trust, excluded := ClassifyAnalyticsPath("PROJ-421/analysis.md", cfg)
	if excluded || ticket != "PROJ-421" || trust != TrustLevelTaskEvidence {
		t.Fatalf("got (%q, %q, %v), want (PROJ-421, task_evidence, false)", ticket, trust, excluded)
	}

	ticket, trust, excluded = ClassifyAnalyticsPath("Inbox/vendor-notes.md", cfg)
	if excluded || ticket != "" || trust != TrustLevelExternalEvidence {
		t.Fatalf("got (%q, %q, %v), want ('', external_evidence, false)", ticket, trust, excluded)
	}

	if err := ValidateRepoRole("service"); err != nil {
		t.Fatalf("ValidateRepoRole(service) failed: %v", err)
	}
	if err := ValidateRepoRole("unknown"); err == nil {
		t.Fatal("expected error for invalid repo_role")
	}
}
