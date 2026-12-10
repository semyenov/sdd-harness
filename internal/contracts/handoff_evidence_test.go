package contracts

import (
	"errors"
	"strings"
	"testing"
)

func validTestHandoff() TypedHandoffPayload {
	return TypedHandoffPayload{
		FromAddress: "codex@wt-1",
		ToAddress:   "agy@wt-2",
		TaskID:      "SDD-48",
		Summary:     "Implemented MAST typed handoff validation",
		Evidence: []EvidenceRef{
			{
				Kind:    EvidenceKindCommit,
				Ref:     "a1b2c3d",
				SHA256:  strings.Repeat("a", 64),
				Summary: "feat(contracts): add handoff evidence validation",
			},
		},
		HopCount: 1,
		Chain:    []string{"codex@wt-1"},
	}
}

func TestValidateTypedHandoff_Valid(t *testing.T) {
	t.Parallel()

	p := validTestHandoff()
	p.Evidence = append(p.Evidence,
		EvidenceRef{Kind: EvidenceKindTestRun, Ref: "go-test-race-pass"},
		EvidenceRef{Kind: EvidenceKindFileDiff, Ref: "internal/contracts/handoff_evidence.go"},
		EvidenceRef{Kind: EvidenceKindSpecSHA, Ref: "openspec/changes/mast-typed-handoff-evidence/specs/typed-handoff/spec.md", SHA256: strings.Repeat("0f", 32)},
	)

	if err := ValidateTypedHandoff(p, 4); err != nil {
		t.Fatalf("expected valid handoff, got error: %v", err)
	}

	// Default maxHops (0 -> 4) at boundary HopCount == 4.
	p.HopCount = 4
	p.Chain = []string{"a@wt-1", "b@wt-2", "c@wt-3", "d@wt-4"}
	if err := ValidateTypedHandoff(p, 0); err != nil {
		t.Fatalf("expected boundary hop_count=4 to pass with default maxHops, got: %v", err)
	}
}

func TestValidateTypedHandoff_MissingEvidence(t *testing.T) {
	t.Parallel()

	p := validTestHandoff()
	p.Evidence = nil

	err := ValidateTypedHandoff(p, 4)
	if !errors.Is(err, ErrMissingEvidence) {
		t.Fatalf("expected ErrMissingEvidence, got: %v", err)
	}
}

func TestValidateTypedHandoff_InvalidEvidenceRef(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		ev   EvidenceRef
	}{
		{
			name: "unsupported kind",
			ev:   EvidenceRef{Kind: "trust_me", Ref: "123"},
		},
		{
			name: "empty ref",
			ev:   EvidenceRef{Kind: EvidenceKindCommit, Ref: "   "},
		},
		{
			name: "short sha256",
			ev:   EvidenceRef{Kind: EvidenceKindSpecSHA, Ref: "spec.md", SHA256: "abcd"},
		},
		{
			name: "non-hex sha256",
			ev:   EvidenceRef{Kind: EvidenceKindSpecSHA, Ref: "spec.md", SHA256: strings.Repeat("z", 64)},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := validTestHandoff()
			p.Evidence = []EvidenceRef{tc.ev}
			err := ValidateTypedHandoff(p, 4)
			if !errors.Is(err, ErrInvalidEvidenceRef) {
				t.Fatalf("expected ErrInvalidEvidenceRef, got: %v", err)
			}
		})
	}
}

func TestValidateTypedHandoff_CycleDetection(t *testing.T) {
	t.Parallel()

	t.Run("recipient already in chain (case-insensitive)", func(t *testing.T) {
		t.Parallel()
		p := validTestHandoff()
		p.ToAddress = "CODEX@WT-1"
		p.FromAddress = "agy@wt-2"
		p.Chain = []string{"codex@wt-1", "agy@wt-2"}

		err := ValidateTypedHandoff(p, 4)
		if !errors.Is(err, ErrHandoffCycle) {
			t.Fatalf("expected ErrHandoffCycle, got: %v", err)
		}
	})

	t.Run("self handoff", func(t *testing.T) {
		t.Parallel()
		p := validTestHandoff()
		p.ToAddress = "codex@wt-1"
		p.Chain = nil

		err := ValidateTypedHandoff(p, 4)
		if !errors.Is(err, ErrHandoffCycle) {
			t.Fatalf("expected ErrHandoffCycle for self-handoff, got: %v", err)
		}
	})
}

func TestValidateTypedHandoff_MaxHopsExceeded(t *testing.T) {
	t.Parallel()

	t.Run("hop count exceeds default maxHops", func(t *testing.T) {
		t.Parallel()
		p := validTestHandoff()
		p.HopCount = 5

		err := ValidateTypedHandoff(p, 0)
		if !errors.Is(err, ErrHandoffMaxHopsExceeded) {
			t.Fatalf("expected ErrHandoffMaxHopsExceeded, got: %v", err)
		}
	})

	t.Run("chain length exceeds explicit maxHops", func(t *testing.T) {
		t.Parallel()
		p := validTestHandoff()
		p.HopCount = 2
		p.Chain = []string{"a@wt-1", "b@wt-2", "c@wt-3"}

		err := ValidateTypedHandoff(p, 2)
		if !errors.Is(err, ErrHandoffMaxHopsExceeded) {
			t.Fatalf("expected ErrHandoffMaxHopsExceeded, got: %v", err)
		}
	})
}

func TestValidateTypedHandoff_InvalidPayloadFields(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		mutate func(*TypedHandoffPayload)
	}{
		{name: "empty from", mutate: func(p *TypedHandoffPayload) { p.FromAddress = "" }},
		{name: "empty to", mutate: func(p *TypedHandoffPayload) { p.ToAddress = "" }},
		{name: "empty task_id", mutate: func(p *TypedHandoffPayload) { p.TaskID = "" }},
		{name: "empty summary", mutate: func(p *TypedHandoffPayload) { p.Summary = "  " }},
		{name: "negative hop_count", mutate: func(p *TypedHandoffPayload) { p.HopCount = -1 }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := validTestHandoff()
			tc.mutate(&p)
			err := ValidateTypedHandoff(p, 4)
			if !errors.Is(err, ErrInvalidHandoffPayload) {
				t.Fatalf("expected ErrInvalidHandoffPayload, got: %v", err)
			}
		})
	}
}
