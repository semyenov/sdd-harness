package contracts

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestBuildBlindReviewBundleStripsExecutorNotesAndCoT(t *testing.T) {
	secretNote := "EXECUTOR_RATIONALE_DO_NOT_LEAK"
	secretCoT := "AGENT_CHAIN_OF_THOUGHT_DO_NOT_LEAK"

	bundle, err := BuildBlindReviewBundle(BlindReviewInput{
		SpecMarkdown:  "# Spec\nMust validate input.",
		GitDiff:       "diff --git a/foo.go b/foo.go\n+func Foo() {}",
		ChangedFiles:  []string{"b.go", "a.go", "a.go", "  "},
		ExecutorNotes: secretNote,
		AgentCoT:      secretCoT,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	wantStripped := []string{"executor_notes", "agent_cot"}
	if !slices.Equal(bundle.StrippedFields, wantStripped) {
		t.Fatalf("StrippedFields = %v, want %v", bundle.StrippedFields, wantStripped)
	}

	wantFiles := []string{"a.go", "b.go"}
	if !slices.Equal(bundle.ChangedFiles, wantFiles) {
		t.Fatalf("ChangedFiles = %v, want %v", bundle.ChangedFiles, wantFiles)
	}

	if len(bundle.SpecSHA256) != 64 {
		t.Fatalf("SpecSHA256 length = %d, want 64", len(bundle.SpecSHA256))
	}
	if len(bundle.BundleSHA256) != 64 {
		t.Fatalf("BundleSHA256 length = %d, want 64", len(bundle.BundleSHA256))
	}

	raw, err := json.Marshal(bundle)
	if err != nil {
		t.Fatalf("marshal bundle: %v", err)
	}
	serialized := string(raw)
	if strings.Contains(serialized, secretNote) {
		t.Fatalf("serialized bundle leaked ExecutorNotes")
	}
	if strings.Contains(serialized, secretCoT) {
		t.Fatalf("serialized bundle leaked AgentCoT")
	}
}

func TestBuildBlindReviewBundleCleanInput(t *testing.T) {
	bundle, err := BuildBlindReviewBundle(BlindReviewInput{
		SpecMarkdown: "# Spec\nRequirement.",
		GitDiff:      "diff --git a/x.go b/x.go\n+var x = 1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(bundle.StrippedFields) != 0 {
		t.Fatalf("expected empty StrippedFields, got %v", bundle.StrippedFields)
	}
}

func TestBuildBlindReviewBundleValidationErrors(t *testing.T) {
	tests := []struct {
		name    string
		input   BlindReviewInput
		wantErr error
	}{
		{
			name: "empty spec markdown",
			input: BlindReviewInput{
				SpecMarkdown: "   \n\t ",
				GitDiff:      "diff --git a/x.go b/x.go",
			},
			wantErr: ErrEmptySpecMarkdown,
		},
		{
			name: "empty git diff",
			input: BlindReviewInput{
				SpecMarkdown: "# Spec",
				GitDiff:      "   ",
			},
			wantErr: ErrEmptyGitDiff,
		},
		{
			name: "invalid spec sha256 length",
			input: BlindReviewInput{
				SpecMarkdown: "# Spec",
				SpecSHA256:   "abcd",
				GitDiff:      "diff --git a/x.go b/x.go",
			},
			wantErr: ErrInvalidSpecSHA256,
		},
		{
			name: "invalid spec sha256 non-hex",
			input: BlindReviewInput{
				SpecMarkdown: "# Spec",
				SpecSHA256:   strings.Repeat("z", 64),
				GitDiff:      "diff --git a/x.go b/x.go",
			},
			wantErr: ErrInvalidSpecSHA256,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := BuildBlindReviewBundle(tc.input)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestBuildBlindReviewBundleDeterministicSHA256(t *testing.T) {
	b1, err := BuildBlindReviewBundle(BlindReviewInput{
		SpecMarkdown:  "# Spec\nDeterministic",
		GitDiff:       "diff --git a/a.go b/a.go\n+func A() {}",
		ChangedFiles:  []string{"z.go", "a.go"},
		ExecutorNotes: "first rationale",
		AgentCoT:      "first thought",
	})
	if err != nil {
		t.Fatalf("b1 error: %v", err)
	}

	b2, err := BuildBlindReviewBundle(BlindReviewInput{
		SpecMarkdown:  "# Spec\nDeterministic",
		GitDiff:       "diff --git a/a.go b/a.go\n+func A() {}",
		ChangedFiles:  []string{"a.go", "z.go"},
		ExecutorNotes: "completely different rationale",
		AgentCoT:      "completely different thought",
	})
	if err != nil {
		t.Fatalf("b2 error: %v", err)
	}

	if b1.BundleSHA256 != b2.BundleSHA256 {
		t.Fatalf("BundleSHA256 mismatch: %s vs %s", b1.BundleSHA256, b2.BundleSHA256)
	}

	b3, err := BuildBlindReviewBundle(BlindReviewInput{
		SpecMarkdown: "# Spec\nDeterministic",
		GitDiff:      "diff --git a/a.go b/a.go\n+func B() {}",
		ChangedFiles: []string{"a.go", "z.go"},
	})
	if err != nil {
		t.Fatalf("b3 error: %v", err)
	}
	if b1.BundleSHA256 == b3.BundleSHA256 {
		t.Fatalf("expected different BundleSHA256 when GitDiff changes")
	}
}
