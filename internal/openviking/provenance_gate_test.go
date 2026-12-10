package openviking

import (
	"errors"
	"testing"
)

func TestValidateWriteProvenance(t *testing.T) {
	tests := []struct {
		name      string
		targetURI string
		meta      ProvenanceMeta
		wantErr   error
	}{
		{
			name:      "empty source rejected",
			targetURI: "viking://resources/arch/spec.md",
			meta: ProvenanceMeta{
				Source:         "   ",
				IntegrityLevel: IntegrityTrustedSpec,
			},
			wantErr: ErrInvalidProvenance,
		},
		{
			name:      "unknown integrity level rejected",
			targetURI: "viking://resources/arch/spec.md",
			meta: ProvenanceMeta{
				Source:         "spec",
				IntegrityLevel: "unknown_level",
			},
			wantErr: ErrInvalidProvenance,
		},
		{
			name:      "untrusted_external without endorsement blocked on resources",
			targetURI: "viking://resources/notes/mail.md",
			meta: ProvenanceMeta{
				Source:         "owa",
				IntegrityLevel: IntegrityUntrustedExternal,
				Endorsed:       false,
				ProposalID:     "prop-123",
			},
			wantErr: ErrUntrustedWriteBlocked,
		},
		{
			name:      "untrusted_external without proposal_id blocked on resources",
			targetURI: "viking://resources/notes/page.md",
			meta: ProvenanceMeta{
				Source:         "confluence",
				IntegrityLevel: IntegrityUntrustedExternal,
				Endorsed:       true,
				ProposalID:     "  ",
			},
			wantErr: ErrUntrustedWriteBlocked,
		},
		{
			name:      "untrusted_external with endorsement and proposal_id allowed on resources",
			targetURI: "viking://resources/notes/review.md",
			meta: ProvenanceMeta{
				Source:         "pr_comment",
				IntegrityLevel: IntegrityUntrustedExternal,
				Endorsed:       true,
				ProposalID:     "prop-456",
				ActorID:        "reviewer-1",
			},
			wantErr: nil,
		},
		{
			name:      "trusted_spec allowed on resources",
			targetURI: "viking://resources/specs/core.md",
			meta: ProvenanceMeta{
				Source:         "spec",
				IntegrityLevel: IntegrityTrustedSpec,
			},
			wantErr: nil,
		},
		{
			name:      "trusted_human allowed on resources",
			targetURI: "viking://resources/specs/core.md",
			meta: ProvenanceMeta{
				Source:         "human_approved",
				IntegrityLevel: IntegrityTrustedHuman,
				ActorID:        "user-42",
			},
			wantErr: nil,
		},
		{
			name:      "untrusted_external allowed outside resources",
			targetURI: "viking://sessions/s-1/scratch.md",
			meta: ProvenanceMeta{
				Source:         "achat",
				IntegrityLevel: IntegrityUntrustedExternal,
				Endorsed:       false,
			},
			wantErr: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateWriteProvenance(tc.targetURI, tc.meta)
			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("ValidateWriteProvenance(%q, %+v) unexpected error: %v", tc.targetURI, tc.meta, err)
				}
				return
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ValidateWriteProvenance(%q, %+v) error = %v, want errors.Is(_, %v)", tc.targetURI, tc.meta, err, tc.wantErr)
			}
		})
	}
}

func TestTagTrustTier(t *testing.T) {
	tests := []struct {
		name string
		meta ProvenanceMeta
		want string
	}{
		{
			name: "trusted_spec",
			meta: ProvenanceMeta{Source: "spec", IntegrityLevel: IntegrityTrustedSpec},
			want: IntegrityTrustedSpec,
		},
		{
			name: "trusted_human",
			meta: ProvenanceMeta{Source: "human_approved", IntegrityLevel: IntegrityTrustedHuman},
			want: IntegrityTrustedHuman,
		},
		{
			name: "untrusted_external",
			meta: ProvenanceMeta{Source: "owa", IntegrityLevel: IntegrityUntrustedExternal},
			want: IntegrityUntrustedExternal,
		},
		{
			name: "invalid fails closed to untrusted_external",
			meta: ProvenanceMeta{Source: "spec", IntegrityLevel: "invalid"},
			want: IntegrityUntrustedExternal,
		},
		{
			name: "empty fails closed to untrusted_external",
			meta: ProvenanceMeta{Source: "spec", IntegrityLevel: ""},
			want: IntegrityUntrustedExternal,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := TagTrustTier(tc.meta)
			if got != tc.want {
				t.Fatalf("TagTrustTier(%+v) = %q, want %q", tc.meta, got, tc.want)
			}
		})
	}
}
