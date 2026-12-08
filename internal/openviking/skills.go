package openviking

import (
	"context"
	"fmt"
	"strings"

	ovsdk "github.com/volcengine/OpenViking/sdk/go"
)

const skillsRootURI = "viking://agent/skills"

// SkillSummary представляет компактную метаинформацию о скилле в OpenViking.
type SkillSummary struct {
	Name        string  `json:"name"`
	URI         string  `json:"uri,omitempty"`
	Description string  `json:"description,omitempty"`
	Score       float64 `json:"score,omitempty"`
}

// SkillValidation отражает результат валидации документа SKILL.md на сервере OpenViking.
type SkillValidation struct {
	Valid  bool     `json:"valid"`
	Errors []string `json:"errors,omitempty"`
}

// SkillManager предоставляет полный жизненный цикл скиллов под viking://agent/skills.
type SkillManager interface {
	ListSkills(ctx context.Context) ([]SkillSummary, error)
	FindSkills(ctx context.Context, query string, limit int) ([]SkillSummary, error)
	GetSkill(ctx context.Context, name string) (map[string]any, error)
	ValidateSkill(ctx context.Context, markdown string) (*SkillValidation, error)
	UpdateSkill(ctx context.Context, name, markdown string) error
	DeleteSkill(ctx context.Context, name string) error
}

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
	if !c.breaker.allow() {
		return nil, fmt.Errorf("openviking list_skills: %w (circuit open)", ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	raw, err := c.sdkFor(opCtx).ListSkills(opCtx, &ovsdk.ListSkillsOptions{
		TargetURI: skillsRootURI,
	})
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return nil, wrapSanitizedError("list_skills", skillsRootURI, err)
	}
	c.breaker.recordSuccess()
	return parseSkillSummaries(raw), nil
}

// FindSkills выполняет семантический поиск скиллов OpenViking.
func (c *Client) FindSkills(ctx context.Context, query string, limit int) ([]SkillSummary, error) {
	if c.baseURL == "" || c.sdk == nil || strings.TrimSpace(query) == "" {
		return nil, nil
	}
	if !c.breaker.allow() {
		return nil, fmt.Errorf("openviking find_skills: %w (circuit open)", ErrUnavailable)
	}
	if limit <= 0 || limit > 25 {
		limit = 10
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	raw, err := c.sdkFor(opCtx).FindSkills(opCtx, strings.TrimSpace(query), &ovsdk.FindSkillsOptions{
		Limit:     limit,
		TargetURI: skillsRootURI,
	})
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return nil, wrapSanitizedError("find_skills", skillsRootURI, err)
	}
	c.breaker.recordSuccess()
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
	if !c.breaker.allow() {
		return nil, fmt.Errorf("openviking get_skill %s: %w (circuit open)", clean, ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	raw, err := c.sdkFor(opCtx).GetSkill(opCtx, clean, &ovsdk.GetSkillOptions{
		TargetURI: skillsRootURI,
	})
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return nil, wrapSanitizedError("get_skill", skillsRootURI+"/"+clean, err)
	}
	c.breaker.recordSuccess()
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
	if !c.breaker.allow() {
		return nil, fmt.Errorf("openviking validate_skill: %w (circuit open)", ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.readTimeout)
	defer cancel()

	raw, err := c.sdkFor(opCtx).ValidateSkill(opCtx, markdown, &ovsdk.ValidateSkillOptions{
		TargetURI: skillsRootURI,
	})
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return nil, wrapSanitizedError("validate_skill", skillsRootURI, err)
	}
	c.breaker.recordSuccess()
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
	if !c.breaker.allow() {
		return fmt.Errorf("openviking update_skill %s: %w (circuit open)", clean, ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.writeTimeout)
	defer cancel()

	sdk := c.sdkFor(opCtx)
	err = doWithPathBusyRetry(opCtx, c.retryBaseDelay, 4, func() error {
		_, callErr := sdk.UpdateSkill(opCtx, clean, markdown, &ovsdk.UpdateSkillOptions{
			Wait:      false,
			TargetURI: skillsRootURI,
		})
		return callErr
	})
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return wrapSanitizedError("update_skill", skillsRootURI+"/"+clean, err)
	}
	c.breaker.recordSuccess()
	return nil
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
	if !c.breaker.allow() {
		return fmt.Errorf("openviking delete_skill %s: %w (circuit open)", clean, ErrUnavailable)
	}
	opCtx, cancel := withOpTimeout(ctx, c.writeTimeout)
	defer cancel()

	sdk := c.sdkFor(opCtx)
	err = doWithPathBusyRetry(opCtx, c.retryBaseDelay, 4, func() error {
		_, callErr := sdk.DeleteSkill(opCtx, clean, &ovsdk.DeleteSkillOptions{
			TargetURI: skillsRootURI,
		})
		if isNotFoundErr(callErr) {
			return nil
		}
		return callErr
	})
	if err != nil {
		if shouldRecordBreakerFailure(err) {
			c.breaker.recordFailure()
		} else {
			c.breaker.releaseProbe()
		}
		return wrapSanitizedError("delete_skill", skillsRootURI+"/"+clean, err)
	}
	c.breaker.recordSuccess()
	return nil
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
