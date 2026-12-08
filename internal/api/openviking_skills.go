package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type OpenVikingSkillsListInput struct {
	Query string `query:"q" doc:"Необязательный семантический запрос поиска скиллов"`
	Limit int    `query:"limit" default:"10" minimum:"1" maximum:"25" doc:"Максимум результатов поиска"`
}

type OpenVikingSkillsListOutput struct {
	Body struct {
		Skills []openviking.SkillSummary `json:"skills"`
	}
}

type OpenVikingSkillNameInput struct {
	Name string `path:"name" minLength:"1" maxLength:"64"`
}

type OpenVikingSkillGetOutput struct {
	Body map[string]any
}

type OpenVikingSkillUpdateInput struct {
	Name string `path:"name" minLength:"1" maxLength:"64"`
	Body struct {
		Markdown string `json:"markdown" minLength:"1"`
	}
}

type OpenVikingSkillActionOutput struct {
	Body struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	}
}

func registerOpenVikingSkillRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "openviking-skills-list",
		Method:      http.MethodGet,
		Path:        "/api/v1/openviking/skills",
		Summary:     "List or semantically find OpenViking skills under viking://agent/skills",
	}, func(ctx context.Context, in *OpenVikingSkillsListInput) (*OpenVikingSkillsListOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		if deps.OV == nil {
			return nil, huma.Error503ServiceUnavailable("openviking unavailable")
		}
		sm, ok := deps.OV.(openviking.SkillManager)
		if !ok {
			return nil, huma.Error503ServiceUnavailable("openviking skills unsupported")
		}
		var (
			skills []openviking.SkillSummary
			err    error
		)
		if q := strings.TrimSpace(in.Query); q != "" {
			skills, err = sm.FindSkills(ctx, q, in.Limit)
		} else {
			skills, err = sm.ListSkills(ctx)
		}
		if err != nil {
			return nil, huma.Error502BadGateway("openviking skills query failed")
		}
		out := &OpenVikingSkillsListOutput{}
		out.Body.Skills = skills
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "openviking-skill-get",
		Method:      http.MethodGet,
		Path:        "/api/v1/openviking/skills/{name}",
		Summary:     "Get a single OpenViking skill by name",
	}, func(ctx context.Context, in *OpenVikingSkillNameInput) (*OpenVikingSkillGetOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		name, err := openviking.ValidateSkillName(in.Name)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid skill name")
		}
		if deps.OV == nil {
			return nil, huma.Error503ServiceUnavailable("openviking unavailable")
		}
		sm, ok := deps.OV.(openviking.SkillManager)
		if !ok {
			return nil, huma.Error503ServiceUnavailable("openviking skills unsupported")
		}
		res, err := sm.GetSkill(ctx, name)
		if err != nil {
			if errors.Is(err, openviking.ErrNotFound) {
				return nil, huma.Error404NotFound("skill not found")
			}
			return nil, huma.Error502BadGateway("openviking get skill failed")
		}
		return &OpenVikingSkillGetOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "openviking-skill-update",
		Method:      http.MethodPut,
		Path:        "/api/v1/openviking/skills/{name}",
		Summary:     "Validate, secret-scan (fail-closed), and update an OpenViking skill (human admin only)",
	}, func(ctx context.Context, in *OpenVikingSkillUpdateInput) (*OpenVikingSkillActionOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		if status, msg := requireAdminHumanActor(ctx, actor); status != http.StatusOK {
			return nil, huma.Error403Forbidden(msg)
		}
		name, err := openviking.ValidateSkillName(in.Name)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid skill name")
		}
		if deps.Scanner == nil {
			return nil, huma.Error503ServiceUnavailable("secret scanner unavailable; skill update rejected fail-closed")
		}
		sanitized, findings := deps.Scanner.SanitizeForIngestion(in.Body.Markdown)
		if len(findings) > 0 {
			return nil, huma.Error422UnprocessableEntity("skill update blocked: secret detected in skill content")
		}
		if deps.OV == nil {
			return nil, huma.Error503ServiceUnavailable("openviking unavailable")
		}
		sm, ok := deps.OV.(openviking.SkillManager)
		if !ok {
			return nil, huma.Error503ServiceUnavailable("openviking skills unsupported")
		}
		sysCtx := openviking.WithSystemPublisher(ctx)
		if val, vErr := sm.ValidateSkill(sysCtx, sanitized); vErr != nil {
			return nil, huma.Error502BadGateway("openviking skill validation failed")
		} else if val != nil && !val.Valid {
			return nil, huma.Error422UnprocessableEntity("skill validation rejected by openviking")
		}
		if err := sm.UpdateSkill(sysCtx, name, sanitized); err != nil {
			return nil, huma.Error502BadGateway("openviking skill update failed")
		}
		auditAgent, auditSession := auditAgentAndSession(ctx)
		_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
			OccurredAt: time.Now().UTC(),
			ActorID:    actor.ID,
			AgentKind:  auditAgent,
			SessionID:  auditSession,
			Phase:      contracts.PhaseSpec,
			HookEvent:  "openviking.skill.updated",
			Decision:   "allow",
			Audience:   store.AudienceTeam,
			Reason:     "skill=" + name,
		}})
		out := &OpenVikingSkillActionOutput{}
		out.Body.Name = name
		out.Body.Status = "updated"
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "openviking-skill-delete",
		Method:      http.MethodDelete,
		Path:        "/api/v1/openviking/skills/{name}",
		Summary:     "Delete an OpenViking skill (human admin only)",
	}, func(ctx context.Context, in *OpenVikingSkillNameInput) (*OpenVikingSkillActionOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		if status, msg := requireAdminHumanActor(ctx, actor); status != http.StatusOK {
			return nil, huma.Error403Forbidden(msg)
		}
		name, err := openviking.ValidateSkillName(in.Name)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid skill name")
		}
		if deps.OV == nil {
			return nil, huma.Error503ServiceUnavailable("openviking unavailable")
		}
		sm, ok := deps.OV.(openviking.SkillManager)
		if !ok {
			return nil, huma.Error503ServiceUnavailable("openviking skills unsupported")
		}
		sysCtx := openviking.WithSystemPublisher(ctx)
		if err := sm.DeleteSkill(sysCtx, name); err != nil {
			return nil, huma.Error502BadGateway("openviking skill delete failed")
		}
		auditAgent, auditSession := auditAgentAndSession(ctx)
		_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
			OccurredAt: time.Now().UTC(),
			ActorID:    actor.ID,
			AgentKind:  auditAgent,
			SessionID:  auditSession,
			Phase:      contracts.PhaseSpec,
			HookEvent:  "openviking.skill.deleted",
			Decision:   "allow",
			Audience:   store.AudienceTeam,
			Reason:     "skill=" + name,
		}})
		out := &OpenVikingSkillActionOutput{}
		out.Body.Name = name
		out.Body.Status = "deleted"
		return out, nil
	})
}
