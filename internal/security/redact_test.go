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

func TestScannerUninitializedFailClosed(t *testing.T) {
	cases := []struct {
		name    string
		scanner *Scanner
	}{
		{name: "nil scanner", scanner: nil},
		{name: "zero-value scanner", scanner: &Scanner{}},
	}
	inputs := []string{
		"clean technical note without secrets",
		"",
		"   \n\t  ",
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, in := range inputs {
				findings := tc.scanner.DetectSecrets(in)
				if len(findings) == 0 {
					t.Fatalf("DetectSecrets(%q): expected fail-closed finding, got none", in)
				}
				if findings[0].RuleID != "scanner-uninitialized" {
					t.Fatalf("DetectSecrets(%q): expected RuleID scanner-uninitialized, got %+v", in, findings)
				}
				if findings[0].Description != "secret scanner detector is not initialized" {
					t.Fatalf("DetectSecrets(%q): unexpected description: %+v", in, findings[0])
				}

				cleaned, sFindings := tc.scanner.SanitizeForIngestion(in)
				if cleaned != "" {
					t.Fatalf("SanitizeForIngestion(%q): expected empty output on uninitialized scanner, got %q", in, cleaned)
				}
				if len(sFindings) == 0 || sFindings[0].RuleID != "scanner-uninitialized" {
					t.Fatalf("SanitizeForIngestion(%q): expected scanner-uninitialized finding, got %+v", in, sFindings)
				}
			}
		})
	}
}

func TestScannerExplicitSecretsURLCredsAndLines(t *testing.T) {
	sc, err := NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}

	t.Run("detects base64 padding, password punctuation, URL creds with 1-based lines", func(t *testing.T) {
		pwd := "Sup3r!P@ss#2026$"
		b64Key := "YWJjZGVmZ2hpamtsbW5vcA=="
		pgCred := "s3cr3tPass"
		httpsTok := "tok_1234567890"
		bearer := "super_secret_token_value_1234567890"

		text := strings.Join([]string{
			"line 1 intro",
			"password=" + pwd,
			"line 3 neutral",
			"api_key=" + b64Key,
			"line 5 neutral",
			"postgres://admin:" + pgCred + "@db.internal:5432/ctx",
			"https://user:" + httpsTok + "@git.example.com/org/repo.git",
			"Authorization: Bearer " + bearer,
			"-----BEGIN RSA PRIVATE KEY-----",
		}, "\n")

		findings := sc.DetectSecrets(text)
		has := func(ruleID string, line int) bool {
			for _, f := range findings {
				if f.RuleID == ruleID && f.Line == line {
					return true
				}
			}
			return false
		}
		for _, want := range []struct {
			rule string
			line int
		}{
			{"generic-secret-assignment", 2},
			{"generic-secret-assignment", 4},
			{"url-embedded-credentials", 6},
			{"url-embedded-credentials", 7},
			{"bearer-token", 8},
			{"pem-private-key", 9},
		} {
			if !has(want.rule, want.line) {
				t.Errorf("expected finding (%s, line %d), got %+v", want.rule, want.line, findings)
			}
		}

		for _, f := range findings {
			for _, rawSecret := range []string{pwd, b64Key, pgCred, httpsTok, bearer} {
				if strings.Contains(f.Description, rawSecret) {
					t.Fatalf("secret value %q leaked in finding description: %+v", rawSecret, f)
				}
			}
		}

		cleaned, sFindings := sc.SanitizeForIngestion(text)
		if cleaned != "" || len(sFindings) == 0 {
			t.Fatalf("expected fail-closed block, got cleaned=%q findings=%+v", cleaned, sFindings)
		}
	})

	t.Run("detects password-only URL credentials", func(t *testing.T) {
		findings := sc.DetectSecrets("redis://:secretPass123@cache.internal:6379/0")
		found := false
		for _, f := range findings {
			if f.RuleID == "url-embedded-credentials" && f.Line == 1 {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected url-embedded-credentials on line 1, got %+v", findings)
		}
	})

	t.Run("deduplicates multiple matches of same rule on same line", func(t *testing.T) {
		line := "password=Sup3r!P@ss#2026$ passwd=An0ther!P@ss#2026$"
		findings := sc.DetectSecrets(line)
		count := 0
		for _, f := range findings {
			if f.RuleID == "generic-secret-assignment" && f.Line == 1 {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("expected exactly 1 deduplicated generic-secret-assignment finding on line 1, got %d (%+v)", count, findings)
		}
	})

	t.Run("does not false-positive on clean URLs, JSON/HTML/Markdown delimiters, query strings, or emails", func(t *testing.T) {
		clean := strings.Join([]string{
			"Docs: https://docs.example.com/guide?ref=main",
			"DB: postgres://db.internal:5432/ctx",
			"Mail: user@example.com",
			"Path with at-sign: https://example.com/users/user@domain",
			`{"web_url":"https://hub.internal:8443","owner":"alice@example.com"}`,
			`<a href="http://localhost:8080">alice@example.com</a>`,
			`|postgres://db.internal:5432|admin@example.com|`,
			"https://docs.example.com/auth?password=&redirect_uri=/dashboard",
			"https://api.example.com/v1/items?api_key=&format=json&limit=50",
		}, "\n")
		findings := sc.DetectSecrets(clean)
		if len(findings) != 0 {
			t.Fatalf("expected no secret findings on clean inputs, got %+v", findings)
		}
	})
}

func TestRedactPIIBoundariesAndSNILS(t *testing.T) {
	t.Run("redacts SNILS with space and hyphen separators", func(t *testing.T) {
		raw := "СНИЛС 123-456-789 01 и СНИЛС 987-654-321-02"
		cleaned, stats := RedactPIIWithStats(raw)
		if stats["SNILS"] != 2 {
			t.Fatalf("expected SNILS=2, got %+v (cleaned=%q)", stats, cleaned)
		}
		for _, leak := range []string{"123-456-789 01", "987-654-321-02"} {
			if strings.Contains(cleaned, leak) {
				t.Fatalf("SNILS leaked: %q in %q", leak, cleaned)
			}
		}
	})

	t.Run("redacts multiline SNILS with newline before checksum", func(t *testing.T) {
		cases := []struct {
			in   string
			want string
		}{
			{in: "123-456-789\n01", want: "[REDACTED:SNILS]"},
			{in: "СНИЛС:\n123-456-789\n00", want: "СНИЛС:\n[REDACTED:SNILS]"},
		}
		for _, tc := range cases {
			cleaned, stats := RedactPIIWithStats(tc.in)
			if cleaned != tc.want {
				t.Fatalf("RedactPIIWithStats(%q) = %q, want %q (stats=%+v)", tc.in, cleaned, tc.want, stats)
			}
			if stats["SNILS"] != 1 {
				t.Fatalf("RedactPIIWithStats(%q): expected SNILS=1, got %+v", tc.in, stats)
			}
		}
	})

	t.Run("redacts valid russian phones, INN, OGRN variants and start-of-string/adjacent matches", func(t *testing.T) {
		startCases := []struct {
			in       string
			category string
			want     string
		}{
			{in: "+7 (999) 123-45-67", category: "PHONE", want: "[REDACTED:PHONE]"},
			{in: "89991112233 89994445566", category: "PHONE", want: "[REDACTED:PHONE] [REDACTED:PHONE]"},
			{in: "ИНН 7707083893", category: "INN", want: "[REDACTED:INN]"},
			{in: "ОГРН 1027700132195", category: "OGRN", want: "[REDACTED:OGRN]"},
			{in: "ОГРНИП 304500116000157", category: "OGRN", want: "[REDACTED:OGRN]"},
			{in: "OGRNIP: 304500116000157", category: "OGRN", want: "[REDACTED:OGRN]"},
			{in: "ОГРН ИП 304500116000157", category: "OGRN", want: "[REDACTED:OGRN]"},
			{in: "ИНН/КПП: 7707083893/770701001", category: "INN", want: "[REDACTED:INN]/770701001"},
			{in: "ИНН ЮЛ: 7707083893", category: "INN", want: "[REDACTED:INN]"},
			{in: "ИНН ФЛ: 770708389312", category: "INN", want: "[REDACTED:INN]"},
			{in: "ИНН ИП: 770708389312", category: "INN", want: "[REDACTED:INN]"},
		}
		for _, tc := range startCases {
			cleaned, stats := RedactPIIWithStats(tc.in)
			if cleaned != tc.want {
				t.Errorf("RedactPIIWithStats(%q) = %q, want %q (stats=%+v)", tc.in, cleaned, tc.want, stats)
			}
			if stats[tc.category] == 0 {
				t.Errorf("RedactPIIWithStats(%q): expected non-zero %s stat, got %+v", tc.in, tc.category, stats)
			}
		}

		raw := "тел:+7 (999) 123-45-67; моб 8 999 765-43-21; +79991112233 +79994445566; ИНН 7707083893; INN: 770708389312; ОГРН 1027700132195; OGRN: 1027700132195"
		cleaned, stats := RedactPIIWithStats(raw)
		if stats["PHONE"] != 4 {
			t.Fatalf("expected PHONE=4, got %+v (cleaned=%q)", stats, cleaned)
		}
		if stats["INN"] != 2 {
			t.Fatalf("expected INN=2, got %+v (cleaned=%q)", stats, cleaned)
		}
		if stats["OGRN"] != 2 {
			t.Fatalf("expected OGRN=2, got %+v (cleaned=%q)", stats, cleaned)
		}
		if !strings.HasPrefix(cleaned, "тел:[REDACTED:PHONE];") {
			t.Fatalf("expected prefix preserved before PHONE, got %q", cleaned)
		}
		for _, leak := range []string{"123-45-67", "765-43-21", "9991112233", "9994445566", "7707083893", "1027700132195"} {
			if strings.Contains(cleaned, leak) {
				t.Fatalf("raw PII %q leaked in %q", leak, cleaned)
			}
		}
	})

	t.Run("does not falsely redact long numeric IDs, english words with inn, or overlong numbers", func(t *testing.T) {
		raw := strings.Join([]string{
			"timestamp=1738123456789",
			"ts=1781234567890",
			"ts2=17381234567890",
			"id89991234567",
			"num=899912345678",
			"beginning 1234567890",
			"dinner 1234567890",
			"блинный 1234567890",
			"progrn 1027700132195",
			"ИНН 1234567890123",
			"INN 12345678901234",
			"ОГРН 12345678901234567",
			"9123-456-789-01",
			"123-456-789-012",
		}, " | ")
		cleaned, stats := RedactPIIWithStats(raw)
		if cleaned != raw {
			t.Fatalf("expected no false-positive redaction:\n got: %q\nwant: %q\nstats: %+v", cleaned, raw, stats)
		}
		if len(stats) != 0 {
			t.Fatalf("expected empty stats, got %+v", stats)
		}
	})
}
