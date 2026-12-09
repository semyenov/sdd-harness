package api

import (
	"context"
	"encoding/csv"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const auditExportBatchSize = 500

var auditCSVHeaders = []string{
	"occurred_at",
	"actor_id",
	"agent_kind",
	"session_id",
	"phase",
	"hook_event",
	"tool_name",
	"decision",
	"audience",
	"reason",
	"file_path",
	"file_sha256",
	"command_sha256",
	"duration_ms",
	"producer_id",
	"event_id",
	"payload_hash",
}

// ExportAuditCSVInput задает query-параметры для потокового экспорта аудита в CSV.
type ExportAuditCSVInput struct {
	SessionID string `query:"session_id" doc:"Filter by session_id"`
	Decision  string `query:"decision" doc:"Filter by decision (case-insensitive)"`
	From      string `query:"from" doc:"Lower bound for occurred_at (RFC3339)"`
	To        string `query:"to" doc:"Upper bound for occurred_at (RFC3339)"`
}

func registerAuditExportRoute(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "export-audit-events-csv",
		Method:      http.MethodGet,
		Path:        "/api/v1/audit/export.csv",
		Summary:     "Stream redacted hook audit telemetry as CSV (admin only)",
	}, func(ctx context.Context, in *ExportAuditCSVInput) (*huma.StreamResponse, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		if actor.Role != contracts.RoleAdmin {
			return nil, huma.Error403Forbidden("admin role required")
		}

		fromTS, err := parseOptionalRFC3339(in.From, "from")
		if err != nil {
			return nil, err
		}
		toTS, err := parseOptionalRFC3339(in.To, "to")
		if err != nil {
			return nil, err
		}
		if fromTS != nil && toTS != nil && fromTS.After(*toTS) {
			return nil, huma.Error400BadRequest("from must be less than or equal to to")
		}

		baseFilter := store.AuditExportFilter{
			SessionID: strings.TrimSpace(in.SessionID),
			Decision:  strings.TrimSpace(in.Decision),
			From:      fromTS,
			To:        toTS,
			Limit:     auditExportBatchSize,
		}

		// Префетчим первый батч до фиксации 200 OK, чтобы сбой БД вернул 500, а не пустой CSV.
		firstBatch, err := deps.Repo.ListAuditEventsPage(ctx, baseFilter)
		if err != nil {
			return nil, huma.Error500InternalServerError("export audit events failed", err)
		}

		return &huma.StreamResponse{
			Body: func(hctx huma.Context) {
				hctx.SetHeader("Content-Type", "text/csv; charset=utf-8")
				hctx.SetHeader("Content-Disposition", `attachment; filename="audit-export.csv"`)
				hctx.SetHeader("Cache-Control", "no-store")
				hctx.SetStatus(http.StatusOK)

				bw := hctx.BodyWriter()
				flusher, _ := bw.(http.Flusher)
				cw := csv.NewWriter(bw)
				if err := cw.Write(auditCSVHeaders); err != nil {
					return
				}
				cw.Flush()
				if cw.Error() != nil {
					return
				}
				if flusher != nil {
					flusher.Flush()
				}

				reqCtx := hctx.Context()
				filter := baseFilter
				items := firstBatch
				for {
					if len(items) == 0 {
						return
					}
					for _, item := range items {
						if err := cw.Write(formatAuditCSVRow(item)); err != nil {
							return
						}
					}
					cw.Flush()
					if cw.Error() != nil {
						return
					}
					if flusher != nil {
						flusher.Flush()
					}
					if len(items) < filter.Limit {
						return
					}
					if reqCtx.Err() != nil {
						return
					}
					last := items[len(items)-1]
					cursorTS := last.Event.OccurredAt.UTC()
					filter.CursorOccurredAt = &cursorTS
					filter.CursorID = last.ID

					nextItems, err := deps.Repo.ListAuditEventsPage(reqCtx, filter)
					if err != nil {
						slog.Warn("audit csv export stream interrupted", "err", err)
						return
					}
					items = nextItems
				}
			},
		}, nil
	})
}

func parseOptionalRFC3339(raw, field string) (*time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, trimmed)
	if err != nil {
		return nil, huma.Error400BadRequest("invalid " + field + " timestamp (expected RFC3339)")
	}
	utc := parsed.UTC()
	return &utc, nil
}

func formatAuditCSVRow(item store.AuditEventPageItem) []string {
	ev := item.Event
	return []string{
		ev.OccurredAt.UTC().Format(time.RFC3339Nano),
		sanitizeAuditCSVField(ev.ActorID),
		sanitizeAuditCSVField(ev.AgentKind),
		sanitizeAuditCSVField(ev.SessionID),
		sanitizeAuditCSVField(string(ev.Phase)),
		sanitizeAuditCSVField(ev.HookEvent),
		sanitizeAuditCSVField(ev.ToolName),
		sanitizeAuditCSVField(ev.Decision),
		sanitizeAuditCSVField(ev.Audience),
		sanitizeAuditCSVField(ev.Reason),
		sanitizeAuditCSVField(ev.FilePath),
		sanitizeAuditCSVField(ev.FileSHA256),
		sanitizeAuditCSVField(ev.CommandSHA256),
		strconv.FormatInt(ev.DurationMS, 10),
		sanitizeAuditCSVField(item.ProducerID),
		sanitizeAuditCSVField(item.EventID),
		sanitizeAuditCSVField(item.PayloadHash),
	}
}

func sanitizeAuditCSVField(value string) string {
	redacted := security.RedactPII(value)
	return sanitizeCSVCell(redacted)
}

// sanitizeCSVCell нейтрализует CSV formula injection (OWASP):
// экранирует префиксом "'" ячейки, начинающиеся с =, +, -, @, \t или \r
// (включая формулы после ведущих пробелов или управляющих символов).
func sanitizeCSVCell(value string) string {
	if value == "" {
		return value
	}
	trimmedSpaces := strings.TrimLeft(value, " ")
	if trimmedSpaces != "" {
		switch trimmedSpaces[0] {
		case '=', '+', '-', '@', '\t', '\r':
			return "'" + value
		}
	}
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@':
			return "'" + value
		}
	}
	return value
}
