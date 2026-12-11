// Package security реализует fail-closed обнаружение секретов (gitleaks + регулярные выражения)
// и детерминированное маскирование российских PII для всех контуров sdd-harness.
package security

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/zricethezav/gitleaks/v8/detect"
)

// SecretFinding описывает обнаруженный секрет без раскрытия его значения.
type SecretFinding struct {
	RuleID      string
	Description string
	Line        int
}

// Scanner обнаруживает секреты (в режиме fail-closed) и детерминированно маскирует российские PII.
type Scanner struct {
	detector *detect.Detector
}

var (
	rePrivateKey     = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)
	reBearerToken    = regexp.MustCompile(`(?i)\b(authorization\s*:\s*bearer|bearer)\s+[A-Za-z0-9._\-]{20,}`)
	reExplicitSecret = regexp.MustCompile(`(?i)\b(api[_-]?key|secret[_-]?key|access[_-]?token|password|passwd|private[_-]?token)\s*[:=]\s*["']?[A-Za-z0-9._\-/+=!@#$%^*~?]{12,}["']?`)
	reURLCredentials = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.\-]*://[^/\s:@?#"'<>{}\[\]|\\\x60,;]*:[^/\s@?#"'<>{}\[\]|\\\x60,;]+@`)

	// Шаблоны российских и стандартных PII.
	reEmail     = regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`)
	rePhoneRU   = regexp.MustCompile(`(^|[^\p{L}\p{N}_])(?:\+7|8)[\s\-]?\(?\d{3}\)?[\s\-]?\d{3}[\s\-]?\d{2}[\s\-]?\d{2}\b`)
	reAccount20 = regexp.MustCompile(`\b[43]\d{19}\b`)
	reCard16    = regexp.MustCompile(`\b(?:\d{4}[\s\-]?){3}\d{4}\b`)
	reSNILS     = regexp.MustCompile(`\b\d{3}-\d{3}-\d{3}[ \t\-]\d{2}\b`)
	rePassport  = regexp.MustCompile(`(?i)(?:паспорт|passport)[^\d]{0,12}\d{2}\s?\d{2}[\s№#\-]*\d{6}`)
	reOGRN      = regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}])(?:огрн(?:\s?ип)?|ogrn(?:\s?ip)?)[^\p{L}\d]{0,8}\d{13,15}\b`)
	reINN       = regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}])(?:инн(?:\s*(?:/\s*кпп|юл|фл|ип))?|inn(?:\s*/\s*kpp)?)[^\p{L}\d]{0,8}\d{10,12}\b`)
)

// NewScanner инициализирует Scanner на базе стандартных правил gitleaks.
func NewScanner() (*Scanner, error) {
	det, err := detect.NewDetectorDefaultConfig()
	if err != nil {
		return nil, fmt.Errorf("init gitleaks detector: %w", err)
	}
	return &Scanner{detector: det}, nil
}

// DetectSecrets возвращает все срабатывания правил поиска секретов (без исходных значений секретов).
func (s *Scanner) DetectSecrets(text string) []SecretFinding {
	if s == nil || s.detector == nil {
		return []SecretFinding{{
			RuleID:      "scanner-uninitialized",
			Description: "secret scanner detector is not initialized",
		}}
	}
	if strings.TrimSpace(text) == "" {
		return nil
	}
	seen := make(map[string]bool)
	var findings []SecretFinding
	add := func(ruleID, desc string, line int) {
		key := fmt.Sprintf("%s:%d", ruleID, line)
		if seen[key] {
			return
		}
		seen[key] = true
		findings = append(findings, SecretFinding{RuleID: ruleID, Description: desc, Line: line})
	}

	for _, f := range s.detector.DetectString(text) {
		add(f.RuleID, f.Description, f.StartLine)
	}
	addRegexFindings := func(re *regexp.Regexp, ruleID, desc string) {
		for _, loc := range re.FindAllStringIndex(text, -1) {
			line := 1 + strings.Count(text[:loc[0]], "\n")
			add(ruleID, desc, line)
		}
	}
	addRegexFindings(rePrivateKey, "pem-private-key", "PEM private key header detected")
	addRegexFindings(reBearerToken, "bearer-token", "Bearer authorization token detected")
	addRegexFindings(reExplicitSecret, "generic-secret-assignment", "Explicit secret/password assignment detected")
	addRegexFindings(reURLCredentials, "url-embedded-credentials", "URL-embedded credentials detected")
	return findings
}

// RedactPII заменяет российские персональные идентификаторы и контактные данные на стабильные заглушки.
func RedactPII(text string) string {
	out, _ := RedactPIIWithStats(text)
	return out
}

// RedactPIIWithStats заменяет персональные идентификаторы и контактные данные на заглушки
// и возвращает счетчики срабатываний по категориям PII без раскрытия исходных значений.
func RedactPIIWithStats(text string) (string, map[string]int) {
	type piiRule struct {
		category    string
		re          *regexp.Regexp
		replacement string
	}
	rules := []piiRule{
		{category: "ACCOUNT", re: reAccount20, replacement: "[REDACTED:ACCOUNT]"},
		{category: "CARD", re: reCard16, replacement: "[REDACTED:CARD]"},
		{category: "SNILS", re: reSNILS, replacement: "[REDACTED:SNILS]"},
		{category: "PASSPORT", re: rePassport, replacement: "[REDACTED:PASSPORT]"},
		{category: "OGRN", re: reOGRN, replacement: "${1}[REDACTED:OGRN]"},
		{category: "INN", re: reINN, replacement: "${1}[REDACTED:INN]"},
		{category: "EMAIL", re: reEmail, replacement: "[REDACTED:EMAIL]"},
		{category: "PHONE", re: rePhoneRU, replacement: "${1}[REDACTED:PHONE]"},
	}
	out := text
	stats := make(map[string]int)
	for _, r := range rules {
		matches := r.re.FindAllStringIndex(out, -1)
		if len(matches) == 0 {
			continue
		}
		stats[r.category] = len(matches)
		out = r.re.ReplaceAllString(out, r.replacement)
	}
	if len(stats) == 0 {
		return out, nil
	}
	return out, stats
}

// SanitizeForIngestion обеспечивает fail-closed обнаружение секретов и маскирует PII.
func (s *Scanner) SanitizeForIngestion(text string) (string, []SecretFinding) {
	if findings := s.DetectSecrets(text); len(findings) > 0 {
		return "", findings
	}
	return RedactPII(text), nil
}
