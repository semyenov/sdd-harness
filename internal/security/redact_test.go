package security

import (
	"strings"
	"testing"
)

func TestScannerSanitizeForIngestion(t *testing.T) {
	sc, err := NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}

	t.Run("redacts russian PII and email", func(t *testing.T) {
		raw := "Клиент: user@example.com, тел +7 (999) 123-45-67, ИНН 7707083893, СНИЛС 123-456-789 01"
		cleaned, findings := sc.SanitizeForIngestion(raw)
		if len(findings) != 0 {
			t.Fatalf("unexpected findings: %+v", findings)
		}
		for _, want := range []string{"[REDACTED:EMAIL]", "[REDACTED:PHONE]", "[REDACTED:INN]", "[REDACTED:SNILS]"} {
			if !strings.Contains(cleaned, want) {
				t.Errorf("expected %q in %q", want, cleaned)
			}
		}
	})

	t.Run("blocks secrets fail-closed", func(t *testing.T) {
		raw := "Authorization: Bearer super_secret_token_value_1234567890"
		cleaned, findings := sc.SanitizeForIngestion(raw)
		if cleaned != "" {
			t.Fatalf("expected empty sanitized text on secret, got %q", cleaned)
		}
		if len(findings) == 0 {
			t.Fatal("expected secret findings")
		}
	})
}

func TestExtractMarkdownTOC(t *testing.T) {
	md := "# Заголовок 1\n\nТекст\n\n## Раздел `code`\n\n### Подраздел\n"
	toc := ExtractMarkdownTOC(md)
	if len(toc) != 3 {
		t.Fatalf("expected 3 TOC entries, got %d: %+v", len(toc), toc)
	}
	if toc[0].Level != 1 || toc[0].Title != "Заголовок 1" || toc[0].Line != 1 {
		t.Errorf("unexpected first entry: %+v", toc[0])
	}
	if toc[1].Level != 2 || toc[1].Title != "Раздел code" || toc[1].Line != 5 {
		t.Errorf("unexpected second entry: %+v", toc[1])
	}
}

func TestRedactPIIWithStats(t *testing.T) {
	raw := "Контакты: a@example.com, b@example.org, тел +7 (999) 123-45-67, ИНН 7707083893, СНИЛС 123-456-789 01"
	cleaned, stats := RedactPIIWithStats(raw)
	if stats["EMAIL"] != 2 {
		t.Fatalf("expected EMAIL=2, got %+v", stats)
	}
	if stats["PHONE"] != 1 {
		t.Fatalf("expected PHONE=1, got %+v", stats)
	}
	if stats["INN"] != 1 {
		t.Fatalf("expected INN=1, got %+v", stats)
	}
	if stats["SNILS"] != 1 {
		t.Fatalf("expected SNILS=1, got %+v", stats)
	}
	for _, leak := range []string{"a@example.com", "b@example.org", "123-45-67", "7707083893", "123-456-789 01"} {
		if strings.Contains(cleaned, leak) {
			t.Fatalf("raw PII leaked in cleaned text: %q", leak)
		}
	}

	plain, emptyStats := RedactPIIWithStats("Обычный технический документ без персональных данных.")
	if plain != "Обычный технический документ без персональных данных." {
		t.Fatalf("unexpected plain modification: %q", plain)
	}
	if len(emptyStats) != 0 {
		t.Fatalf("expected empty stats, got %+v", emptyStats)
	}
}
