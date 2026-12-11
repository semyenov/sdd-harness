package contracts

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateProjectAndRepoSegments(t *testing.T) {
	if err := ValidateProjectSegment("payments-core"); err != nil {
		t.Fatalf("ValidateProjectSegment(payments-core) unexpected error: %v", err)
	}
	if err := ValidateProjectSegment("p1.v2_alpha"); err != nil {
		t.Fatalf("ValidateProjectSegment(p1.v2_alpha) unexpected error: %v", err)
	}
	derived := DeriveRepoSlug("Acme/Billing.API")
	if derived != "billing.api" {
		t.Fatalf("DeriveRepoSlug(Acme/Billing.API) = %q, want %q", derived, "billing.api")
	}
	if err := ValidateRepoSlug(derived); err != nil {
		t.Fatalf("ValidateRepoSlug(%q) unexpected error: %v", derived, err)
	}
	// api is reserved at Level 1 (project) but valid at Level 2 (repo).
	if err := ValidateRepoSlug("api"); err != nil {
		t.Fatalf("ValidateRepoSlug(api) should succeed at Level 2, got: %v", err)
	}
}

func TestDeriveRepoSlug(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"org-a/ledger", "ledger"},
		{"Acme/Billing.API", "billing.api"},
		{"group/sub/My-Repo/", "my-repo"},
		{"  single-repo  ", "single-repo"},
		{"", ""},
		{"///", ""},
	}
	for _, tc := range cases {
		if got := DeriveRepoSlug(tc.in); got != tc.want {
			t.Errorf("DeriveRepoSlug(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestReservedProjectSegmentsRejected(t *testing.T) {
	expected := []string{
		"api", "mcp", "assets", "inbox", "tasks", "specs", "adrs", "architecture",
		"proposals", "pages", "reviews", "review", "agents", "leases", "handoffs",
		"events", "timeline", "team", "ui", "docs", "schemas", "downloads", "health",
		"projects", "login", "logout", "static", "search", "settings",
		"install.sh", "install.ps1", "openapi.json", "openapi.yaml",
	}
	if got := ReservedProjectSegments(); len(got) != len(expected) {
		t.Fatalf("ReservedProjectSegments() len = %d, want %d", len(got), len(expected))
	}
	for _, seg := range expected {
		if !IsReservedProjectSegment(seg) {
			t.Errorf("IsReservedProjectSegment(%q) = false, want true", seg)
		}
		err := ValidateProjectSegment(seg)
		if !errors.Is(err, ErrReservedProjectSegment) {
			t.Errorf("ValidateProjectSegment(%q) err = %v, want ErrReservedProjectSegment", seg, err)
		}
		if !errors.Is(err, ErrInvalidURLSegment) {
			t.Errorf("ValidateProjectSegment(%q) err = %v, want wrapping ErrInvalidURLSegment", seg, err)
		}
	}
}

func TestReservedRepoSegmentsRejected(t *testing.T) {
	expected := []string{
		"tasks", "specs", "adrs", "architecture", "proposals", "pages", "reviews",
		"review", "agents", "leases", "handoffs", "events", "timeline", "search",
		"settings", "overview",
	}
	if got := ReservedRepoSegments(); len(got) != len(expected) {
		t.Fatalf("ReservedRepoSegments() len = %d, want %d", len(got), len(expected))
	}
	for _, seg := range expected {
		if !IsReservedRepoSegment(seg) {
			t.Errorf("IsReservedRepoSegment(%q) = false, want true", seg)
		}
		err := ValidateRepoSlug(seg)
		if !errors.Is(err, ErrReservedRepoSegment) {
			t.Errorf("ValidateRepoSlug(%q) err = %v, want ErrReservedRepoSegment", seg, err)
		}
		if !errors.Is(err, ErrInvalidURLSegment) {
			t.Errorf("ValidateRepoSlug(%q) err = %v, want wrapping ErrInvalidURLSegment", seg, err)
		}
	}
	// api is NOT reserved at Level 2.
	if IsReservedRepoSegment("api") {
		t.Errorf("IsReservedRepoSegment(api) = true, want false")
	}
}

func TestMalformedSegmentsRejected(t *testing.T) {
	bad := []string{
		"",
		"foo..bar",
		"..",
		".leading-dot",
		"-leading-dash",
		"_leading-underscore",
		"org/repo",
		`org\repo`,
		"bad%2fname",
		"has space",
		"tab\there",
		"UpperCase",
		" payments",
		"payments ",
		strings.Repeat("a", 65),
	}
	for _, cand := range bad {
		if err := ValidateProjectSegment(cand); !errors.Is(err, ErrInvalidURLSegment) {
			t.Errorf("ValidateProjectSegment(%q) err = %v, want ErrInvalidURLSegment", cand, err)
		}
		if err := ValidateRepoSlug(cand); !errors.Is(err, ErrInvalidURLSegment) {
			t.Errorf("ValidateRepoSlug(%q) err = %v, want ErrInvalidURLSegment", cand, err)
		}
	}
	// 64 chars is the maximum valid length.
	maxValid := strings.Repeat("a", 64)
	if err := ValidateProjectSegment(maxValid); err != nil {
		t.Errorf("ValidateProjectSegment(len=64) unexpected error: %v", err)
	}
	if err := ValidateRepoSlug(maxValid); err != nil {
		t.Errorf("ValidateRepoSlug(len=64) unexpected error: %v", err)
	}
}

func TestURLBuilderCanonicalOwnershipMatrix(t *testing.T) {
	if got := URLInbox(); got != "/inbox" {
		t.Fatalf("URLInbox() = %q, want /inbox", got)
	}
	if got := URLTeam(); got != "/team" {
		t.Fatalf("URLTeam() = %q, want /team", got)
	}
	if got := URLProjects(); got != "/projects" {
		t.Fatalf("URLProjects() = %q, want /projects", got)
	}

	checks := []struct {
		name string
		fn   func() (string, error)
		want string
	}{
		{"URLProject", func() (string, error) { return URLProject("payments") }, "/payments"},
		{"URLProjectTasks", func() (string, error) { return URLProjectTasks("payments") }, "/payments/tasks"},
		{"URLProjectTask", func() (string, error) { return URLProjectTask("payments", "SDD-101") }, "/payments/tasks/SDD-101"},
		{"URLProjectProposals", func() (string, error) { return URLProjectProposals("payments") }, "/payments/proposals"},
		{"URLProjectProposal", func() (string, error) { return URLProjectProposal("payments", "id-42") }, "/payments/proposals/id-42"},
		{"URLProjectPage", func() (string, error) { return URLProjectPage("payments", "id-42") }, "/payments/pages/id-42"},
		{"URLProjectReview", func() (string, error) { return URLProjectReview("payments", "SDD-101") }, "/payments/reviews/SDD-101"},
		{"URLProjectADRs", func() (string, error) { return URLProjectADRs("payments") }, "/payments/adrs"},
		{"URLProjectADR", func() (string, error) { return URLProjectADR("payments", "id-42") }, "/payments/adrs/id-42"},
		{"URLProjectArchitecture", func() (string, error) { return URLProjectArchitecture("payments") }, "/payments/architecture"},
		{"URLProjectSpecs", func() (string, error) { return URLProjectSpecs("payments") }, "/payments/specs"},
		{"URLProjectAgents", func() (string, error) { return URLProjectAgents("payments") }, "/payments/agents"},
		{"URLProjectEvents", func() (string, error) { return URLProjectEvents("payments") }, "/payments/events"},
		{"URLProjectTimeline", func() (string, error) { return URLProjectTimeline("payments") }, "/payments/timeline"},
		{"URLRepo", func() (string, error) { return URLRepo("payments", "ledger") }, "/payments/ledger"},
		{"URLRepoArchitecture", func() (string, error) { return URLRepoArchitecture("payments", "ledger") }, "/payments/ledger/architecture"},
		{"URLRepoSpecs", func() (string, error) { return URLRepoSpecs("payments", "ledger") }, "/payments/ledger/specs"},
		{"URLRepoSpec", func() (string, error) { return URLRepoSpec("payments", "ledger", "checkout-api") }, "/payments/ledger/specs/checkout-api"},
		{"URLRepoSpecRevision", func() (string, error) { return URLRepoSpecRevision("payments", "ledger", "checkout-api", 3) }, "/payments/ledger/specs/checkout-api/revisions/3"},
		{"URLRepoADRs", func() (string, error) { return URLRepoADRs("payments", "ledger") }, "/payments/ledger/adrs"},
		{"URLRepoADR", func() (string, error) { return URLRepoADR("payments", "ledger", "id-42") }, "/payments/ledger/adrs/id-42"},
		{"URLRepoTasks", func() (string, error) { return URLRepoTasks("payments", "ledger") }, "/payments/ledger/tasks"},
		{"URLRepoProposals", func() (string, error) { return URLRepoProposals("payments", "ledger") }, "/payments/ledger/proposals"},
		{"URLRepoAgents", func() (string, error) { return URLRepoAgents("payments", "ledger") }, "/payments/ledger/agents"},
		{"URLRepoEvents", func() (string, error) { return URLRepoEvents("payments", "ledger") }, "/payments/ledger/events"},
		{"URLGlobalSpec", func() (string, error) { return URLGlobalSpec("checkout-api") }, "/specs/checkout-api"},
		{"URLGlobalSpecRevision", func() (string, error) { return URLGlobalSpecRevision("checkout-api", 3) }, "/specs/checkout-api/revisions/3"},
	}

	for _, c := range checks {
		got, err := c.fn()
		if err != nil {
			t.Errorf("%s unexpected error: %v", c.name, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestURLSpecAndADRDispatchers(t *testing.T) {
	got, err := URLSpec("payments", "ledger", "billing")
	if err != nil || got != "/payments/ledger/specs/billing" {
		t.Fatalf("URLSpec(repo) = (%q, %v), want /payments/ledger/specs/billing", got, err)
	}
	got, err = URLSpec("", "", "platform-rules")
	if err != nil || got != "/specs/platform-rules" {
		t.Fatalf("URLSpec(global) = (%q, %v), want /specs/platform-rules", got, err)
	}
	got, err = URLSpecRevision("payments", "ledger", "billing", 2)
	if err != nil || got != "/payments/ledger/specs/billing/revisions/2" {
		t.Fatalf("URLSpecRevision(repo) = (%q, %v)", got, err)
	}
	got, err = URLSpecRevision("", "", "platform-rules", 2)
	if err != nil || got != "/specs/platform-rules/revisions/2" {
		t.Fatalf("URLSpecRevision(global) = (%q, %v)", got, err)
	}
	got, err = URLADR("payments", "", ADRScopePlatform, "adr-1")
	if err != nil || got != "/payments/adrs/adr-1" {
		t.Fatalf("URLADR(platform) = (%q, %v)", got, err)
	}
	got, err = URLADR("payments", "ledger", ADRScopeService, "adr-2")
	if err != nil || got != "/payments/ledger/adrs/adr-2" {
		t.Fatalf("URLADR(service) = (%q, %v)", got, err)
	}
}

func TestURLBuilderFailClosedValidation(t *testing.T) {
	cases := []struct {
		name    string
		fn      func() (string, error)
		wantErr error
	}{
		{"reserved project api", func() (string, error) { return URLProject("api") }, ErrReservedProjectSegment},
		{"reserved project inbox", func() (string, error) { return URLProjectTasks("inbox") }, ErrReservedProjectSegment},
		{"reserved repo tasks", func() (string, error) { return URLRepo("payments", "tasks") }, ErrReservedRepoSegment},
		{"reserved repo specs", func() (string, error) { return URLRepoSpecs("payments", "specs") }, ErrReservedRepoSegment},
		{"traversal slug", func() (string, error) { return URLRepoSpec("payments", "ledger", "../secret") }, ErrInvalidURLIdentifier},
		{"slash in task id", func() (string, error) { return URLProjectTask("payments", "a/b") }, ErrInvalidURLIdentifier},
		{"query char in id", func() (string, error) { return URLProjectProposal("payments", "x?y=1") }, ErrInvalidURLIdentifier},
		{"fragment char in id", func() (string, error) { return URLProjectPage("payments", "x#frag") }, ErrInvalidURLIdentifier},
		{"percent in id", func() (string, error) { return URLProjectReview("payments", "a%2fb") }, ErrInvalidURLIdentifier},
		{"zero repo revision", func() (string, error) { return URLRepoSpecRevision("payments", "ledger", "s", 0) }, ErrInvalidURLIdentifier},
		{"negative global revision", func() (string, error) { return URLGlobalSpecRevision("s", -2) }, ErrInvalidURLIdentifier},
		{"service adr missing repo", func() (string, error) { return URLADR("payments", "", ADRScopeService, "adr-2") }, ErrInvalidURLSegment},
		{"unknown adr scope", func() (string, error) { return URLADR("payments", "ledger", ADRScope("unknown"), "adr-2") }, ErrInvalidURLIdentifier},
	}
	for _, tc := range cases {
		got, err := tc.fn()
		if got != "" {
			t.Errorf("%s returned non-empty path %q on error", tc.name, got)
		}
		if !errors.Is(err, tc.wantErr) {
			t.Errorf("%s err = %v, want %v", tc.name, err, tc.wantErr)
		}
	}
}

func TestValidateCanonicalRelativePath(t *testing.T) {
	valid := []string{
		"/inbox",
		"/payments/tasks/SDD-25",
		"/payments/ledger/specs/checkout-api/revisions/2",
		"/payments/tasks/SDD-25?view=docs",
		"/payments/tasks/SDD-25#msg-123",
		"/payments/reviews/SDD-25?snapshot=abcdef1234",
	}
	for _, p := range valid {
		got, err := ValidateCanonicalRelativePath(p)
		if err != nil {
			t.Errorf("ValidateCanonicalRelativePath(%q) unexpected err: %v", p, err)
		}
		if got != p {
			t.Errorf("ValidateCanonicalRelativePath(%q) = %q, want %q", p, got, p)
		}
	}

	invalid := []string{
		"",
		"   ",
		"inbox",
		"//evil.example/tasks",
		"///evil.example",
		"https://evil.example/tasks",
		"javascript:alert(1)",
		"/payments/../secret",
		"/payments/tasks\\evil",
		"/payments/tasks\r\nX-Injected: 1",
		"/payments/tasks/foo bar",
		"/payments//tasks",
	}
	for _, p := range invalid {
		got, err := ValidateCanonicalRelativePath(p)
		if err == nil || got != "" {
			t.Errorf("ValidateCanonicalRelativePath(%q) = (%q, %v), want error", p, got, err)
		}
	}
}

func TestJoinBaseURL(t *testing.T) {
	got, err := JoinBaseURL("", "/payments/tasks/SDD-25")
	if err != nil || got != "/payments/tasks/SDD-25" {
		t.Fatalf("JoinBaseURL(empty base) = (%q, %v)", got, err)
	}
	got, err = JoinBaseURL("https://hub.internal/", "/payments/ledger/specs/checkout-api")
	if err != nil || got != "https://hub.internal/payments/ledger/specs/checkout-api" {
		t.Fatalf("JoinBaseURL(trailing slash) = (%q, %v)", got, err)
	}
	got, err = JoinBaseURL("http://127.0.0.1:8799", "/payments/tasks/SDD-25#msg-1")
	if err != nil || got != "http://127.0.0.1:8799/payments/tasks/SDD-25#msg-1" {
		t.Fatalf("JoinBaseURL(with fragment) = (%q, %v)", got, err)
	}

	badBases := []string{
		"javascript:alert(1)",
		"ftp://hub.internal",
		"data:text/html,hi",
		"https://user:secret" + "@" + "hub.internal",
		"https://hub.internal?foo=1",
		"https://hub.internal#frag",
		"https://",
		"not-a-url",
	}
	for _, base := range badBases {
		got, err := JoinBaseURL(base, "/payments/tasks/SDD-25")
		if err == nil || got != "" {
			t.Errorf("JoinBaseURL(%q, valid) = (%q, %v), want fail-closed error", base, got, err)
		}
	}

	badPaths := []string{
		"//evil.example/tasks",
		"/payments/../secret",
		"https://evil.example/tasks",
		"",
	}
	for _, p := range badPaths {
		got, err := JoinBaseURL("https://hub.internal", p)
		if err == nil || got != "" {
			t.Errorf("JoinBaseURL(valid, %q) = (%q, %v), want fail-closed error", p, got, err)
		}
	}
}

func TestSDD101Wave3_CLIMCPFailClosedURLValidation(t *testing.T) {
	TestValidateCanonicalRelativePath(t)
	TestJoinBaseURL(t)
}

func TestSDD101Wave3_LegacyEntitiesSafeFallbackWithoutDoubleSlash(t *testing.T) {
	globalSpec, err := URLSpec("", "", "legacy-spec")
	if err != nil || globalSpec != "/specs/legacy-spec" {
		t.Fatalf("URLSpec legacy = (%q, %v), want /specs/legacy-spec", globalSpec, err)
	}
	if _, err := ValidateCanonicalRelativePath(globalSpec); err != nil {
		t.Fatalf("ValidateCanonicalRelativePath(%q): %v", globalSpec, err)
	}
}
