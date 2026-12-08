package openviking

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	ovsdk "github.com/volcengine/OpenViking/sdk/go"
)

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
	_, err := doSDKCall(c, ctx, "sync_actor", cleanActor, c.writeTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		if active {
			res, err := sdk.AdminRegisterUser(opCtx, cleanAccount, cleanActor, role)
			if isAlreadyExistsErr(err) {
				return sdk.AdminSetRole(opCtx, cleanAccount, cleanActor, role)
			}
			return res, err
		}
		res, err := sdk.AdminRemoveUser(opCtx, cleanAccount, cleanActor)
		if isNotFoundErr(err) {
			return nil, nil
		}
		return res, err
	})
	return err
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
	raw, err := doSDKCall(c, ctx, "get_acl", cleanURI, c.readTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		return sdk.ACL(opCtx, cleanURI)
	})
	if err != nil {
		return nil, err
	}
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
	_, err = doSDKCall(c, ctx, "grant_acl", cleanURI, c.writeTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		return sdk.GrantACL(opCtx, cleanURI, cleanPrincipal, cleanLevel)
	})
	return err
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
	_, err = doSDKCall(c, ctx, "revoke_acl", cleanURI, c.writeTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		res, callErr := sdk.RevokeACL(opCtx, cleanURI, cleanPrincipal)
		if isNotFoundErr(callErr) {
			return nil, nil
		}
		return res, callErr
	})
	return err
}

// BackupOVPack создает снапшот OpenViking в указанный путь .ovpack.
func (c *Client) BackupOVPack(ctx context.Context, destPath string, includeVectors bool) (string, error) {
	if strings.TrimSpace(destPath) == "" {
		return "", fmt.Errorf("%w: empty backup path", ErrInvalidURI)
	}
	if c.baseURL == "" || c.sdk == nil {
		return destPath, nil
	}
	return doSDKCall(c, ctx, "backup_ovpack", destPath, max(c.writeTimeout, c.waitTimeout), func(opCtx context.Context, sdk *ovsdk.Client) (string, error) {
		return sdk.BackupOVPack(opCtx, destPath, &ovsdk.PackOptions{IncludeVectors: includeVectors})
	})
}

// RestoreOVPack восстанавливает снапшот OpenViking из указанного файла .ovpack.
func (c *Client) RestoreOVPack(ctx context.Context, srcPath, onConflict, vectorMode string) (string, error) {
	if strings.TrimSpace(srcPath) == "" {
		return "", fmt.Errorf("%w: empty restore path", ErrInvalidURI)
	}
	if c.baseURL == "" || c.sdk == nil {
		return srcPath, nil
	}
	return doSDKCall(c, ctx, "restore_ovpack", srcPath, max(c.writeTimeout, c.waitTimeout), func(opCtx context.Context, sdk *ovsdk.Client) (string, error) {
		return sdk.RestoreOVPack(opCtx, srcPath, &ovsdk.ImportPackOptions{
			OnConflict: strings.TrimSpace(onConflict),
			VectorMode: strings.TrimSpace(vectorMode),
		})
	})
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
