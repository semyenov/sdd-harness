// Package harness implements the SDD policy engine, secret/PII redaction,
// worktree context materialization, file provenance, and deterministic Stop gates.
package harness

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/zricethezav/gitleaks/v8/detect"
)

// SecretFinding describes a detected secret without exposing the secret value.
type SecretFinding struct {
	RuleID      string
	Description string
	Line        int
}

// Scanner detects secrets (fail-closed) and redacts Russian PII deterministically.
type Scanner struct {
	detector *detect.Detector
}

var (
	rePrivateKey     = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)
	reBearerToken    = regexp.MustCompile(`(?i)\b(authorization\s*:\s*bearer|bearer)\s+[A-Za-z0-9._\-]{20,}`)
	reExplicitSecret = regexp.MustCompile(`(?i)\b(api[_-]?key|secret[_-]?key|access[_-]?token|password|passwd|private[_-]?token)\s*[:=]\s*["']?[A-Za-z0-9._\-/+]{12,}["']?`)

	// Russian & standard PII patterns.
	reEmail     = regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`)
	rePhoneRU   = regexp.MustCompile(`(?:\+7|8)[\s\-]?\(?\d{3}\)?[\s\-]?\d{3}[\s\-]?\d{2}[\s\-]?\d{2}\b`)
	reAccount20 = regexp.MustCompile(`\b[43]\d{19}\b`)
	reCard16    = regexp.MustCompile(`\b(?:\d{4}[\s\-]?){3}\d{4}\b`)
	reSNILS     = regexp.MustCompile(`\d{3}-\d{3}-\d{3}\s\d{2}`)
	rePassport  = regexp.MustCompile(`(?i)(?:паспорт|passport)[^\d]{0,12}\d{2}\s?\d{2}[\s№#\-]*\d{6}`)
	reOGRN      = regexp.MustCompile(`(?i)(?:огрн|ogrn)[^\d]{0,8}\d{13,15}`)
	reINN       = regexp.MustCompile(`(?i)(?:инн|inn)[^\d]{0,8}\d{10,12}`)
)

// NewScanner initializes a Scanner backed by gitleaks default rules.
func NewScanner() (*Scanner, error) {
	det, err := detect.NewDetectorDefaultConfig()
	if err != nil {
		return nil, fmt.Errorf("init gitleaks detector: %w", err)
	}
	return &Scanner{detector: det}, nil
}

// DetectSecrets returns all secret rule hits (without raw secret values).
func (s *Scanner) DetectSecrets(text string) []SecretFinding {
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

	if s != nil && s.detector != nil {
		for _, f := range s.detector.DetectString(text) {
			add(f.RuleID, f.Description, f.StartLine)
		}
	}
	if rePrivateKey.MatchString(text) {
		add("pem-private-key", "PEM private key header detected", 0)
	}
	if reBearerToken.MatchString(text) {
		add("bearer-token", "Bearer authorization token detected", 0)
	}
	if reExplicitSecret.MatchString(text) {
		add("generic-secret-assignment", "Explicit secret/password assignment detected", 0)
	}
	return findings
}

// RedactPII replaces Russian personal identifiers and contact details with stable placeholders.
func RedactPII(text string) string {
	out := reAccount20.ReplaceAllString(text, "[REDACTED:ACCOUNT]")
	out = reCard16.ReplaceAllString(out, "[REDACTED:CARD]")
	out = reSNILS.ReplaceAllString(out, "[REDACTED:SNILS]")
	out = rePassport.ReplaceAllString(out, "[REDACTED:PASSPORT]")
	out = reOGRN.ReplaceAllString(out, "[REDACTED:OGRN]")
	out = reINN.ReplaceAllString(out, "[REDACTED:INN]")
	out = reEmail.ReplaceAllString(out, "[REDACTED:EMAIL]")
	out = rePhoneRU.ReplaceAllString(out, "[REDACTED:PHONE]")
	return out
}

// SanitizeForIngestion enforces fail-closed secret detection and masks PII.
func (s *Scanner) SanitizeForIngestion(text string) (string, []SecretFinding) {
	if findings := s.DetectSecrets(text); len(findings) > 0 {
		return "", findings
	}
	return RedactPII(text), nil
}
