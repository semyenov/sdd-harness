package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/backup"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

type BackupListOutput struct {
	Body struct {
		Status  backup.StatusSnapshot `json:"status"`
		Backups []backup.BackupEntry  `json:"backups"`
	}
}

type BackupCreateOutput struct {
	Body struct {
		Manifest     *backup.Manifest `json:"manifest"`
		ManifestPath string           `json:"manifest_path"`
	}
}

type BackupPruneInput struct {
	Body struct {
		KeepLast      int  `json:"keep_last,omitempty"`
		RetentionDays int  `json:"retention_days,omitempty"`
		DryRun        bool `json:"dry_run,omitempty"`
	}
}

type BackupPruneOutput struct {
	Body backup.PruneResult
}

func requireAdminActor(ctx context.Context) error {
	actor := actorFromCtx(ctx)
	if actor == nil {
		return huma.Error401Unauthorized("unauthorized")
	}
	if actor.Role != contracts.RoleAdmin {
		return huma.Error403Forbidden("admin role required for postgres backups")
	}
	return nil
}

func registerBackupRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "list-postgres-backups",
		Method:      http.MethodGet,
		Path:        "/api/v1/backups",
		Summary:     "List PostgreSQL backups managed by ctx-serve (admin only)",
	}, func(ctx context.Context, _ *struct{}) (*BackupListOutput, error) {
		if err := requireAdminActor(ctx); err != nil {
			return nil, err
		}
		if deps.Backups == nil {
			return nil, huma.Error503ServiceUnavailable("postgres backups are not configured on ctx-serve (set BACKUP_DIR)")
		}
		entries, err := deps.Backups.List()
		if err != nil {
			return nil, huma.Error500InternalServerError("list backups failed", err)
		}
		out := &BackupListOutput{}
		out.Body.Status = deps.Backups.Status()
		out.Body.Backups = entries
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-postgres-backup",
		Method:      http.MethodPost,
		Path:        "/api/v1/backups",
		Summary:     "Trigger an immediate PostgreSQL backup on ctx-serve (admin only)",
	}, func(ctx context.Context, _ *struct{}) (*BackupCreateOutput, error) {
		if err := requireAdminActor(ctx); err != nil {
			return nil, err
		}
		if deps.Backups == nil {
			return nil, huma.Error503ServiceUnavailable("postgres backups are not configured on ctx-serve (set BACKUP_DIR)")
		}
		manifest, manifestPath, err := deps.Backups.CreateNow(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("create backup failed", err)
		}
		out := &BackupCreateOutput{}
		out.Body.Manifest = manifest
		out.Body.ManifestPath = manifestPath
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "prune-postgres-backups",
		Method:      http.MethodPost,
		Path:        "/api/v1/backups/prune",
		Summary:     "Prune expired PostgreSQL backups on ctx-serve (admin only)",
	}, func(ctx context.Context, input *BackupPruneInput) (*BackupPruneOutput, error) {
		if err := requireAdminActor(ctx); err != nil {
			return nil, err
		}
		if deps.Backups == nil {
			return nil, huma.Error503ServiceUnavailable("postgres backups are not configured on ctx-serve (set BACKUP_DIR)")
		}
		res, err := deps.Backups.PruneNow(input.Body.KeepLast, input.Body.RetentionDays, input.Body.DryRun)
		if err != nil {
			return nil, huma.Error500InternalServerError("prune backups failed", err)
		}
		return &BackupPruneOutput{Body: *res}, nil
	})
}
