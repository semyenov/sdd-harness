package store

import (
	"fmt"
	"regexp"
	"strings"
)

const defaultTicketKeyPrefix = "SDD"

var reSlugTicketPrefix = regexp.MustCompile(`^([A-Za-z]{2,10}-[0-9]+)(?:-|$)`)

// extractTicketKeyFromSlug извлекает префикс тикета (например "riskint-169-oauth" -> "RISKINT-169").
func extractTicketKeyFromSlug(slug string) string {
	s := strings.TrimSpace(slug)
	if s == "" {
		return ""
	}
	m := reSlugTicketPrefix.FindStringSubmatch(s)
	if len(m) < 2 {
		return ""
	}
	return strings.ToUpper(m[1])
}

func formatDefaultTicketKey(n int64) string {
	return fmt.Sprintf("%s-%d", defaultTicketKeyPrefix, n)
}
