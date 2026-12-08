package openviking

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	ovsdk "github.com/volcengine/OpenViking/sdk/go"
)

// ACLAdmin управляет пользователями и правами ACL на поддеревья viking://resources в OpenViking.
type ACLAdmin interface {
	SyncActor(ctx context.Context, account, actorID, ovRole string, active bool) error
	GetACL(ctx context.Context, vikingURI string) (map[string]any, error)
	GrantACL(ctx context.Context, vikingURI, principal, level string) error
	RevokeACL(ctx context.Context, vikingURI, principal string) error
}

// PackManager управляет созданием и восстановлением снапшотов .ovpack в OpenViking.
type PackManager interface {
	BackupOVPack(ctx context.Context, destPath string, includeVectors bool) (string, error)
	RestoreOVPack(ctx context.Context, srcPath, onConflict, vectorMode string) (string, error)
}

// ValidateOVPackFilename проверяет безопасное базовое имя файла *.ovpack без path traversal и слешей.
func ValidateOVPackFilename(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 128 || !strings.HasSuffix(s, ".ovpack") || strings.Contains(s, "..") {
		return "", fmt.Errorf("%w: invalid ovpack filename", ErrInvalidURI)
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			continue
		}
		return "", fmt.Errorf("%w: invalid character in ovpack filename", ErrInvalidURI)
	}
	if s == ".ovpack" {
		return "", fmt.Errorf("%w: empty ovpack basename", ErrInvalidURI)
	}
	return s, nil
}

// ValidateACLLevel проверяет разрешенный уровень доступа ACL OpenViking.
func ValidateACLLevel(level string) (string, error) {
	clean := strings.ToLower(strings.TrimSpace(level))
	switch clean {
	case "read", "write", "manage":
		return clean, nil
	default:
		return "", fmt.Errorf("%w: unsupported acl level", ErrInvalidURI)
	}
}

// SyncActor синхронизирует активного или деактивированного актора с OpenViking Admin API.
func (c *Client) SyncActor(ctx context.Context, account, actorID, ovRole string, active bool) error {
	cleanActor := sanitizeHeaderToken(actorID)
	if cleanActor == "" {
		return fmt.Errorf("%w: invalid actor id", ErrInvalidURI)
	}
	cleanAccount := sanitizeHeaderToken(account)
	if cleanAccount == "" {
		cleanAccount = c.account
	}
	role := strings.ToLower(strings.TrimSpace(ovRole))
	if role != "admin" {
		role = "user"
	}
	if c.baseURL == "" || c.sdk == nil {
		return nil
	}
	if !c.breaker.allow() {
		return fmt.Errorf("openviking sync_actor %s: %w (circuit open)", cleanActor, ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.writeTimeout)
	defer cancel()

	sdk := c.sdkFor(opCtx)
	var err error
	if active {
		_, err = sdk.AdminRegisterUser(opCtx, cleanAccount, cleanActor, role)
		if isAlreadyExistsErr(err) {
			_, err = sdk.AdminSetRole(opCtx, cleanAccount, cleanActor, role)
		}
	} else {
		_, err = sdk.AdminRemoveUser(opCtx, cleanAccount, cleanActor)
		if isNotFoundErr(err) {
			err = nil
		}
	}
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return wrapSanitizedError("sync_actor", cleanActor, err)
	}
	c.breaker.recordSuccess()
	return nil
}

// GetACL возвращает права доступа для URI строго под viking://resources.
func (c *Client) GetACL(ctx context.Context, vikingURI string) (map[string]any, error) {
	cleanURI, err := validateConsistencyURI(vikingURI)
	if err != nil {
		return nil, err
	}
	if c.baseURL == "" || c.sdk == nil {
		return map[string]any{"uri": cleanURI}, nil
	}
	if !c.breaker.allow() {
		return nil, fmt.Errorf("openviking get_acl %s: %w (circuit open)", cleanURI, ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	raw, err := c.sdkFor(opCtx).ACL(opCtx, cleanURI)
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return nil, wrapSanitizedError("get_acl", cleanURI, err)
	}
	c.breaker.recordSuccess()
	if raw == nil {
		return map[string]any{}, nil
	}
	return raw, nil
}

// GrantACL выдает права доступа principal на URI строго под viking://resources.
func (c *Client) GrantACL(ctx context.Context, vikingURI, principal, level string) error {
	cleanURI, err := validateConsistencyURI(vikingURI)
	if err != nil {
		return err
	}
	cleanPrincipal := sanitizeHeaderToken(principal)
	if cleanPrincipal == "" {
		return fmt.Errorf("%w: invalid principal", ErrInvalidURI)
	}
	cleanLevel, err := ValidateACLLevel(level)
	if err != nil {
		return err
	}
	if c.baseURL == "" || c.sdk == nil {
		return nil
	}
	if !c.breaker.allow() {
		return fmt.Errorf("openviking grant_acl %s: %w (circuit open)", cleanURI, ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.writeTimeout)
	defer cancel()

	_, err = c.sdkFor(opCtx).GrantACL(opCtx, cleanURI, cleanPrincipal, cleanLevel)
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return wrapSanitizedError("grant_acl", cleanURI, err)
	}
	c.breaker.recordSuccess()
	return nil
}

// RevokeACL отзывает права доступа principal с URI строго под viking://resources.
func (c *Client) RevokeACL(ctx context.Context, vikingURI, principal string) error {
	cleanURI, err := validateConsistencyURI(vikingURI)
	if err != nil {
		return err
	}
	cleanPrincipal := sanitizeHeaderToken(principal)
	if cleanPrincipal == "" {
		return fmt.Errorf("%w: invalid principal", ErrInvalidURI)
	}
	if c.baseURL == "" || c.sdk == nil {
		return nil
	}
	if !c.breaker.allow() {
		return fmt.Errorf("openviking revoke_acl %s: %w (circuit open)", cleanURI, ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.writeTimeout)
	defer cancel()

	_, err = c.sdkFor(opCtx).RevokeACL(opCtx, cleanURI, cleanPrincipal)
	if isNotFoundErr(err) {
		c.breaker.recordSuccess()
		return nil
	}
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return wrapSanitizedError("revoke_acl", cleanURI, err)
	}
	c.breaker.recordSuccess()
	return nil
}

// BackupOVPack создает снапшот OpenViking в указанный путь .ovpack.
func (c *Client) BackupOVPack(ctx context.Context, destPath string, includeVectors bool) (string, error) {
	if strings.TrimSpace(destPath) == "" {
		return "", fmt.Errorf("%w: empty backup path", ErrInvalidURI)
	}
	if c.baseURL == "" || c.sdk == nil {
		return destPath, nil
	}
	if !c.breaker.allow() {
		return "", fmt.Errorf("openviking backup_ovpack: %w (circuit open)", ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, max(c.writeTimeout, c.waitTimeout))
	defer cancel()

	outPath, err := c.sdkFor(opCtx).BackupOVPack(opCtx, destPath, &ovsdk.PackOptions{
		IncludeVectors: includeVectors,
	})
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return "", wrapSanitizedError("backup_ovpack", destPath, err)
	}
	c.breaker.recordSuccess()
	return outPath, nil
}

// RestoreOVPack восстанавливает снапшот OpenViking из указанного файла .ovpack.
func (c *Client) RestoreOVPack(ctx context.Context, srcPath, onConflict, vectorMode string) (string, error) {
	if strings.TrimSpace(srcPath) == "" {
		return "", fmt.Errorf("%w: empty restore path", ErrInvalidURI)
	}
	if c.baseURL == "" || c.sdk == nil {
		return srcPath, nil
	}
	if !c.breaker.allow() {
		return "", fmt.Errorf("openviking restore_ovpack: %w (circuit open)", ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, max(c.writeTimeout, c.waitTimeout))
	defer cancel()

	res, err := c.sdkFor(opCtx).RestoreOVPack(opCtx, srcPath, &ovsdk.ImportPackOptions{
		OnConflict: strings.TrimSpace(onConflict),
		VectorMode: strings.TrimSpace(vectorMode),
	})
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return "", wrapSanitizedError("restore_ovpack", srcPath, err)
	}
	c.breaker.recordSuccess()
	return res, nil
}

func isAlreadyExistsErr(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *ovsdk.Error
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict {
		return true
	}
	low := strings.ToLower(err.Error())
	return strings.Contains(low, "already_exists") || strings.Contains(low, "already exists")
}

var (
	_ ACLAdmin    = (*Client)(nil)
	_ PackManager = (*Client)(nil)
)
