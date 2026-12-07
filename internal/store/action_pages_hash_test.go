package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

func TestHashReviewAnnotationsCanonicalNoHTMLEscape(t *testing.T) {
	t.Run("empty_and_nil_match_empty_array", func(t *testing.T) {
		sum := sha256.Sum256([]byte("[]"))
		want := hex.EncodeToString(sum[:])
		if got := HashReviewAnnotations(nil); got != want {
			t.Fatalf("nil annotations hash = %s, want %s", got, want)
		}
		if got := HashReviewAnnotations([]ReviewAnnotation{}); got != want {
			t.Fatalf("empty annotations hash = %s, want %s", got, want)
		}
	})

	t.Run("html_special_chars_and_cyrillic_match_browser_json_stringify", func(t *testing.T) {
		anns := []ReviewAnnotation{
			{
				FilePath:       "internal/api/a&b.go",
				LineRange:      "10-20",
				RequirementRef: "R1&R2",
				Comment:        "Проверить a -> b && x < 10 > 0",
			},
		}
		// Browser JSON.stringify output without HTML escaping and without trailing newline.
		browserJSON := `[{"file_path":"internal/api/a&b.go","line_range":"10-20","requirement_ref":"R1&R2","comment":"Проверить a -> b && x < 10 > 0"}]`
		wantSum := sha256.Sum256([]byte(browserJSON))
		want := hex.EncodeToString(wantSum[:])

		got := HashReviewAnnotations(anns)
		if got != want {
			t.Fatalf("HashReviewAnnotations = %s, want %s (browser JSON.stringify)", got, want)
		}
	})

	t.Run("plain_ascii_preserves_backward_compatible_hash", func(t *testing.T) {
		anns := []ReviewAnnotation{
			{
				FilePath:       "internal/api/server.go",
				LineRange:      "12-18",
				RequirementRef: "R1",
				Comment:        "Check error handling",
			},
		}
		raw, err := json.Marshal(anns)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		wantSum := sha256.Sum256(raw)
		want := hex.EncodeToString(wantSum[:])
		if got := HashReviewAnnotations(anns); got != want {
			t.Fatalf("plain ASCII hash = %s, want %s", got, want)
		}
	})
}
