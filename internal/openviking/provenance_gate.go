package openviking

import (
	"errors"
	"fmt"
	"strings"
)

const (
	// IntegrityTrustedSpec marks artifacts originating from approved specifications.
	IntegrityTrustedSpec = "trusted_spec"
	// IntegrityTrustedHuman marks artifacts explicitly authored or approved by a human.
	IntegrityTrustedHuman = "trusted_human"
	// IntegrityUntrustedExternal marks artifacts originating from external untrusted sources.
	IntegrityUntrustedExternal = "untrusted_external"

	resourcesURIPrefix = "viking://resources/"
)

var (
	// ErrInvalidProvenance is returned when provenance metadata is missing required fields or has an unknown integrity level.
	ErrInvalidProvenance = errors.New("openviking: invalid provenance metadata")
	// ErrUntrustedWriteBlocked is returned when an untrusted write attempts to violate no-write-up into viking://resources/.
	ErrUntrustedWriteBlocked = errors.New("openviking: untrusted write to viking://resources/ blocked by no-write-up policy")
)

// ProvenanceMeta describes the origin and integrity classification of data written to OpenViking.
type ProvenanceMeta struct {
	Source         string `json:"source"`
	IntegrityLevel string `json:"integrity_level"`
	Endorsed       bool   `json:"endorsed"`
	ProposalID     string `json:"proposal_id,omitempty"`
	ActorID        string `json:"actor_id,omitempty"`
}

// WriteProvenance is an alias for ProvenanceMeta used by provenance-gated client writes.
type WriteProvenance = ProvenanceMeta

func isValidIntegrityLevel(level string) bool {
	switch level {
	case IntegrityTrustedSpec, IntegrityTrustedHuman, IntegrityUntrustedExternal:
		return true
	default:
		return false
	}
}

// ValidateWriteProvenance enforces provenance validation and the no-write-up policy
// for writes targeting OpenViking resources.
func ValidateWriteProvenance(targetURI string, meta ProvenanceMeta) error {
	source := strings.TrimSpace(meta.Source)
	if source == "" {
		return fmt.Errorf("%w: source must not be empty", ErrInvalidProvenance)
	}

	level := strings.TrimSpace(meta.IntegrityLevel)
	if !isValidIntegrityLevel(level) {
		return fmt.Errorf("%w: unsupported integrity_level %q", ErrInvalidProvenance, level)
	}

	uri := strings.TrimSpace(targetURI)
	if strings.HasPrefix(uri, resourcesURIPrefix) {
		if level == IntegrityUntrustedExternal {
			if !meta.Endorsed || strings.TrimSpace(meta.ProposalID) == "" {
				return fmt.Errorf("%w: source=%s requires endorsement and proposal_id", ErrUntrustedWriteBlocked, source)
			}
		}
	}

	return nil
}

// TagTrustTier returns the normalized trust tier for the given provenance metadata.
// Unknown or empty integrity levels fail closed to "untrusted_external".
func TagTrustTier(meta ProvenanceMeta) string {
	switch strings.TrimSpace(meta.IntegrityLevel) {
	case IntegrityTrustedSpec:
		return IntegrityTrustedSpec
	case IntegrityTrustedHuman:
		return IntegrityTrustedHuman
	default:
		return IntegrityUntrustedExternal
	}
}
