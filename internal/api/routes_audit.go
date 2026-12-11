package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type RecordAdmissionInput struct {
	Body contracts.Admission
}

type AdmissionOutput struct {
	Body contracts.Admission
}

type ListAdmissionsInput struct {
	SpecID string `query:"spec_id"`
	Limit  int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

type ListAdmissionsOutput struct {
	Body struct {
		Admissions []contracts.Admission `json:"admissions"`
	}
}

type ListAuditInput struct {
	SessionID string `query:"session_id"`
	Decision  string `query:"decision"`
	Limit     int    `query:"limit" default:"100" minimum:"1" maximum:"500"`
}

type ListAuditOutput struct {
	Body struct {
		Events []contracts.AuditEvent `json:"events"`
	}
}

func registerAdmissionAndAuditRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "list-admissions",
		Method:      http.MethodGet,
		Path:        "/api/v1/admissions",
		Summary:     "List recent deterministic Stop-gate admissions ordered newest-first",
	}, func(ctx context.Context, in *ListAdmissionsInput) (*ListAdmissionsOutput, error) {
		items, err := deps.Repo.ListAdmissions(ctx, strings.TrimSpace(in.SpecID), in.Limit)
		if err != nil {
			return nil, huma.Error500InternalServerError("list admissions failed", err)
		}
		out := &ListAdmissionsOutput{}
		out.Body.Admissions = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "record-admission",
		Method:      http.MethodPost,
		Path:        "/api/v1/admissions",
		Summary:     "Record deterministic Stop gate admission bound to (spec_id, spec_sha256, commit_sha)",
	}, func(ctx context.Context, in *RecordAdmissionInput) (*AdmissionOutput, error) {
		a := actorFromCtx(ctx)
		if a == nil {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		adm := in.Body
		adm.ActorID = a.ID
		saved, err := deps.Repo.RecordAdmission(ctx, adm)
		if err != nil {
			return nil, huma.Error500InternalServerError("record admission failed", err)
		}
		_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventAdmissionRecorded,
			EntityID: saved.ID,
			SpecID:   saved.SpecID,
			Summary:  fmt.Sprintf("Admission recorded for %s@%s (passed=%v)", saved.RepoName, saved.CommitSHA[:min(12, len(saved.CommitSHA))], saved.ChecksPassed),
			Payload:  map[string]any{"commit_sha": saved.CommitSHA, "spec_sha256": saved.SpecSHA256, "passed": saved.ChecksPassed},
		})
		return &AdmissionOutput{Body: *saved}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-audit-events",
		Method:      http.MethodGet,
		Path:        "/api/v1/audit",
		Summary:     "List redacted hook audit telemetry ordered newest-first",
	}, func(ctx context.Context, in *ListAuditInput) (*ListAuditOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		items, err := deps.Repo.ListAuditEvents(ctx, store.AuditFilter{
			SessionID:     in.SessionID,
			Decision:      in.Decision,
			ViewerActorID: actor.ID,
			ViewerIsAdmin: actor.Role == contracts.RoleAdmin,
			EnforceACL:    true,
			Limit:         in.Limit,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("list audit events failed", err)
		}
		out := &ListAuditOutput{}
		out.Body.Events = items
		return out, nil
	})

	registerAuditExportRoute(api, deps)
	registerC4TraceRoutes(api, deps)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
