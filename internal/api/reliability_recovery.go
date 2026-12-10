package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const RecoveryV1Version = "recovery.v1"

func writeRecoveryError(w http.ResponseWriter, status int, code string, st *store.StreamState) {
	w.Header().Set("Content-Type", "application/json")
	if status != http.StatusUpgradeRequired {
		w.Header().Set("Recovery-Version", RecoveryV1Version)
	}
	body := map[string]any{
		"version": RecoveryV1Version,
		"error":   code,
	}
	if st != nil && st.Epoch != "" {
		body["epoch"] = st.Epoch
		body["boundary"] = strconv.FormatInt(st.RetentionBoundary, 10)
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func requireRecoveryV1Header(w http.ResponseWriter, r *http.Request) bool {
	if strings.TrimSpace(r.Header.Get("Recovery-Version")) != RecoveryV1Version {
		writeRecoveryError(w, http.StatusUpgradeRequired, "unsupported_version", nil)
		return false
	}
	return true
}

func parseCanonicalCursor(raw string) (int64, bool) {
	if raw == "" {
		return 0, false
	}
	if raw == "0" {
		return 0, true
	}
	if raw[0] < '1' || raw[0] > '9' {
		return 0, false
	}
	for i := 1; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

func registerRecoveryAndSSERoutes(r chi.Router, deps Dependencies, sseHub *sseActorHub) {
	rel := deps.Repo
	defaultPageSize := deps.RecoveryPageSize
	if defaultPageSize <= 0 {
		defaultPageSize = 50
	}
	defaultLeaseTTL := deps.RecoveryLeaseTTL
	if defaultLeaseTTL <= 0 {
		defaultLeaseTTL = 5 * time.Minute
	}
	defaultMaxLeaseTTL := deps.RecoveryMaxLeaseTTL
	if defaultMaxLeaseTTL < defaultLeaseTTL {
		defaultMaxLeaseTTL = 30 * time.Minute
	}

	r.Post("/api/v1/recovery/snapshots", func(w http.ResponseWriter, req *http.Request) {
		if !requireRecoveryV1Header(w, req) {
			return
		}
		actor, err := authenticateRequest(req.Context(), deps.Repo, req.Header.Get("Authorization"), req.Header.Get("X-Workspace-Token"))
		if err != nil || actor == nil {
			writeRecoveryError(w, http.StatusUnauthorized, "unauthenticated", nil)
			return
		}
		var body struct {
			Scope string `json:"scope"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.Scope != "all" {
			st, _ := rel.GetStreamState(req.Context())
			writeRecoveryError(w, http.StatusBadRequest, "invalid_recovery", &st)
			return
		}

		meta, err := rel.CreateRecoverySnapshot(req.Context(), actor.ID, body.Scope, defaultPageSize, defaultLeaseTTL, defaultMaxLeaseTTL)
		if err != nil {
			st, _ := rel.GetStreamState(req.Context())
			switch {
			case errors.Is(err, store.ErrForbiddenScope):
				writeRecoveryError(w, http.StatusForbidden, "forbidden", &st)
			case errors.Is(err, store.ErrInvalidRecovery):
				writeRecoveryError(w, http.StatusBadRequest, "invalid_recovery", &st)
			default:
				writeRecoveryError(w, http.StatusInternalServerError, "internal_error", &st)
			}
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Recovery-Version", RecoveryV1Version)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"version":        RecoveryV1Version,
			"snapshot_id":    meta.SnapshotID,
			"lease_token":    meta.LeaseToken,
			"epoch":          meta.Epoch,
			"cursor":         strconv.FormatInt(meta.Cursor, 10),
			"boundary":       strconv.FormatInt(meta.Boundary, 10),
			"expires_at":     meta.ExpiresAt.UTC().Format(time.RFC3339),
			"max_expires_at": meta.MaxExpiresAt.UTC().Format(time.RFC3339),
			"page_token":     meta.PageToken,
		})
	})

	r.Post("/api/v1/recovery/pages", func(w http.ResponseWriter, req *http.Request) {
		if !requireRecoveryV1Header(w, req) {
			return
		}
		actor, err := authenticateRequest(req.Context(), deps.Repo, req.Header.Get("Authorization"), req.Header.Get("X-Workspace-Token"))
		if err != nil || actor == nil {
			writeRecoveryError(w, http.StatusUnauthorized, "unauthenticated", nil)
			return
		}
		var body struct {
			SnapshotID string `json:"snapshot_id"`
			LeaseToken string `json:"lease_token"`
			PageToken  string `json:"page_token"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.SnapshotID == "" || body.LeaseToken == "" || body.PageToken == "" {
			st, _ := rel.GetStreamState(req.Context())
			writeRecoveryError(w, http.StatusBadRequest, "invalid_recovery", &st)
			return
		}
		pageSize := defaultPageSize
		if qs := req.URL.Query().Get("page_size"); qs != "" {
			if parsed, err := strconv.Atoi(qs); err == nil && parsed > 0 && parsed <= 500 {
				pageSize = parsed
			}
		}

		page, err := rel.GetRecoveryPage(req.Context(), actor.ID, body.SnapshotID, body.LeaseToken, body.PageToken, pageSize)
		if err != nil {
			st, _ := rel.GetStreamState(req.Context())
			mapRecoveryStoreError(w, err, &st)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Recovery-Version", RecoveryV1Version)
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"version":         RecoveryV1Version,
			"snapshot_id":     page.SnapshotID,
			"epoch":           page.Epoch,
			"cursor":          strconv.FormatInt(page.Cursor, 10),
			"items":           page.Items,
			"next_page_token": page.NextPageToken,
		})
	})

	r.Post("/api/v1/recovery/leases/renew", func(w http.ResponseWriter, req *http.Request) {
		if !requireRecoveryV1Header(w, req) {
			return
		}
		actor, err := authenticateRequest(req.Context(), deps.Repo, req.Header.Get("Authorization"), req.Header.Get("X-Workspace-Token"))
		if err != nil || actor == nil {
			writeRecoveryError(w, http.StatusUnauthorized, "unauthenticated", nil)
			return
		}
		var body struct {
			SnapshotID string `json:"snapshot_id"`
			LeaseToken string `json:"lease_token"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.SnapshotID == "" || body.LeaseToken == "" {
			st, _ := rel.GetStreamState(req.Context())
			writeRecoveryError(w, http.StatusBadRequest, "invalid_recovery", &st)
			return
		}

		info, err := rel.RenewRecoveryLease(req.Context(), actor.ID, body.SnapshotID, body.LeaseToken, defaultLeaseTTL)
		if err != nil {
			st, _ := rel.GetStreamState(req.Context())
			mapRecoveryStoreError(w, err, &st)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Recovery-Version", RecoveryV1Version)
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"version":        RecoveryV1Version,
			"snapshot_id":    info.SnapshotID,
			"epoch":          info.Epoch,
			"cursor":         strconv.FormatInt(info.Cursor, 10),
			"expires_at":     info.ExpiresAt.UTC().Format(time.RFC3339),
			"max_expires_at": info.MaxExpiresAt.UTC().Format(time.RFC3339),
		})
	})

	r.Post("/api/v1/recovery/leases/release", func(w http.ResponseWriter, req *http.Request) {
		if !requireRecoveryV1Header(w, req) {
			return
		}
		actor, err := authenticateRequest(req.Context(), deps.Repo, req.Header.Get("Authorization"), req.Header.Get("X-Workspace-Token"))
		if err != nil || actor == nil {
			writeRecoveryError(w, http.StatusUnauthorized, "unauthenticated", nil)
			return
		}
		var body struct {
			SnapshotID string `json:"snapshot_id"`
			LeaseToken string `json:"lease_token"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.SnapshotID == "" || body.LeaseToken == "" {
			st, _ := rel.GetStreamState(req.Context())
			writeRecoveryError(w, http.StatusBadRequest, "invalid_recovery", &st)
			return
		}
		if err := rel.ReleaseRecoveryLease(req.Context(), actor.ID, body.SnapshotID, body.LeaseToken); err != nil {
			st, _ := rel.GetStreamState(req.Context())
			mapRecoveryStoreError(w, err, &st)
			return
		}
		w.Header().Set("Recovery-Version", RecoveryV1Version)
		w.WriteHeader(http.StatusNoContent)
	})

	// GET /api/v1/events со строгим согласованием recovery.v1, проверкой epoch/boundary,
	// передачей арендованного восстановления (leased recovery handoff), порядком listener-before-query и закреплением активного воспроизведения.
	r.Get("/api/v1/events", func(w http.ResponseWriter, req *http.Request) {
		if !requireRecoveryV1Header(w, req) {
			return
		}
		authRes, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
		if err != nil || authRes == nil || authRes.Actor == nil {
			writeRecoveryError(w, http.StatusUnauthorized, "unauthenticated", nil)
			return
		}
		actor := authRes.Actor

		ctx := req.Context()
		if sseHub != nil {
			var unregisterStream func()
			ctx, unregisterStream = sseHub.Register(actor.ID, ctx)
			defer unregisterStream()
			// Повторная проверка учетных данных ПОСЛЕ регистрации в sseHub закрывает race window
			// между деактивацией/ротацией и началом SSE-потока.
			recheck, recheckErr := authenticateHTTPRequest(ctx, deps.Repo, req)
			if recheckErr != nil || recheck == nil || recheck.Actor == nil || !recheck.Actor.Active || recheck.Actor.ID != actor.ID {
				writeRecoveryError(w, http.StatusUnauthorized, "unauthenticated", nil)
				return
			}
			actor = recheck.Actor
		}
		rawCursor := strings.TrimSpace(req.Header.Get("Last-Event-ID"))
		if rawCursor == "" {
			rawCursor = strings.TrimSpace(req.URL.Query().Get("since"))
		}
		if rawCursor == "" {
			rawCursor = "0"
		}
		since, ok := parseCanonicalCursor(rawCursor)
		if !ok {
			st, _ := rel.GetStreamState(ctx)
			writeRecoveryError(w, http.StatusBadRequest, "invalid_cursor", &st)
			return
		}

		reqEpoch := strings.TrimSpace(req.Header.Get("Stream-Epoch"))
		snapID := strings.TrimSpace(req.Header.Get("Recovery-Snapshot"))
		leaseTok := strings.TrimSpace(req.Header.Get("Recovery-Lease"))
		once := req.URL.Query().Get("once") == "true"
		activeScope := resolveActiveRepo(req)

		var st store.StreamState
		var releasePin func()
		var handoffErr error

		if snapID != "" || leaseTok != "" {
			if snapID == "" || leaseTok == "" || reqEpoch == "" {
				curSt, _ := rel.GetStreamState(ctx)
				writeRecoveryError(w, http.StatusBadRequest, "invalid_recovery", &curSt)
				return
			}
			st, releasePin, handoffErr = rel.ValidateRecoveryHandoff(ctx, actor.ID, snapID, leaseTok, reqEpoch, since)
			if handoffErr != nil {
				mapRecoveryStoreError(w, handoffErr, &st)
				return
			}
			defer releasePin()
		} else {
			curSt, stErr := rel.GetStreamState(ctx)
			if stErr != nil {
				writeRecoveryError(w, http.StatusInternalServerError, "internal_error", nil)
				return
			}
			if reqEpoch == "" {
				if since == 0 {
					reqEpoch = curSt.Epoch
				} else {
					writeRecoveryError(w, http.StatusConflict, "stream_reset", &curSt)
					return
				}
			}
			st, handoffErr = rel.ValidateStreamCursor(ctx, reqEpoch, since)
			if handoffErr != nil {
				mapRecoveryStoreError(w, handoffErr, &st)
				return
			}
		}

		// Регистрируем PostgreSQL LISTEN/подписку ДО запроса накопленных событий, чтобы ни одно событие
		// между регистрацией слушателя и первым запросом не могло быть потеряно.
		subCh, cancelSub, subErr := deps.Repo.SubscribeEvents(ctx)
		if subErr == nil {
			defer cancelSub()
		}

		flusher, canFlush := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("Recovery-Version", RecoveryV1Version)
		w.Header().Set("Stream-Epoch", st.Epoch)
		w.Header().Set("Replay-Boundary", strconv.FormatInt(st.RetentionBoundary, 10))
		w.WriteHeader(http.StatusOK)

		if !once {
			_, _ = fmt.Fprint(w, ": connected\n\n")
			if canFlush {
				flusher.Flush()
			}
		}

		sendPending := func() bool {
			for {
				if ctx.Err() != nil {
					return false
				}
				// Проверяем эпоху и границу хранения перед каждым запросом, чтобы медленные читатели
				// не могли незаметно пропустить удаленные события; отключаем их для явного восстановления разрыва.
				curSt, curErr := rel.GetStreamState(ctx)
				if curErr != nil || curSt.Epoch != st.Epoch || since < curSt.RetentionBoundary {
					return false
				}
				events, listErr := deps.Repo.ListEventsSince(ctx, since, 200)
				if listErr != nil {
					return false
				}
				var scopeResolver *repoScopeResolver
				if activeScope != "" && len(events) > 0 {
					scopeResolver = newRepoScopeResolver(ctx, deps.Repo)
				}
				for _, ev := range events {
					if !canActorSeeEvent(ctx, deps.Repo, actor, ev) {
						since = ev.Seq
						continue
					}
					if scopeResolver != nil && !scopeResolver.MatchesStreamEvent(ev, activeScope) {
						since = ev.Seq
						continue
					}
					cursorStr := strconv.FormatInt(ev.Seq, 10)
					frameData := map[string]any{
						"version":    RecoveryV1Version,
						"epoch":      st.Epoch,
						"cursor":     cursorStr,
						"seq":        ev.Seq,
						"kind":       ev.Kind,
						"entity_id":  ev.EntityID,
						"spec_id":    ev.SpecID,
						"revision":   ev.Revision,
						"summary":    ev.Summary,
						"payload":    ev.Payload,
						"created_at": ev.CreatedAt.UTC().Format(time.RFC3339Nano),
					}
					encoded, err := json.Marshal(frameData)
					if err != nil {
						return false
					}
					if _, err := fmt.Fprintf(w, "id: %s\nevent: %s\ndata: %s\n\n", cursorStr, string(ev.Kind), encoded); err != nil {
						return false
					}
					if canFlush {
						flusher.Flush()
					}
					since = ev.Seq
				}
				if len(events) < 200 || once {
					return true
				}
			}
		}

		if !sendPending() || once {
			return
		}

		// После начального догона воспроизведения снимаем закрепление handoff, если оно есть; последующие
		// проверки выявят переполнение обрезки и явно отключат медленного читателя.
		if releasePin != nil {
			releasePin()
		}

		heartbeat := time.NewTicker(25 * time.Second)
		defer heartbeat.Stop()
		poll := time.NewTicker(5 * time.Second)
		defer poll.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case _, open := <-subCh:
				if !open {
					return
				}
				if !sendPending() {
					return
				}
			case <-poll.C:
				if !sendPending() {
					return
				}
			case <-heartbeat.C:
				if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
					return
				}
				if canFlush {
					flusher.Flush()
				}
			}
		}
	})
}

func mapRecoveryStoreError(w http.ResponseWriter, err error, st *store.StreamState) {
	switch {
	case errors.Is(err, store.ErrStreamReset):
		writeRecoveryError(w, http.StatusConflict, "stream_reset", st)
	case errors.Is(err, store.ErrReplayGap):
		writeRecoveryError(w, http.StatusConflict, "replay_gap", st)
	case errors.Is(err, store.ErrRecoveryExpired):
		writeRecoveryError(w, http.StatusConflict, "recovery_expired", st)
	case errors.Is(err, store.ErrInvalidCursor):
		writeRecoveryError(w, http.StatusBadRequest, "invalid_cursor", st)
	case errors.Is(err, store.ErrInvalidRecovery):
		writeRecoveryError(w, http.StatusBadRequest, "invalid_recovery", st)
	case errors.Is(err, store.ErrForbiddenScope):
		writeRecoveryError(w, http.StatusForbidden, "forbidden", st)
	default:
		writeRecoveryError(w, http.StatusInternalServerError, "internal_error", st)
	}
}
