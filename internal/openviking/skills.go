package openviking

import (
	"context"
	"fmt"
	"strings"

	ovsdk "github.com/volcengine/OpenViking/sdk/go"
)

const skillsRootURI = "viking://agent/skills"

// ValidateSkillName проверяет безопасное имя скилла (1..64 символов, [a-zA-Z0-9._-], без "..").
func ValidateSkillName(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 64 || strings.Contains(s, "..") || s == "." {
		return "", fmt.Errorf("%w: invalid skill name", ErrInvalidURI)
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			continue
		}
		return "", fmt.Errorf("%w: invalid character in skill name", ErrInvalidURI)
	}
	return s, nil
}

// ListSkills возвращает список установленных скиллов OpenViking.
func (c *Client) ListSkills(ctx context.Context) ([]SkillSummary, error) {
	if c.baseURL == "" || c.sdk == nil {
		return nil, nil
	}
	raw, err := doSDKCall(c, ctx, "list_skills", skillsRootURI, c.readTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		return sdk.ListSkills(opCtx, &ovsdk.ListSkillsOptions{TargetURI: skillsRootURI})
	})
	if err != nil {
		return nil, err
	}
	return parseSkillSummaries(raw), nil
}

// FindSkills выполняет семантический поиск скиллов OpenViking.
func (c *Client) FindSkills(ctx context.Context, query string, limit int) ([]SkillSummary, error) {
	if c.baseURL == "" || c.sdk == nil || strings.TrimSpace(query) == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 25 {
		limit = 10
	}
	raw, err := doSDKCall(c, ctx, "find_skills", skillsRootURI, c.readTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		return sdk.FindSkills(opCtx, strings.TrimSpace(query), &ovsdk.FindSkillsOptions{Limit: limit, TargetURI: skillsRootURI})
	})
	if err != nil {
		return nil, err
	}
	return parseSkillSummaries(raw), nil
}

// GetSkill возвращает детали скилла по его имени.
func (c *Client) GetSkill(ctx context.Context, name string) (map[string]any, error) {
	clean, err := ValidateSkillName(name)
	if err != nil {
		return nil, err
	}
	if c.baseURL == "" || c.sdk == nil {
		return map[string]any{"name": clean}, nil
	}
	raw, err := doSDKCall(c, ctx, "get_skill", skillsRootURI+"/"+clean, c.readTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		return sdk.GetSkill(opCtx, clean, &ovsdk.GetSkillOptions{TargetURI: skillsRootURI})
	})
	if err != nil {
		return nil, err
	}
	if raw == nil {
		return map[string]any{}, nil
	}
	return raw, nil
}

// ValidateSkill проверяет корректность Markdown-документа скилла на сервере OpenViking.
func (c *Client) ValidateSkill(ctx context.Context, markdown string) (*SkillValidation, error) {
	if c.baseURL == "" || c.sdk == nil {
		return &SkillValidation{Valid: strings.TrimSpace(markdown) != ""}, nil
	}
	raw, err := doSDKCall(c, ctx, "validate_skill", skillsRootURI, c.readTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		return sdk.ValidateSkill(opCtx, markdown, &ovsdk.ValidateSkillOptions{TargetURI: skillsRootURI})
	})
	if err != nil {
		return nil, err
	}
	res := &SkillValidation{Valid: true}
	if v, ok := extractHealthBool(raw, "valid", "ok", "is_valid"); ok {
		res.Valid = v
	}
	if arr, ok := raw["errors"].([]any); ok {
		for _, item := range arr {
			if s, ok := item.(string); ok {
				res.Errors = append(res.Errors, sanitizeSafeCode(s, "validation_error"))
			}
		}
		if len(res.Errors) > 0 {
			res.Valid = false
		}
	}
	return res, nil
}

// UpdateSkill обновляет существующий или новый скилл в viking://agent/skills с retry на 409 path_busy.
func (c *Client) UpdateSkill(ctx context.Context, name, markdown string) error {
	clean, err := ValidateSkillName(name)
	if err != nil {
		return err
	}
	if c.baseURL == "" || c.sdk == nil {
		return nil
	}
	_, err = doSDKWriteRetry(c, ctx, "update_skill", skillsRootURI+"/"+clean, c.writeTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		return sdk.UpdateSkill(opCtx, clean, markdown, &ovsdk.UpdateSkillOptions{Wait: false, TargetURI: skillsRootURI})
	})
	return err
}

// DeleteSkill удаляет скилл из viking://agent/skills (404 трактуется идемпотентно как nil).
func (c *Client) DeleteSkill(ctx context.Context, name string) error {
	clean, err := ValidateSkillName(name)
	if err != nil {
		return err
	}
	if c.baseURL == "" || c.sdk == nil {
		return nil
	}
	_, err = doSDKWriteRetry(c, ctx, "delete_skill", skillsRootURI+"/"+clean, c.writeTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		res, callErr := sdk.DeleteSkill(opCtx, clean, &ovsdk.DeleteSkillOptions{TargetURI: skillsRootURI})
		if isNotFoundErr(callErr) {
			return nil, nil
		}
		return res, callErr
	})
	return err
}

func parseSkillSummaries(raw map[string]any) []SkillSummary {
	if len(raw) == 0 {
		return nil
	}
	var list []any
	for _, k := range []string{"skills", "items", "results", "resources"} {
		if arr, ok := raw[k].([]any); ok {
			list = arr
			break
		}
	}
	out := make([]SkillSummary, 0, len(list))
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		s := SkillSummary{
			Name:        sanitizeErrorToken(firstNonEmptyString(m, "name", "skill_name", "id")),
			URI:         sanitizeResourceDisplay(firstNonEmptyString(m, "uri")),
			Description: sanitizeErrorToken(firstNonEmptyString(m, "description", "abstract")),
		}
		if sc, ok := m["score"].(float64); ok {
			s.Score = sc
		}
		if s.Name != "" || s.URI != "" {
			out = append(out, s)
		}
	}
	return out
}

var _ SkillManager = (*Client)(nil)
