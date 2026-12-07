package api

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type ChatConfirmationInput struct {
	ID   string `path:"id" format:"uuid"`
	Body struct {
		Snapshot    string                   `json:"snapshot" pattern:"^[0-9a-f]{64}$"`
		Signature   string                   `json:"signature" minLength:"1" maxLength:"100"`
		Annotations []store.ReviewAnnotation `json:"annotations,omitempty"`
	}
}

// The viewer signs the exact UTF-8 snapshot (v1) or snapshot + canonical annotations SHA-256 (v2)
// after an explicit native UI action. The domain and task ID prevent signature reuse.
func registerChatConfirmation(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{OperationID: "confirm-team-task-in-chat", Method: http.MethodPost, Path: "/api/v1/tasks/{id}/workflow/decision/confirm"}, func(ctx context.Context, in *ChatConfirmationInput) (*WorkflowReceiptOutput, error) {
		reviewer := actorFromCtx(ctx)
		if reviewer.Role != contracts.RoleAdmin || !reviewer.Active {
			return nil, workflowError(store.ErrWorkflowAuthority)
		}
		normAnns, annStatus, annMsg := validateAndScanAnnotations(deps.Scanner, in.Body.Annotations)
		if annStatus != http.StatusOK {
			return nil, huma.NewError(annStatus, annMsg)
		}
		key, err := base64.StdEncoding.DecodeString(deps.WorkflowReviewerKeys[reviewer.ID])
		sig, sigErr := base64.StdEncoding.DecodeString(in.Body.Signature)
		var message string
		if len(normAnns) > 0 {
			message = "sdd-harness/chat-confirmation/v2\n" + in.ID + "\n" + in.Body.Snapshot + "\n" + store.HashReviewAnnotations(normAnns)
		} else {
			message = "sdd-harness/chat-confirmation/v1\n" + in.ID + "\n" + in.Body.Snapshot
		}
		if err != nil || sigErr != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, []byte(message), sig) {
			return nil, workflowError(store.ErrWorkflowAuthority)
		}
		w, err := deps.Repo.ReadWorkflow(ctx, in.ID)
		if err != nil {
			return nil, workflowError(err)
		}
		decisionID := "chat/" + in.Body.Snapshot
		for _, event := range w.Events {
			if event.DecisionID == decisionID && event.Actor == reviewer.ID {
				if store.HashReviewAnnotations(event.Annotations) != store.HashReviewAnnotations(normAnns) {
					return nil, workflowError(store.ErrConflict)
				}
				return &WorkflowReceiptOutput{Body: store.WorkflowReceipt{Revision: event.Revision, Digest: event.DecisionDigest}}, nil
			}
		}
		preview, err := decisionBody(in.ID, w)
		if err != nil {
			return nil, workflowError(err)
		}
		if store.HashBytes([]byte(preview)) != in.Body.Snapshot {
			return nil, workflowError(store.ErrConflict)
		}
		d := w.Pending
		if d.Reviewer != reviewer.ID {
			return nil, workflowError(store.ErrWorkflowAuthority)
		}
		command := store.WorkflowCommand{Action: d.Action, AssignmentID: d.Assignment, SubmissionID: d.SubmissionID, Version: d.Version, Reason: d.Reason, Annotations: normAnns, Expected: w.Revision, DecisionID: decisionID, Key: decisionID}
		receipt, err := deps.Repo.WriteWorkflow(ctx, in.ID, reviewer.ID, command, true)
		if err != nil {
			return nil, workflowError(err)
		}
		recordWorkflowDecisionNote(ctx, deps.Repo, in.ID, reviewer.ID, d.Action, d.Version, decisionID, in.Body.Snapshot, receipt.Revision)
		_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventWorkflowDecisionRecorded,
			EntityID: in.ID,
			Revision: receipt.Revision,
			Summary:  fmt.Sprintf("Workflow decision (%s) recorded for task %s (rev=%d)", d.Action, in.ID, receipt.Revision),
			Payload: map[string]any{
				"task_id":           in.ID,
				"revision":          receipt.Revision,
				"digest":            receipt.Digest,
				"action":            d.Action,
				"decision_id":       decisionID,
				"annotations_count": len(normAnns),
			},
		})
		return &WorkflowReceiptOutput{Body: receipt}, nil
	})
}
