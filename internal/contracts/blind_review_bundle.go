package contracts

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Sentinel errors returned by BuildBlindReviewBundle.
var (
	ErrEmptySpecMarkdown = errors.New("blind review bundle requires non-empty spec_markdown")
	ErrEmptyGitDiff      = errors.New("blind review bundle requires non-empty git_diff")
	ErrInvalidSpecSHA256 = errors.New("blind review bundle spec_sha256 must be a 64-character hex digest")
)

// BlindReviewInput is the raw input to the Blind Hunter isolation builder.
// ExecutorNotes and AgentCoT are intentionally excluded from the output bundle
// to prevent confirmation bias during adversarial review.
type BlindReviewInput struct {
	SpecMarkdown  string   `json:"spec_markdown"`
	SpecSHA256    string   `json:"spec_sha256,omitempty"`
	GitDiff       string   `json:"git_diff"`
	ChangedFiles  []string `json:"changed_files,omitempty"`
	ExecutorNotes string   `json:"executor_notes,omitempty"`
	AgentCoT      string   `json:"agent_cot,omitempty"`
}

// BlindReviewBundle is the sanitized, information-isolated payload passed to
// a Blind Hunter reviewer. It structurally omits executor notes and agent CoT
// and carries a deterministic BundleSHA256 digest for auditability.
type BlindReviewBundle struct {
	SpecMarkdown   string   `json:"spec_markdown"`
	SpecSHA256     string   `json:"spec_sha256"`
	GitDiff        string   `json:"git_diff"`
	ChangedFiles   []string `json:"changed_files,omitempty"`
	StrippedFields []string `json:"stripped_fields,omitempty"`
	BundleSHA256   string   `json:"bundle_sha256"`
}

type blindReviewCanonicalPayload struct {
	SpecMarkdown string   `json:"spec_markdown"`
	SpecSHA256   string   `json:"spec_sha256"`
	GitDiff      string   `json:"git_diff"`
	ChangedFiles []string `json:"changed_files,omitempty"`
}

// BuildBlindReviewBundle validates the input, strips ExecutorNotes and AgentCoT
// (recording stripped field names in StrippedFields), normalizes ChangedFiles,
// and computes a deterministic BundleSHA256 over the sanitized review payload.
func BuildBlindReviewBundle(in BlindReviewInput) (BlindReviewBundle, error) {
	if strings.TrimSpace(in.SpecMarkdown) == "" {
		return BlindReviewBundle{}, ErrEmptySpecMarkdown
	}
	if strings.TrimSpace(in.GitDiff) == "" {
		return BlindReviewBundle{}, ErrEmptyGitDiff
	}

	specSHA := strings.ToLower(strings.TrimSpace(in.SpecSHA256))
	if specSHA == "" {
		sum := sha256.Sum256([]byte(in.SpecMarkdown))
		specSHA = hex.EncodeToString(sum[:])
	} else if len(specSHA) != 64 {
		return BlindReviewBundle{}, fmt.Errorf("%w: got length %d", ErrInvalidSpecSHA256, len(specSHA))
	} else if _, err := hex.DecodeString(specSHA); err != nil {
		return BlindReviewBundle{}, fmt.Errorf("%w: %v", ErrInvalidSpecSHA256, err)
	}

	var stripped []string
	if strings.TrimSpace(in.ExecutorNotes) != "" {
		stripped = append(stripped, "executor_notes")
	}
	if strings.TrimSpace(in.AgentCoT) != "" {
		stripped = append(stripped, "agent_cot")
	}

	changedFiles := normalizeChangedFiles(in.ChangedFiles)

	canonical := blindReviewCanonicalPayload{
		SpecMarkdown: in.SpecMarkdown,
		SpecSHA256:   specSHA,
		GitDiff:      in.GitDiff,
		ChangedFiles: changedFiles,
	}
	canonicalBytes, err := json.Marshal(canonical)
	if err != nil {
		return BlindReviewBundle{}, fmt.Errorf("marshal canonical blind review payload: %w", err)
	}
	bundleSum := sha256.Sum256(canonicalBytes)

	return BlindReviewBundle{
		SpecMarkdown:   in.SpecMarkdown,
		SpecSHA256:     specSHA,
		GitDiff:        in.GitDiff,
		ChangedFiles:   changedFiles,
		StrippedFields: stripped,
		BundleSHA256:   hex.EncodeToString(bundleSum[:]),
	}, nil
}

func normalizeChangedFiles(files []string) []string {
	if len(files) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(files))
	out := make([]string, 0, len(files))
	for _, f := range files {
		trimmed := strings.TrimSpace(f)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil
	}
	slices.Sort(out)
	return out
}
