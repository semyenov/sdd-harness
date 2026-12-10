package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func registerAuditV1Route(r chi.Router, deps Dependencies) {
	rel := deps.Repo

	r.Post("/api/v1/audit/batch", func(w http.ResponseWriter, req *http.Request) {
		actor, err := authenticateRequest(req.Context(), deps.Repo, req.Header.Get("Authorization"), req.Header.Get("X-Workspace-Token"))
		if err != nil || actor == nil {
			writeJSONError(w, http.StatusUnauthorized, "unauthenticated")
			return
		}
		if actor.Role == contracts.RoleViewer {
			writeJSONError(w, http.StatusForbidden, "viewer role cannot ingest audit batches")
			return
		}

		raw, err := io.ReadAll(io.LimitReader(req.Body, 4<<20))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "failed to read request body")
			return
		}
		parsed, err := contracts.ParseAndValidateAuditV1Request(raw)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}

		items := make([]store.AuditV1EventItem, 0, len(parsed.Events))
		for _, ev := range parsed.Events {
			items = append(items, store.AuditV1EventItem{
				EventID:     ev.EventID,
				PayloadHash: ev.PayloadHash,
				Event:       ev.Event,
			})
		}

		if _, gErr := rel.GetAuditProducer(req.Context(), parsed.ProducerID); errors.Is(gErr, store.ErrNotFound) {
			if pErr := rel.ProvisionAuditProducer(req.Context(), parsed.ProducerID, actor.ID, true); pErr != nil && !errors.Is(pErr, store.ErrConflict) {
				writeJSONError(w, http.StatusForbidden, "producer provisioning failed for actor")
				return
			}
		}

		acks, err := rel.InsertAuditV1Batch(req.Context(), parsed.ProducerID, actor.ID, items)
		if err != nil {
			switch {
			case errors.Is(err, store.ErrProducerForbidden):
				writeJSONError(w, http.StatusForbidden, "producer unbound, revoked, or unauthorized for actor")
			case errors.Is(err, store.ErrAuditCollision):
				writeJSONError(w, http.StatusConflict, "audit event_id reused with different payload hash")
			default:
				writeJSONError(w, http.StatusInternalServerError, "audit batch commit failed")
			}
			return
		}

		ackEvents := make([]contracts.AuditV1AckEvent, 0, len(acks))
		for _, a := range acks {
			ackEvents = append(ackEvents, contracts.AuditV1AckEvent{
				EventID:     a.EventID,
				PayloadHash: a.PayloadHash,
			})
		}
		resp := contracts.AuditV1AckResponse{
			Version:    contracts.AuditV1Version,
			ProducerID: parsed.ProducerID,
			BatchID:    parsed.BatchID,
			Events:     ackEvents,
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(resp)
	})
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": status,
		"detail": msg,
	})
}
