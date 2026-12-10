package harness

import (
	"math"
	"reflect"
	"testing"
)

func TestParseGremlinsOutput_JSON_GremlinsNativePass(t *testing.T) {
	raw := `{
		"go_module": "github.com/example/sdd-harness/internal/security",
		"mutants_killed": 16,
		"mutants_lived": 4,
		"mutants_timed_out": 1,
		"mutants_not_covered": 2
	}`

	res := ParseGremlinsOutput(raw, 0.80)
	if res.Package != "github.com/example/sdd-harness/internal/security" {
		t.Fatalf("unexpected package: %q", res.Package)
	}
	if res.Killed != 16 || res.Lived != 4 || res.TimedOut != 1 || res.NotCovered != 2 {
		t.Fatalf("unexpected counts: %+v", res)
	}
	if math.Abs(res.Efficacy-0.80) > 1e-9 {
		t.Fatalf("expected efficacy 0.80, got %f", res.Efficacy)
	}
	if !res.Passed {
		t.Fatalf("expected Passed=true, got false")
	}
}

func TestParseGremlinsOutput_JSON_CompactFormat(t *testing.T) {
	raw := `{"package":"internal/harness","killed":9,"lived":1,"timed_out":2,"not_covered":3}`
	res := ParseGremlinsOutput(raw, 0) // defaults to 0.80
	if res.Package != "internal/harness" {
		t.Fatalf("unexpected package: %q", res.Package)
	}
	if res.Killed != 9 || res.Lived != 1 || res.TimedOut != 2 || res.NotCovered != 3 {
		t.Fatalf("unexpected counts: %+v", res)
	}
	if math.Abs(res.Efficacy-0.90) > 1e-9 {
		t.Fatalf("expected efficacy 0.90, got %f", res.Efficacy)
	}
	if !res.Passed {
		t.Fatalf("expected Passed=true, got false")
	}
}

func TestParseGremlinsOutput_Text_BelowThreshold(t *testing.T) {
	raw := `
Package: internal/store
Test efficacy: 70.00%
Mutator coverage: 90.00%
Killed: 7, Lived: 3, Not covered: 1, Timed out: 0
`
	res := ParseGremlinsOutput(raw, 0.80)
	if res.Package != "internal/store" {
		t.Fatalf("unexpected package: %q", res.Package)
	}
	if res.Killed != 7 || res.Lived != 3 || res.NotCovered != 1 || res.TimedOut != 0 {
		t.Fatalf("unexpected counts: %+v", res)
	}
	if math.Abs(res.Efficacy-0.70) > 1e-9 {
		t.Fatalf("expected efficacy 0.70, got %f", res.Efficacy)
	}
	if res.Passed {
		t.Fatalf("expected Passed=false, got true")
	}
}

func TestParseGremlinsOutput_EmptyAndInvalid_FailClosed(t *testing.T) {
	for _, raw := range []string{"", "   ", "no metrics here", `{"mutants_killed": 0, "mutants_lived": 0}`} {
		res := ParseGremlinsOutput(raw, 0.80)
		if res.Efficacy != 0 || res.Passed {
			t.Fatalf("expected fail-closed result for %q, got %+v", raw, res)
		}
	}
}

func TestShouldRunMutationGate_CriticalPackagesSelected(t *testing.T) {
	changed := []string{
		"internal/security/redact.go",
		"internal/store/pg/repo.go",
		"internal/harness/policy.go",
		"internal/harness/policy_test.go",
		"./internal/security/scanner.go",
	}

	got := ShouldRunMutationGate(changed, DefaultMutationGateConfig())
	want := []string{"internal/harness", "internal/security", "internal/store/pg"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestShouldRunMutationGate_IgnoresNonCriticalAndNonGo(t *testing.T) {
	changed := []string{
		"cmd/ctx/main.go",
		"internal/security/README.md",
		"internal/store_extra/foo.go",
		"docs/design.md",
	}

	got := ShouldRunMutationGate(changed, DefaultMutationGateConfig())
	if len(got) != 0 {
		t.Fatalf("expected empty list, got %v", got)
	}
}

func TestShouldRunMutationGate_EmptyConfigUsesDefaults(t *testing.T) {
	changed := []string{"internal/harness/mutation_gate.go"}
	got := ShouldRunMutationGate(changed, MutationGateConfig{})
	want := []string{"internal/harness"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
