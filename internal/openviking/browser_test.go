package openviking

import (
	"errors"
	"testing"
)

func TestValidateResourceURI(t *testing.T) {
	valid := map[string]string{
		"viking://resources":                     "viking://resources",
		"viking://resources/":                    "viking://resources",
		"viking://resources/specs/core.md":       "viking://resources/specs/core.md",
		"viking://resources/team/decisions/a.md": "viking://resources/team/decisions/a.md",
	}
	for raw, want := range valid {
		got, err := ValidateResourceURI(raw)
		if err != nil || got != want {
			t.Fatalf("ValidateResourceURI(%q) = (%q, %v), want (%q, nil)", raw, got, err, want)
		}
	}

	invalid := []string{
		"",
		"http://example.com/a",
		"viking://",
		"viking://agent/skills/sdd/SKILL.md",
		"viking://user/admin/memories",
		"viking://resources/../system/secret",
		"viking://resources/./a",
		"viking://resources/a?b=1",
		"viking://resources/a#frag",
		"viking://resources/a\\b",
	}
	for _, raw := range invalid {
		if _, err := ValidateResourceURI(raw); !errors.Is(err, ErrForbiddenURI) {
			t.Fatalf("expected ErrForbiddenURI for %q, got %v", raw, err)
		}
	}
}
