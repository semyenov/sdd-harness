// Package harness реализует движок SDD-политик, редактирование секретов и PII,
// материализацию контекста worktree, фиксацию происхождения файлов и детерминированные Stop-гейты.
package harness

import "github.com/sdd-harness/sdd-harness/internal/security"

// SecretFinding описывает обнаруженный секрет без раскрытия его значения.
type SecretFinding = security.SecretFinding

// Scanner обнаруживает секреты (в режиме fail-closed) и детерминированно маскирует российские PII.
type Scanner = security.Scanner

// NewScanner инициализирует Scanner на базе стандартных правил gitleaks.
func NewScanner() (*Scanner, error) {
	return security.NewScanner()
}

// RedactPII заменяет российские персональные идентификаторы и контактные данные на стабильные заглушки.
func RedactPII(text string) string {
	return security.RedactPII(text)
}
