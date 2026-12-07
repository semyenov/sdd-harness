package openviking

import (
	"errors"
	"fmt"
	"strings"
)

// ErrForbiddenURI возвращается при попытке обратиться к запрещенному или некорректному viking:// URI.
var ErrForbiddenURI = errors.New("forbidden or invalid viking URI")

// ValidateResourceURI проверяет, что URI строго находится внутри viking://resources.
func ValidateResourceURI(raw string) (string, error) {
	clean, err := normalizeAndCheckURI(raw)
	if err != nil {
		return "", err
	}
	if clean == "viking://resources" || strings.HasPrefix(clean, "viking://resources/") {
		return clean, nil
	}
	return "", fmt.Errorf("%w: %q must be under viking://resources", ErrForbiddenURI, raw)
}

func normalizeAndCheckURI(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "viking://") {
		return "", fmt.Errorf("%w: missing viking:// scheme", ErrForbiddenURI)
	}
	if strings.ContainsAny(s, "\\\x00\r\n%?#") {
		return "", fmt.Errorf("%w: invalid characters", ErrForbiddenURI)
	}
	rest := strings.TrimPrefix(s, "viking://")
	rest = strings.TrimRight(rest, "/")
	if rest == "" {
		return "", fmt.Errorf("%w: root viking:// is not allowed", ErrForbiddenURI)
	}
	parts := strings.Split(rest, "/")
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("%w: path traversal or empty segment", ErrForbiddenURI)
		}
	}
	return "viking://" + strings.Join(parts, "/"), nil
}
