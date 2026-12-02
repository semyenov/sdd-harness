// Package contextpack assembles bounded, deduplicated task context packs
// combining pinned URIs, approved team decisions, Postgres FTS, and OpenViking semantic search.
package contextpack

import (
	"context"
	"path"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	DefaultLimit    = 8
	MaxLimit        = 16
	DefaultMaxBytes = 120 * 1024
	MaxAllowedBytes = 400 * 1024
)

// Request specifies inputs for hybrid task context assembly.
type Request struct {
	Query                string   `json:"query,omitempty"`
	SpecSlug             string   `json:"spec_slug,omitempty"`
	PinnedURIs           []string `json:"pinned_uris,omitempty"`
	IncludeTeamDecisions *bool    `json:"include_team_decisions,omitempty"`
	Limit                int      `json:"limit,omitempty"`
	MaxBytes             int      `json:"max_bytes,omitempty"`
}

// MaterialItem represents one deduplicated document inside a ContextPack.
type MaterialItem struct {
	MaterialID    string                `json:"material_id"`
	Title         string                `json:"title"`
	Zone          contracts.ContextZone `json:"zone"`
	VikingURI     string                `json:"viking_uri"`
	BlobSHA256    string                `json:"blob_sha256"`
	SourceVersion string                `json:"source_version"`
	Reason        string                `json:"reason"` // pinned | team_decision | fts | semantic
	Score         float64               `json:"score,omitempty"`
	BodyText      string                `json:"body_text"`
}

// Response is returned by POST /api/v1/context/pack and MCP sdd_get_context_pack.
type Response struct {
	Spec         *store.SpecRecord `json:"spec,omitempty"`
	Materials    []MaterialItem    `json:"materials"`
	TotalBytes   int               `json:"total_bytes"`
	SemanticUsed bool              `json:"semantic_used"`
}

// Assemble merges pinned URIs, active team decisions, Postgres FTS hits, and best-effort
// OpenViking semantic hits into a byte-budgeted, deduplicated context pack.
func Assemble(ctx context.Context, repo store.Repository, ov openviking.Publisher, req Request) (*Response, error) {
	limit := req.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	maxBytes := req.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	if maxBytes > MaxAllowedBytes {
		maxBytes = MaxAllowedBytes
	}
	includeTeam := true
	if req.IncludeTeamDecisions != nil {
		includeTeam = *req.IncludeTeamDecisions
	}

	out := &Response{
		Materials: make([]MaterialItem, 0),
	}

	var specURI string
	if slug := strings.TrimSpace(req.SpecSlug); slug != "" {
		if sp, err := repo.GetSpecBySlug(ctx, slug); err == nil {
			out.Spec = sp
			if sp.SourceMaterialID != "" {
				if sm, err := repo.GetMaterial(ctx, sp.SourceMaterialID); err == nil {
					specURI = sm.VikingURI
				}
			}
		}
	}

	// Preload active confirmed + team materials indexed by VikingURI and ID for fast lookup.
	activeMats, err := repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam})
	if err != nil {
		return nil, err
	}
	byURI := make(map[string]store.MaterialRecord, len(activeMats))
	byID := make(map[string]store.MaterialRecord, len(activeMats))
	var teamDecisions []store.MaterialRecord
	for _, m := range activeMats {
		if prev, ok := byURI[m.VikingURI]; !ok || m.UpdatedAt.After(prev.UpdatedAt) {
			byURI[m.VikingURI] = m
		}
		byID[m.ID] = m
		if m.Zone == contracts.ZoneTeam {
			teamDecisions = append(teamDecisions, m)
		}
	}

	seen := make(map[string]bool)
	if specURI != "" {
		seen[specURI] = true
	}

	tryAdd := func(m store.MaterialRecord, reason string, score float64) bool {
		if len(out.Materials) >= limit {
			return false
		}
		if seen[m.VikingURI] {
			return false
		}
		body := m.BodyText
		if remaining := maxBytes - out.TotalBytes; remaining <= 0 {
			return false
		} else if len(body) > remaining {
			if remaining < 512 {
				return false
			}
			body = truncateUTF8(body, remaining)
		}
		seen[m.VikingURI] = true
		out.Materials = append(out.Materials, MaterialItem{
			MaterialID:    m.ID,
			Title:         m.Title,
			Zone:          m.Zone,
			VikingURI:     m.VikingURI,
			BlobSHA256:    m.BlobSHA256,
			SourceVersion: m.SourceVersion,
			Reason:        reason,
			Score:         score,
			BodyText:      body,
		})
		out.TotalBytes += len(body)
		return true
	}

	// 1. Pinned URIs (highest priority).
	for _, u := range req.PinnedURIs {
		u = strings.TrimSpace(u)
		if m, ok := byURI[u]; ok {
			tryAdd(m, "pinned", 100.0)
		}
	}

	// 2. Approved team decisions (up to 3 slots so search hits still have room).
	if includeTeam {
		teamCap := min(3, limit)
		addedTeam := 0
		for _, m := range teamDecisions {
			if addedTeam >= teamCap {
				break
			}
			if tryAdd(m, "team_decision", 50.0) {
				addedTeam++
			}
		}
	}

	query := strings.TrimSpace(req.Query)
	if query == "" && out.Spec != nil {
		query = strings.TrimSpace(out.Spec.Slug + " " + out.Spec.Title)
	}

	// 3. Postgres FTS + exact-ID search.
	if query != "" && len(out.Materials) < limit {
		if hits, err := repo.SearchMaterials(ctx, store.SearchQuery{
			Query: query,
			Limit: limit * 2,
		}); err == nil {
			for _, h := range hits {
				if m, ok := byID[h.MaterialID]; ok {
					tryAdd(m, "fts", h.Score)
				} else if m, ok := byURI[h.VikingURI]; ok {
					tryAdd(m, "fts", h.Score)
				}
			}
		}
	}

	// 4. Best-effort OpenViking semantic search (bge-m3).
	if query != "" && ov != nil {
		if searcher, ok := ov.(openviking.Searcher); ok {
			semCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			hits, err := searcher.Find(semCtx, query, limit*2)
			cancel()
			if err == nil {
				out.SemanticUsed = true
				for _, h := range hits {
					uri := strings.TrimSpace(h.URI)
					if uri == "" {
						continue
					}
					if m, ok := byURI[uri]; ok {
						tryAdd(m, "semantic", h.Score)
						continue
					}
					// If OpenViking returned a directory L0/L1 file (.overview.md/.abstract.md),
					// map it to active materials directly under that directory.
					base := path.Base(uri)
					if strings.HasPrefix(base, ".") {
						prefix := strings.TrimSuffix(uri, base)
						for mURI, m := range byURI {
							if strings.HasPrefix(mURI, prefix) {
								if tryAdd(m, "semantic", h.Score) {
									break
								}
							}
						}
					}
				}
			}
		}
	}

	return out, nil
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	b := []byte(s[:maxBytes])
	for len(b) > 0 && (b[len(b)-1]&0xC0) == 0x80 {
		b = b[:len(b)-1]
	}
	return string(b) + "\n\n... (truncated to context budget)\n"
}
