package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/jobs"
	"github.com/sdd-harness/sdd-harness/internal/service"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type taskContinuityInput struct {
	ID string `path:"id" doc:"Task UUID, ticket key, or change slug"`
}

type taskContinuityOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         service.TaskContinuitySummary
}

type taskSyncIndexBody struct {
	Queued         bool                          `json:"queued"`
	RetryTriggered bool                          `json:"retry_triggered"`
	AlreadyIndexed bool                          `json:"already_indexed"`
	SourceName     string                        `json:"source_name,omitempty"`
	RetryError     string                        `json:"retry_error,omitempty"`
	Continuity     service.TaskContinuitySummary `json:"continuity"`
}

type taskSyncIndexOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         taskSyncIndexBody
}

func registerTaskContinuityRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "get-task-continuity",
		Method:      http.MethodGet,
		Path:        "/api/v1/tasks/{id}/continuity",
		Summary:     "Compute read-time task continuity summary and 3 verifiable completion facts",
		Tags:        []string{"tasks"},
	}, func(ctx context.Context, input *taskContinuityInput) (*taskContinuityOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		task, err := resolveTaskForContinuity(ctx, deps.Repo, input.ID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("task not found")
			}
			return nil, huma.Error500InternalServerError("failed to resolve task", err)
		}
		summary, err := service.NewTaskContinuityService(deps.Repo).BuildSummary(ctx, task.ID, actor.ID, actor.Role == contracts.RoleAdmin)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("task not found")
			}
			return nil, huma.Error500InternalServerError("failed to compute task continuity", err)
		}
		return &taskContinuityOutput{
			CacheControl: "no-store",
			Body:         *summary,
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "sync-task-index",
		Method:      http.MethodPost,
		Path:        "/api/v1/tasks/{id}/sync-index",
		Summary:     "Idempotently retry source synchronization or search indexing for a task's bound spec",
		Tags:        []string{"tasks"},
	}, func(ctx context.Context, input *taskContinuityInput) (*taskSyncIndexOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		if actor.Role == contracts.RoleViewer {
			return nil, huma.Error403Forbidden("viewer role cannot trigger index sync")
		}
		task, err := resolveTaskForContinuity(ctx, deps.Repo, input.ID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("task not found")
			}
			return nil, huma.Error500InternalServerError("failed to resolve task", err)
		}
		body, statusErr := retryTaskSearchIndex(ctx, deps, task.ID, actor.ID, actor.Role == contracts.RoleAdmin)
		if statusErr != nil {
			return nil, statusErr
		}
		return &taskSyncIndexOutput{
			CacheControl: "no-store",
			Body:         body,
		}, nil
	})
}

func registerTaskContinuityUIRoutes(r chi.Router, deps Dependencies) {
	r.Post("/tasks/{task_id}/sync-index", func(w http.ResponseWriter, req *http.Request) {
		res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
		if err != nil || res == nil || res.Actor == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if res.AuthMode != "cookie" || res.Session == nil {
			http.Error(w, "human browser cookie session required", http.StatusForbidden)
			return
		}
		if res.Actor.Role == contracts.RoleViewer {
			http.Error(w, "viewer role cannot trigger index sync", http.StatusForbidden)
			return
		}
		req.Body = http.MaxBytesReader(w, req.Body, 16*1024)
		if err := req.ParseForm(); err != nil {
			http.Error(w, "invalid form payload", http.StatusBadRequest)
			return
		}
		if !constantTimeEqual(strings.TrimSpace(req.PostFormValue("csrf_token")), res.Session.CSRFToken) {
			http.Error(w, "invalid csrf token", http.StatusForbidden)
			return
		}
		task, err := resolveTaskForContinuity(req.Context(), deps.Repo, chi.URLParam(req, "task_id"))
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				http.Error(w, "task not found", http.StatusNotFound)
				return
			}
			http.Error(w, "failed to resolve task", http.StatusInternalServerError)
			return
		}
		if _, err := retryTaskSearchIndex(req.Context(), deps, task.ID, res.Actor.ID, res.Actor.Role == contracts.RoleAdmin); err != nil {
			if statusErr, ok := errors.AsType[huma.StatusError](err); ok {
				http.Error(w, statusErr.Error(), statusErr.GetStatus())
				return
			}
			http.Error(w, "retry sync failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, req, resolveTaskCanonicalURLWithFallback(req.Context(), deps.Repo, task)+"#completion-facts", http.StatusSeeOther)
	})
}

func resolveTaskForContinuity(ctx context.Context, repo store.Repository, rawID string) (*contracts.Task, error) {
	q := strings.TrimSpace(rawID)
	if q == "" {
		return nil, store.ErrNotFound
	}
	if parsed, err := uuid.Parse(q); err == nil {
		return repo.GetTask(ctx, parsed.String())
	}
	tasks, err := repo.ListTasks(ctx, store.TaskFilter{Query: q, Limit: 50})
	if err != nil {
		return nil, err
	}
	for i := range tasks {
		if strings.EqualFold(strings.TrimSpace(tasks[i].TicketKey), q) || strings.EqualFold(strings.TrimSpace(tasks[i].ChangeSlug), q) {
			cp := tasks[i]
			return &cp, nil
		}
	}
	return nil, store.ErrNotFound
}

func retryTaskSearchIndex(ctx context.Context, deps Dependencies, taskID, viewerID string, viewerAdmin bool) (taskSyncIndexBody, error) {
	svc := service.NewTaskContinuityService(deps.Repo)
	summary, err := svc.BuildSummary(ctx, taskID, viewerID, viewerAdmin)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return taskSyncIndexBody{}, huma.Error404NotFound("task not found")
		}
		return taskSyncIndexBody{}, huma.Error500InternalServerError("failed to compute task continuity", err)
	}

	facts := summary.CompletionFacts
	if facts.SearchIndex.Status == service.FactStatusConfirmed {
		return taskSyncIndexBody{
			AlreadyIndexed: true,
			SourceName:     facts.RetrySourceName,
			Continuity:     *summary,
		}, nil
	}
	if facts.HubSpecPublication.Status == service.FactStatusMissing {
		return taskSyncIndexBody{
			Continuity: *summary,
		}, nil
	}

	out := taskSyncIndexBody{
		SourceName: facts.RetrySourceName,
	}

	// Path 1: Reuse existing named Git source sync (enqueue or direct RunSourceSyncByName).
	if strings.TrimSpace(facts.RetrySourceName) != "" {
		out.RetryTriggered = true
		enqueue := deps.Enqueue
		if enqueue == nil {
			enqueue = func(c context.Context, name string) error {
				return jobs.RunSourceSyncByName(c, deps.Repo, deps.OV, deps.Scanner, name)
			}
		}
		if err := enqueue(ctx, facts.RetrySourceName); err != nil {
			out.RetryError = sanitizeRetryError(err)
		} else {
			out.Queued = true
		}
	} else if matID := strings.TrimSpace(facts.HubSpecPublication.MaterialID); matID != "" {
		// Path 2: Single-material governed republish when no separate Git source is registered.
		if deps.Scanner == nil {
			return taskSyncIndexBody{}, huma.Error503ServiceUnavailable("secret scanner unavailable; index retry rejected fail-closed")
		}
		mat, mErr := deps.Repo.GetMaterial(ctx, matID)
		if mErr != nil {
			if errors.Is(mErr, store.ErrNotFound) {
				out.RetryError = "spec material not found in Hub"
			} else {
				return taskSyncIndexBody{}, huma.Error500InternalServerError("failed to load spec material", mErr)
			}
		} else if mat != nil {
			cleanTitle, titleFindings := deps.Scanner.SanitizeForIngestion(mat.Title)
			if len(titleFindings) > 0 {
				return taskSyncIndexBody{}, huma.Error422UnprocessableEntity("index retry blocked: secret detected in material title")
			}
			cleanBody, bodyFindings := deps.Scanner.SanitizeForIngestion(mat.BodyText)
			if len(bodyFindings) > 0 {
				return taskSyncIndexBody{}, huma.Error422UnprocessableEntity("index retry blocked: secret detected in material body")
			}
			out.RetryTriggered = true
			if deps.OV == nil {
				out.RetryError = "openviking publisher unavailable"
			} else {
				targetSHA := strings.TrimSpace(facts.HubSpecPublication.SHA256)
				putErr := deps.OV.PutResource(ctx, mat.VikingURI, cleanTitle, cleanBody, mat.Provenance)
				// Update matching pending publication intent strictly for the exact URI + target SHA.
				if intents, iErr := deps.Repo.ListPendingPublicationIntents(ctx, 200); iErr == nil {
					for _, it := range intents {
						if it.VikingURI != mat.VikingURI || it.MaterialID != mat.ID {
							continue
						}
						if targetSHA != "" && !strings.EqualFold(it.BlobSHA256, targetSHA) {
							continue
						}
						if putErr != nil {
							_ = deps.Repo.MarkPublicationIntentResult(ctx, it.ID, store.PublicationDegraded, sanitizeRetryError(putErr))
						} else {
							_ = deps.Repo.MarkPublicationIntentResult(ctx, it.ID, store.PublicationConfirmed, "")
						}
					}
				}
				if putErr != nil {
					out.RetryError = sanitizeRetryError(putErr)
				} else {
					out.Queued = true
				}
			}
		}
	}

	updated, err := svc.BuildSummary(ctx, taskID, viewerID, viewerAdmin)
	if err != nil {
		return taskSyncIndexBody{}, huma.Error500InternalServerError("failed to refresh task continuity", err)
	}
	out.Continuity = *updated
	return out, nil
}

func sanitizeRetryError(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Error())
	fields := strings.Fields(msg)
	for i, f := range fields {
		lower := strings.ToLower(f)
		switch {
		case strings.Contains(f, "://"):
			fields[i] = stripURLUserinfo(f)
		case strings.HasPrefix(lower, "token=") || strings.HasPrefix(lower, "password=") || strings.HasPrefix(lower, "secret="):
			fields[i] = "[REDACTED]"
		case lower == "bearer" && i+1 < len(fields):
			fields[i+1] = "[REDACTED]"
		}
	}
	msg = strings.Join(fields, " ")
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return msg
}
