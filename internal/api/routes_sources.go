package api

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/jobs"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type UpsertSourceInput struct {
	Body struct {
		Name    string         `json:"name" minLength:"1"`
		Kind    string         `json:"kind" enum:"git,confluence_dc"`
		Config  map[string]any `json:"config"`
		Enabled *bool          `json:"enabled,omitempty"`
		SyncNow bool           `json:"sync_now,omitempty"`
	}
}

type SourceOutput struct {
	Body store.Source
}

type SyncSourceInput struct {
	Body struct {
		SourceName          string `json:"source_name,omitempty"`
		RepublishOpenViking bool   `json:"republish_openviking,omitempty"`
	}
}

type SyncSourceOutput struct {
	Body struct {
		Queued      bool `json:"queued"`
		Republished int  `json:"republished,omitempty"`
	}
}

type ListSourcesOutput struct {
	Body struct {
		Sources []store.Source `json:"sources"`
	}
}

func registerSourceRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "list-sources",
		Method:      http.MethodGet,
		Path:        "/api/v1/sources",
		Summary:     "List registered Git and Confluence Data Center sources",
	}, func(ctx context.Context, _ *struct{}) (*ListSourcesOutput, error) {
		srcs, err := deps.Repo.ListSources(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("list sources failed", err)
		}
		out := &ListSourcesOutput{}
		sanitized := make([]store.Source, len(srcs))
		for i, src := range srcs {
			sanitized[i] = sanitizeSourceForResponse(src)
		}
		out.Body.Sources = sanitized
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "upsert-source",
		Method:      http.MethodPost,
		Path:        "/api/v1/sources",
		Summary:     "Register or update a Git or Confluence Data Center source (admin only)",
	}, func(ctx context.Context, in *UpsertSourceInput) (*SourceOutput, error) {
		a := actorFromCtx(ctx)
		if a == nil || a.Role != contracts.RoleAdmin {
			return nil, huma.Error403Forbidden("admin role required to manage sources")
		}
		enabled := true
		if in.Body.Enabled != nil {
			enabled = *in.Body.Enabled
		}
		src := store.Source{
			Name:    strings.TrimSpace(in.Body.Name),
			Kind:    in.Body.Kind,
			Config:  in.Body.Config,
			Enabled: enabled,
		}
		if src.Name == "" {
			return nil, huma.Error400BadRequest("source name is required")
		}
		if err := deps.Repo.UpsertSource(ctx, src); err != nil {
			return nil, huma.Error500InternalServerError("upsert source failed", err)
		}
		saved, err := deps.Repo.GetSourceByName(ctx, src.Name)
		if err != nil {
			return nil, huma.Error500InternalServerError("load saved source failed", err)
		}
		if in.Body.SyncNow && saved.Enabled {
			enqueue := deps.Enqueue
			if enqueue == nil {
				enqueue = func(c context.Context, name string) error {
					return jobs.RunSourceSyncByName(c, deps.Repo, deps.OV, deps.Scanner, name)
				}
			}
			if err := enqueue(ctx, saved.Name); err != nil {
				return nil, huma.Error500InternalServerError("source may already be saved; immediate sync failed; retry the named sync")
			}
		}
		return &SourceOutput{Body: sanitizeSourceForResponse(*saved)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "sync-sources",
		Method:      http.MethodPost,
		Path:        "/api/v1/sources/sync",
		Summary:     "Trigger Git/Confluence sync or rebuild OpenViking projection from Postgres",
	}, func(ctx context.Context, in *SyncSourceInput) (*SyncSourceOutput, error) {
		out := &SyncSourceOutput{}
		if in.Body.RepublishOpenViking {
			if deps.Scanner == nil {
				return nil, huma.Error503ServiceUnavailable("secret scanner unavailable; republish rejected fail-closed")
			}
			if deps.OV == nil {
				return nil, huma.Error503ServiceUnavailable("openviking publisher unavailable")
			}
			mats, err := deps.Repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam})
			if err != nil {
				return nil, huma.Error500InternalServerError("list active materials failed")
			}
			// Дедуплицируем по VikingURI (отдавая приоритет каноническому openspec/specs/ и самому свежему UpdatedAt),
			// чтобы OpenViking никогда не получал последовательные перезаписи одного и того же URI.
			byURI := make(map[string]store.MaterialRecord, len(mats))
			for _, m := range mats {
				if m.Exposure != contracts.ExposureActive {
					continue
				}
				prev, exists := byURI[m.VikingURI]
				if !exists {
					byURI[m.VikingURI] = m
					continue
				}
				curCanonical := strings.Contains(m.ExternalKey, ":openspec/specs/")
				prevCanonical := strings.Contains(prev.ExternalKey, ":openspec/specs/")
				if (curCanonical && !prevCanonical) || (curCanonical == prevCanonical && m.UpdatedAt.After(prev.UpdatedAt)) {
					byURI[m.VikingURI] = m
				}
			}
			uris := make([]string, 0, len(byURI))
			for uri := range byURI {
				uris = append(uris, uri)
			}
			sort.Strings(uris)
			// Fail-closed сканирование заголовков и тел всех материалов ДО отправки в OpenViking.
			sanitizedTitles := make(map[string]string, len(uris))
			sanitizedBodies := make(map[string]string, len(uris))
			for _, uri := range uris {
				m := byURI[uri]
				cleanTitle, titleFindings := deps.Scanner.SanitizeForIngestion(m.Title)
				if len(titleFindings) > 0 {
					return nil, huma.Error422UnprocessableEntity("republish blocked: secret detected in material title")
				}
				cleanBody, bodyFindings := deps.Scanner.SanitizeForIngestion(m.BodyText)
				if len(bodyFindings) > 0 {
					return nil, huma.Error422UnprocessableEntity("republish blocked: secret detected in active material")
				}
				sanitizedTitles[uri] = cleanTitle
				sanitizedBodies[uri] = cleanBody
			}
			entries := make([]openviking.DirectoryEntry, 0, len(uris))
			batchItems := make([]openviking.BatchResource, 0, len(uris))
			for _, uri := range uris {
				m := byURI[uri]
				batchItems = append(batchItems, openviking.BatchResource{
					URI:      m.VikingURI,
					Title:    sanitizedTitles[uri],
					Markdown: sanitizedBodies[uri],
					Meta:     m.Provenance,
				})
				entries = append(entries, openviking.DirectoryEntry{
					URI: m.VikingURI, Title: sanitizedTitles[uri], Zone: string(m.Zone), SourceVersion: m.SourceVersion,
				})
			}
			if batchPub, ok := deps.OV.(openviking.BatchPublisher); ok {
				if err := batchPub.BatchPutResources(ctx, "viking://resources", batchItems); err != nil {
					return nil, huma.Error502BadGateway("republish to openviking failed")
				}
				out.Body.Republished = len(batchItems)
			} else {
				for _, item := range batchItems {
					if err := deps.OV.PutResource(ctx, item.URI, item.Title, item.Markdown, item.Meta); err != nil {
						return nil, huma.Error502BadGateway("republish to openviking failed")
					}
					out.Body.Republished++
				}
			}
			if deleter, ok := deps.OV.(openviking.Deleter); ok {
				if owners, err := deps.Repo.ListURIOwnership(ctx); err == nil {
					for _, own := range owners {
						if _, active := byURI[own.VikingURI]; active {
							continue
						}
						if own.PublicationStatus == store.PublicationPendingDelete || own.PublicationStatus == store.PublicationDegraded {
							if mat, err := deps.Repo.GetMaterial(ctx, own.MaterialID); err == nil && mat.Exposure == contracts.ExposureRevoked {
								_ = deleter.Rm(ctx, own.VikingURI, false)
							}
						}
					}
				}
			}
			_ = openviking.PublishDirectoryOverviews(ctx, deps.OV, entries)
			_ = openviking.PublishBuiltinSkills(ctx, deps.OV)
			return out, nil
		}

		enqueue := deps.Enqueue
		if enqueue == nil {
			enqueue = func(c context.Context, name string) error {
				return jobs.RunSourceSyncByName(c, deps.Repo, deps.OV, deps.Scanner, name)
			}
		}
		if in.Body.SourceName != "" {
			if err := enqueue(ctx, in.Body.SourceName); err != nil {
				return nil, huma.Error500InternalServerError("sync source failed")
			}
		} else {
			srcs, err := deps.Repo.ListSources(ctx)
			if err != nil {
				return nil, huma.Error500InternalServerError("list sources failed", err)
			}
			failed := false
			for _, s := range srcs {
				if !s.Enabled {
					continue
				}
				if err := enqueue(ctx, s.Name); err != nil {
					failed = true
				}
			}
			if failed {
				return nil, huma.Error500InternalServerError("one or more source syncs failed; retry sync")
			}
		}
		out.Body.Queued = true
		return out, nil
	})
}

func isSensitiveSourceKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		return false
	}
	if k == "pat" || strings.HasPrefix(k, "pat_") || strings.HasPrefix(k, "pat-") || strings.HasSuffix(k, "_pat") || strings.HasSuffix(k, "-pat") {
		return true
	}
	for _, needle := range []string{
		"password",
		"passwd",
		"token",
		"secret",
		"api_key",
		"apikey",
		"private_key",
		"authorization",
		"cookie",
		"credential",
	} {
		if strings.Contains(k, needle) {
			return true
		}
	}
	return false
}

func stripURLUserinfo(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if !strings.Contains(trimmed, "://") {
		return raw
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.User == nil {
		return raw
	}
	u.User = nil
	return u.String()
}

func sanitizeSourceValue(v any) any {
	switch tv := v.(type) {
	case map[string]any:
		return sanitizeSourceConfig(tv)
	case []any:
		out := make([]any, len(tv))
		for i, elem := range tv {
			out[i] = sanitizeSourceValue(elem)
		}
		return out
	case []string:
		out := make([]string, len(tv))
		for i, elem := range tv {
			out[i] = stripURLUserinfo(elem)
		}
		return out
	case string:
		return stripURLUserinfo(tv)
	default:
		return v
	}
}

func sanitizeSourceConfig(cfg map[string]any) map[string]any {
	if cfg == nil {
		return nil
	}
	out := make(map[string]any, len(cfg))
	for k, v := range cfg {
		if isSensitiveSourceKey(k) {
			if s, ok := v.(string); ok {
				if strings.TrimSpace(s) == "" {
					out[k] = ""
				} else {
					out[k] = "[REDACTED]"
				}
			} else if v != nil {
				out[k] = "[REDACTED]"
			} else {
				out[k] = nil
			}
			continue
		}
		out[k] = sanitizeSourceValue(v)
	}
	return out
}

func sanitizeSourceForResponse(src store.Source) store.Source {
	cp := src
	cp.Config = sanitizeSourceConfig(src.Config)
	return cp
}
