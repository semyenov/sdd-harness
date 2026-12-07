package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

var (
	// ErrLastActiveAdmin возвращается при попытке понизить или деактивировать последнего активного администратора.
	ErrLastActiveAdmin = errors.New("cannot demote or deactivate the last active admin")
	// ErrActorAlreadyExists возвращается при попытке создать актора с уже занятым ID.
	ErrActorAlreadyExists = errors.New("actor already exists")
	// ErrInvalidActor возвращается при некорректных параметрах актора (id, name, role, token_hash).
	ErrInvalidActor = errors.New("invalid actor parameters")

	reValidActorID   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	reValidSHA256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

const actorAdminAdvisoryLockKey int64 = 7324019283

// IsValidActorRole проверяет допустимость роли участника (admin, member, viewer).
func IsValidActorRole(role contracts.Role) bool {
	switch role {
	case contracts.RoleAdmin, contracts.RoleMember, contracts.RoleViewer:
		return true
	default:
		return false
	}
}

// ValidateActorID нормализует и проверяет идентификатор актора по строгому ASCII allowlist.
func ValidateActorID(raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if !reValidActorID.MatchString(id) {
		return "", fmt.Errorf("actor id must match ^[a-z0-9][a-z0-9._-]{0,63}$: %w", ErrInvalidActor)
	}
	return id, nil
}

// ValidateActorName нормализует и проверяет отображаемое имя актора.
func ValidateActorName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		return "", fmt.Errorf("actor name must be 1..120 characters: %w", ErrInvalidActor)
	}
	return name, nil
}

// ValidateTokenHash проверяет корректность SHA-256 hex хеша токена.
func ValidateTokenHash(raw string) (string, error) {
	h := strings.ToLower(strings.TrimSpace(raw))
	if !reValidSHA256Hex.MatchString(h) {
		return "", fmt.Errorf("token hash must be 64 lowercase hex characters: %w", ErrInvalidActor)
	}
	return h, nil
}

// GenerateActorToken генерирует криптографически стойкий bearer-токен (256 бит энтропии)
// и его SHA-256 хеш. Plaintext-токен не сохраняется на стороне сервера.
func GenerateActorToken() (raw string, hash string, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("generate actor token: %w", err)
	}
	raw = "sdd_" + hex.EncodeToString(buf)
	return raw, HashToken(raw), nil
}
