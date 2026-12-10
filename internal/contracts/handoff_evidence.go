package contracts

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// DefaultMaxHandoffHops is the default upper bound on inter-agent handoff hops
// to prevent MAST cascade amplification.
const DefaultMaxHandoffHops = 4

// Supported EvidenceRef kinds.
const (
	EvidenceKindCommit   = "commit"
	EvidenceKindTestRun  = "test_run"
	EvidenceKindFileDiff = "file_diff"
	EvidenceKindSpecSHA  = "spec_sha"
)

// Sentinel errors returned by ValidateTypedHandoff.
var (
	ErrInvalidHandoffPayload  = errors.New("invalid typed handoff payload")
	ErrMissingEvidence        = errors.New("typed handoff requires at least one evidence ref")
	ErrInvalidEvidenceRef     = errors.New("invalid evidence ref")
	ErrHandoffCycle           = errors.New("handoff cycle detected")
	ErrHandoffMaxHopsExceeded = errors.New("handoff max hops exceeded")
)

// EvidenceRef is a typed, verifiable artifact reference attached to a handoff.
type EvidenceRef struct {
	Kind    string `json:"kind"`
	Ref     string `json:"ref"`
	SHA256  string `json:"sha256,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// TypedHandoffPayload is a structured inter-agent handoff with evidence and anti-cascade metadata.
type TypedHandoffPayload struct {
	FromAddress string        `json:"from_address"`
	ToAddress   string        `json:"to_address"`
	TaskID      string        `json:"task_id"`
	Summary     string        `json:"summary"`
	Evidence    []EvidenceRef `json:"evidence"`
	HopCount    int           `json:"hop_count"`
	Chain       []string      `json:"chain,omitempty"`
}

// ValidateTypedHandoff validates a TypedHandoffPayload against evidence, cycle,
// and hop-count invariants. When maxHops <= 0, DefaultMaxHandoffHops (4) is used.
func ValidateTypedHandoff(p TypedHandoffPayload, maxHops int) error {
	from := strings.TrimSpace(p.FromAddress)
	to := strings.TrimSpace(p.ToAddress)
	taskID := strings.TrimSpace(p.TaskID)
	summary := strings.TrimSpace(p.Summary)

	if from == "" {
		return fmt.Errorf("%w: from_address is required", ErrInvalidHandoffPayload)
	}
	if to == "" {
		return fmt.Errorf("%w: to_address is required", ErrInvalidHandoffPayload)
	}
	if taskID == "" {
		return fmt.Errorf("%w: task_id is required", ErrInvalidHandoffPayload)
	}
	if summary == "" {
		return fmt.Errorf("%w: summary is required", ErrInvalidHandoffPayload)
	}
	if p.HopCount < 0 {
		return fmt.Errorf("%w: hop_count must be non-negative", ErrInvalidHandoffPayload)
	}

	limit := maxHops
	if limit <= 0 {
		limit = DefaultMaxHandoffHops
	}

	if p.HopCount > limit {
		return fmt.Errorf("%w: hop_count %d exceeds max %d", ErrHandoffMaxHopsExceeded, p.HopCount, limit)
	}
	if len(p.Chain) > limit {
		return fmt.Errorf("%w: chain length %d exceeds max %d", ErrHandoffMaxHopsExceeded, len(p.Chain), limit)
	}

	normFrom := strings.ToLower(from)
	normTo := strings.ToLower(to)
	if normFrom == normTo {
		return fmt.Errorf("%w: self-handoff to %q", ErrHandoffCycle, to)
	}
	for _, addr := range p.Chain {
		if strings.ToLower(strings.TrimSpace(addr)) == normTo {
			return fmt.Errorf("%w: recipient %q already present in chain", ErrHandoffCycle, to)
		}
	}

	if len(p.Evidence) == 0 {
		return ErrMissingEvidence
	}
	for i, ev := range p.Evidence {
		if err := validateEvidenceRef(ev); err != nil {
			return fmt.Errorf("%w (index %d): %w", ErrInvalidEvidenceRef, i, err)
		}
	}

	return nil
}

func validateEvidenceRef(ev EvidenceRef) error {
	switch strings.TrimSpace(ev.Kind) {
	case EvidenceKindCommit, EvidenceKindTestRun, EvidenceKindFileDiff, EvidenceKindSpecSHA:
	default:
		return fmt.Errorf("unsupported kind %q", ev.Kind)
	}
	if strings.TrimSpace(ev.Ref) == "" {
		return errors.New("ref is required")
	}
	if sha := strings.TrimSpace(ev.SHA256); sha != "" {
		if len(sha) != 64 {
			return fmt.Errorf("sha256 must be 64 hex characters, got %d", len(sha))
		}
		if _, err := hex.DecodeString(sha); err != nil {
			return fmt.Errorf("sha256 is not valid hex: %w", err)
		}
	}
	return nil
}
