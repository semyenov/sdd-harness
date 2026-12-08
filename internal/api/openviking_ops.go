package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type OpenVikingStatusInput struct {
	IncludeTasks bool `query:"include_tasks" default:"false" doc:"Включить список последних фоновых задач OpenViking"`
	TaskLimit    int  `query:"task_limit" default:"10" minimum:"1" maximum:"20" doc:"Максимум возвращаемых задач (1..20)"`
}

type OpenVikingStatusBody struct {
	Configured        bool                     `json:"configured"`
	ObserverSupported bool                     `json:"observer_supported"`
	Healthy           bool                     `json:"healthy"`
	ModelsOK          *bool                    `json:"models_ok,omitempty"`
	VikingDBOK        *bool                    `json:"vikingdb_ok,omitempty"`
	QueuePending      int                      `json:"queue_pending"`
	QueueErrors       int                      `json:"queue_errors"`
	DegradedReason    string                   `json:"degraded_reason,omitempty"`
	RecentTasks       []openviking.TaskSummary `json:"recent_tasks,omitempty"`
	CheckedAt         time.Time                `json:"checked_at"`
}

type OpenVikingStatusOutput struct {
	Body OpenVikingStatusBody
}

type OpenVikingConsistencyInput struct {
	URI string `query:"uri" default:"viking://resources" doc:"URI под viking://resources для проверки консистентности"`
}

type OpenVikingConsistencyOutput struct {
	Body openviking.ConsistencyReport
}

type OpenVikingReindexInput struct {
	Body struct {
		URI       string `json:"uri,omitempty" doc:"Целевой URI под viking://resources (по умолчанию viking://resources)"`
		Mode      string `json:"mode,omitempty" doc:"Режим переиндексации: full, incremental или vector"`
		Force     bool   `json:"force,omitempty" doc:"Принудительная переиндексация"`
		Recursive *bool  `json:"recursive,omitempty" doc:"Рекурсивная переиндексация поддерева (по умолчанию true)"`
		Wait      bool   `json:"wait,omitempty" doc:"Дождаться синхронного завершения"`
	}
}

type OpenVikingReindexOutput struct {
	Body openviking.ReindexResult
}

func registerOpenVikingOpsRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "openviking-status",
		Method:      http.MethodGet,
		Path:        "/api/v1/openviking/status",
		Summary:     "Read-only OpenViking observer diagnostics (models, VikingDB, queue, optional tasks)",
	}, func(ctx context.Context, in *OpenVikingStatusInput) (*OpenVikingStatusOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		now := time.Now().UTC()
		if deps.OV == nil {
			return &OpenVikingStatusOutput{Body: OpenVikingStatusBody{
				Configured:        false,
				ObserverSupported: false,
				Healthy:           false,
				DegradedReason:    "openviking_not_configured",
				CheckedAt:         now,
			}}, nil
		}
		obs, ok := deps.OV.(openviking.Observer)
		if !ok {
			ovHealthy := deps.OV.Health(ctx) == nil
			reason := ""
			if !ovHealthy {
				reason = "openviking_unavailable"
			}
			return &OpenVikingStatusOutput{Body: OpenVikingStatusBody{
				Configured:        true,
				ObserverSupported: false,
				Healthy:           ovHealthy,
				DegradedReason:    reason,
				CheckedAt:         now,
			}}, nil
		}

		st, err := obs.Status(ctx)
		if err != nil {
			return &OpenVikingStatusOutput{Body: OpenVikingStatusBody{
				Configured:        true,
				ObserverSupported: true,
				Healthy:           false,
				DegradedReason:    sanitizeOVReason(err),
				CheckedAt:         now,
			}}, nil
		}
		if st == nil {
			st = &openviking.ObserverStatus{}
		}
		body := OpenVikingStatusBody{
			Configured:        true,
			ObserverSupported: true,
			Healthy:           st.Healthy,
			ModelsOK:          st.ModelsOK,
			VikingDBOK:        st.VikingDBOK,
			QueuePending:      st.QueuePending,
			QueueErrors:       st.QueueErrors,
			DegradedReason:    st.DegradedReason,
			CheckedAt:         now,
		}
		if in.IncludeTasks {
			limit := in.TaskLimit
			if limit <= 0 {
				limit = 10
			}
			if limit > 20 {
				limit = 20
			}
			if tasks, tErr := obs.ListTasks(ctx, openviking.TaskFilter{Limit: limit}); tErr == nil {
				if len(tasks) > limit {
					tasks = tasks[:limit]
				}
				body.RecentTasks = tasks
			} else if body.DegradedReason == "" {
				body.DegradedReason = "tasks_unavailable"
			} else {
				body.DegradedReason += "; tasks_unavailable"
			}
		}
		return &OpenVikingStatusOutput{Body: body}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "openviking-consistency",
		Method:      http.MethodGet,
		Path:        "/api/v1/openviking/consistency",
		Summary:     "Check OpenViking filesystem and vector index consistency under viking://resources",
	}, func(ctx context.Context, in *OpenVikingConsistencyInput) (*OpenVikingConsistencyOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		rawURI := strings.TrimSpace(in.URI)
		if rawURI == "" {
			rawURI = "viking://resources"
		}
		cleanURI, err := openviking.ValidateResourceURI(rawURI)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid viking resource uri")
		}
		if deps.OV == nil {
			return nil, huma.Error503ServiceUnavailable("openviking unavailable")
		}
		cm, ok := deps.OV.(openviking.ConsistencyManager)
		if !ok {
			return nil, huma.Error503ServiceUnavailable("openviking consistency check unsupported")
		}
		rep, err := cm.CheckConsistency(ctx, cleanURI)
		if err != nil {
			if errors.Is(err, openviking.ErrInvalidURI) {
				return nil, huma.Error400BadRequest("invalid viking resource uri")
			}
			return nil, huma.Error502BadGateway("openviking consistency check failed")
		}
		if rep == nil {
			rep = &openviking.ConsistencyReport{URI: cleanURI, Consistent: true}
		}
		return &OpenVikingConsistencyOutput{Body: *rep}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "openviking-reindex",
		Method:      http.MethodPost,
		Path:        "/api/v1/openviking/reindex",
		Summary:     "Trigger OpenViking subtree reindex under viking://resources (admin only)",
	}, func(ctx context.Context, in *OpenVikingReindexInput) (*OpenVikingReindexOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		if actor.Role != contracts.RoleAdmin {
			return nil, huma.Error403Forbidden("admin role required")
		}
		if executorFromCtx(ctx).Kind == contracts.ExecutorAgent {
			return nil, huma.Error403Forbidden("agent executor cannot trigger openviking reindex")
		}
		rawURI := strings.TrimSpace(in.Body.URI)
		if rawURI == "" {
			rawURI = "viking://resources"
		}
		cleanURI, err := openviking.ValidateResourceURI(rawURI)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid viking resource uri")
		}
		mode, err := openviking.ValidateReindexMode(in.Body.Mode)
		if err != nil {
			return nil, huma.Error400BadRequest("unsupported reindex mode")
		}
		if deps.OV == nil {
			return nil, huma.Error503ServiceUnavailable("openviking unavailable")
		}
		cm, ok := deps.OV.(openviking.ConsistencyManager)
		if !ok {
			return nil, huma.Error503ServiceUnavailable("openviking reindex unsupported")
		}
		recursive := true
		if in.Body.Recursive != nil {
			recursive = *in.Body.Recursive
		}
		sysCtx := openviking.WithSystemPublisher(ctx)
		res, err := cm.Reindex(sysCtx, cleanURI, openviking.ReindexOptions{
			Mode:      mode,
			Force:     in.Body.Force,
			Recursive: &recursive,
			Wait:      in.Body.Wait,
		})
		if err != nil {
			if errors.Is(err, openviking.ErrInvalidURI) {
				return nil, huma.Error400BadRequest("invalid viking resource uri")
			}
			return nil, huma.Error502BadGateway("openviking reindex failed")
		}

		if res == nil {
			res = &openviking.ReindexResult{URI: cleanURI, Status: "accepted"}
		}
		auditAgent, auditSession := auditAgentAndSession(ctx)
		_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
			OccurredAt: time.Now().UTC(),
			ActorID:    actor.ID,
			AgentKind:  auditAgent,
			SessionID:  auditSession,
			Phase:      contracts.PhaseSpec,
			HookEvent:  "openviking.reindex",
			Decision:   "allow",
			Audience:   store.AudienceTeam,
			Reason:     fmt.Sprintf("uri=%s task_id=%s status=%s", res.URI, res.TaskID, res.Status),
		}})
		return &OpenVikingReindexOutput{Body: *res}, nil
	})

	registerOpenVikingSkillRoutes(api, deps)
}

func sanitizeOVReason(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, openviking.ErrUnavailable) {
		return "openviking_unavailable"
	}
	if errors.Is(err, openviking.ErrPathBusy) {
		return "openviking_path_busy"
	}
	return "openviking_observer_error"
}
