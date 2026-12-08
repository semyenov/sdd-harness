package api

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type OpenVikingACLGetInput struct {
	URI string `query:"uri" default:"viking://resources"`
}

type OpenVikingACLGetOutput struct {
	Body map[string]any
}

type OpenVikingACLSyncOutput struct {
	Body struct {
		Synced   int `json:"synced"`
		Deactive int `json:"deactivated"`
	}
}

type OpenVikingACLGrantInput struct {
	Body struct {
		URI       string `json:"uri" minLength:"1"`
		Principal string `json:"principal" minLength:"1" maxLength:"128"`
		Level     string `json:"level" enum:"read,write,manage"`
	}
}

type OpenVikingACLRevokeInput struct {
	Body struct {
		URI       string `json:"uri" minLength:"1"`
		Principal string `json:"principal" minLength:"1" maxLength:"128"`
	}
}

type OpenVikingBackupInput struct {
	Body struct {
		Filename       string `json:"filename" minLength:"8" maxLength:"128"`
		IncludeVectors bool   `json:"include_vectors,omitempty"`
	}
}

type OpenVikingRestoreInput struct {
	Body struct {
		Filename   string `json:"filename" minLength:"8" maxLength:"128"`
		OnConflict string `json:"on_conflict,omitempty"`
		VectorMode string `json:"vector_mode,omitempty"`
	}
}

type OpenVikingAdminActionOutput struct {
	Body struct {
		Status string `json:"status"`
		Target string `json:"target,omitempty"`
	}
}

func ovpackBackupDir() string {
	if d := strings.TrimSpace(os.Getenv("SDD_OVPACK_DIR")); d != "" {
		return filepath.Clean(d)
	}
	return filepath.Join(os.TempDir(), "sdd-ovpack")
}

func registerOpenVikingACLBackupRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "openviking-acl-get",
		Method:      http.MethodGet,
		Path:        "/api/v1/openviking/acl",
		Summary:     "Read ACL entries for a viking://resources URI",
	}, func(ctx context.Context, in *OpenVikingACLGetInput) (*OpenVikingACLGetOutput, error) {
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
		aclAdmin, ok := deps.OV.(openviking.ACLAdmin)
		if !ok {
			return nil, huma.Error503ServiceUnavailable("openviking acl unsupported")
		}
		res, err := aclAdmin.GetACL(ctx, cleanURI)
		if err != nil {
			return nil, huma.Error502BadGateway("openviking get acl failed")
		}
		return &OpenVikingACLGetOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "openviking-acl-sync-actors",
		Method:      http.MethodPost,
		Path:        "/api/v1/openviking/acl/sync-actors",
		Summary:     "Synchronize /team actors with OpenViking users/roles (human admin only)",
	}, func(ctx context.Context, _ *struct{}) (*OpenVikingACLSyncOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		if status, msg := requireAdminHumanActor(ctx, actor); status != http.StatusOK {
			return nil, huma.Error403Forbidden(msg)
		}
		if deps.OV == nil {
			return nil, huma.Error503ServiceUnavailable("openviking unavailable")
		}
		aclAdmin, ok := deps.OV.(openviking.ACLAdmin)
		if !ok {
			return nil, huma.Error503ServiceUnavailable("openviking acl unsupported")
		}
		actors, err := deps.Repo.ListAllActors(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("list actors failed")
		}
		sysCtx := openviking.WithSystemPublisher(ctx)
		out := &OpenVikingACLSyncOutput{}
		for _, a := range actors {
			ovRole := "user"
			if a.Role == contracts.RoleAdmin {
				ovRole = "admin"
			}
			if err := aclAdmin.SyncActor(sysCtx, "default", a.ID, ovRole, a.Active); err != nil {
				return nil, huma.Error502BadGateway("openviking sync actor failed")
			}
			if a.Active {
				out.Body.Synced++
			} else {
				out.Body.Deactive++
			}
		}
		recordOVAdminAudit(ctx, deps.Repo, actor, "openviking.acl.sync", fmt.Sprintf("synced=%d deactivated=%d", out.Body.Synced, out.Body.Deactive))
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "openviking-acl-grant",
		Method:      http.MethodPost,
		Path:        "/api/v1/openviking/acl/grant",
		Summary:     "Grant OpenViking ACL on viking://resources subtree (human admin only)",
	}, func(ctx context.Context, in *OpenVikingACLGrantInput) (*OpenVikingAdminActionOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		if status, msg := requireAdminHumanActor(ctx, actor); status != http.StatusOK {
			return nil, huma.Error403Forbidden(msg)
		}
		cleanURI, err := openviking.ValidateResourceURI(in.Body.URI)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid viking resource uri")
		}
		level, err := openviking.ValidateACLLevel(in.Body.Level)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid acl level")
		}
		if deps.OV == nil {
			return nil, huma.Error503ServiceUnavailable("openviking unavailable")
		}
		aclAdmin, ok := deps.OV.(openviking.ACLAdmin)
		if !ok {
			return nil, huma.Error503ServiceUnavailable("openviking acl unsupported")
		}
		if err := aclAdmin.GrantACL(openviking.WithSystemPublisher(ctx), cleanURI, in.Body.Principal, level); err != nil {
			return nil, huma.Error502BadGateway("openviking grant acl failed")
		}
		recordOVAdminAudit(ctx, deps.Repo, actor, "openviking.acl.grant", fmt.Sprintf("uri=%s principal=%s level=%s", cleanURI, in.Body.Principal, level))
		out := &OpenVikingAdminActionOutput{}
		out.Body.Status = "granted"
		out.Body.Target = cleanURI
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "openviking-acl-revoke",
		Method:      http.MethodPost,
		Path:        "/api/v1/openviking/acl/revoke",
		Summary:     "Revoke OpenViking ACL on viking://resources subtree (human admin only)",
	}, func(ctx context.Context, in *OpenVikingACLRevokeInput) (*OpenVikingAdminActionOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		if status, msg := requireAdminHumanActor(ctx, actor); status != http.StatusOK {
			return nil, huma.Error403Forbidden(msg)
		}
		cleanURI, err := openviking.ValidateResourceURI(in.Body.URI)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid viking resource uri")
		}
		if deps.OV == nil {
			return nil, huma.Error503ServiceUnavailable("openviking unavailable")
		}
		aclAdmin, ok := deps.OV.(openviking.ACLAdmin)
		if !ok {
			return nil, huma.Error503ServiceUnavailable("openviking acl unsupported")
		}
		if err := aclAdmin.RevokeACL(openviking.WithSystemPublisher(ctx), cleanURI, in.Body.Principal); err != nil {
			return nil, huma.Error502BadGateway("openviking revoke acl failed")
		}
		recordOVAdminAudit(ctx, deps.Repo, actor, "openviking.acl.revoke", fmt.Sprintf("uri=%s principal=%s", cleanURI, in.Body.Principal))
		out := &OpenVikingAdminActionOutput{}
		out.Body.Status = "revoked"
		out.Body.Target = cleanURI
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "openviking-backup",
		Method:      http.MethodPost,
		Path:        "/api/v1/openviking/backup",
		Summary:     "Create an .ovpack backup snapshot in the safe backup directory (human admin only)",
	}, func(ctx context.Context, in *OpenVikingBackupInput) (*OpenVikingAdminActionOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		if status, msg := requireAdminHumanActor(ctx, actor); status != http.StatusOK {
			return nil, huma.Error403Forbidden(msg)
		}
		name, err := openviking.ValidateOVPackFilename(in.Body.Filename)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid ovpack filename")
		}
		if deps.OV == nil {
			return nil, huma.Error503ServiceUnavailable("openviking unavailable")
		}
		pm, ok := deps.OV.(openviking.PackManager)
		if !ok {
			return nil, huma.Error503ServiceUnavailable("openviking backup unsupported")
		}
		dir := ovpackBackupDir()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, huma.Error500InternalServerError("prepare backup directory failed")
		}
		destPath := filepath.Join(dir, name)
		if _, err := pm.BackupOVPack(openviking.WithSystemPublisher(ctx), destPath, in.Body.IncludeVectors); err != nil {
			return nil, huma.Error502BadGateway("openviking backup failed")
		}
		recordOVAdminAudit(ctx, deps.Repo, actor, "openviking.backup", "file="+name)
		out := &OpenVikingAdminActionOutput{}
		out.Body.Status = "backed_up"
		out.Body.Target = name
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "openviking-restore",
		Method:      http.MethodPost,
		Path:        "/api/v1/openviking/restore",
		Summary:     "Restore an .ovpack backup snapshot from the safe backup directory (human admin only)",
	}, func(ctx context.Context, in *OpenVikingRestoreInput) (*OpenVikingAdminActionOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		if status, msg := requireAdminHumanActor(ctx, actor); status != http.StatusOK {
			return nil, huma.Error403Forbidden(msg)
		}
		name, err := openviking.ValidateOVPackFilename(in.Body.Filename)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid ovpack filename")
		}
		if deps.OV == nil {
			return nil, huma.Error503ServiceUnavailable("openviking unavailable")
		}
		pm, ok := deps.OV.(openviking.PackManager)
		if !ok {
			return nil, huma.Error503ServiceUnavailable("openviking restore unsupported")
		}
		srcPath := filepath.Join(ovpackBackupDir(), name)
		if _, err := pm.RestoreOVPack(openviking.WithSystemPublisher(ctx), srcPath, in.Body.OnConflict, in.Body.VectorMode); err != nil {
			return nil, huma.Error502BadGateway("openviking restore failed")
		}
		recordOVAdminAudit(ctx, deps.Repo, actor, "openviking.restore", "file="+name)
		out := &OpenVikingAdminActionOutput{}
		out.Body.Status = "restored"
		out.Body.Target = name
		return out, nil
	})
}

func recordOVAdminAudit(ctx context.Context, repo store.Repository, actor *store.Actor, event, reason string) {
	if repo == nil || actor == nil {
		return
	}
	auditAgent, auditSession := auditAgentAndSession(ctx)
	_ = repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
		OccurredAt: time.Now().UTC(),
		ActorID:    actor.ID,
		AgentKind:  auditAgent,
		SessionID:  auditSession,
		Phase:      contracts.PhaseSpec,
		HookEvent:  event,
		Decision:   "allow",
		Audience:   store.AudienceTeam,
		Reason:     reason,
	}})
}
