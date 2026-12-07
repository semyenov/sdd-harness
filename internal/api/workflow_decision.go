package api

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type DecisionPreview struct {
	PreviousRequirements map[string]string      `json:"previous_requirements,omitempty"`
	Submission           *store.Submission      `json:"submission,omitempty"`
	Task                 string                 `json:"task"`
	Revision             int64                  `json:"revision"`
	Decision             store.WorkflowDecision `json:"decision"`
	Requirements         *store.WorkflowVersion `json:"requirements,omitempty"`
	Assignment           *store.Assignment      `json:"assignment,omitempty"`
}

func decisionBody(id string, w store.Workflow) (string, error) {
	if w.Pending == nil {
		return "", store.ErrConflict
	}
	p := DecisionPreview{Task: id, Revision: w.Revision, Decision: *w.Pending}
	if p.Decision.Action == "approve" {
		spec := w.Versions[p.Decision.Version]
		p.Requirements = &spec
		p.PreviousRequirements = w.Versions[w.Approved].Requirements
	} else {
		a := w.Assignments[p.Decision.Assignment]
		sub, ok := w.Submissions[p.Decision.SubmissionID]
		if !ok || sub.ID != a.SubmissionID || sub.AssignmentID != a.ID || a.Status != "review" {
			return "", store.ErrConflict
		}
		p.Submission = &sub
		p.Assignment = &a
	}
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return "", err
	}
	return "Подтверждение действия по командной задаче\n\n" + string(raw), nil
}

type DecisionPreviewOutput struct {
	Body struct {
		Text              string `json:"text"`
		Reviewer          string `json:"reviewer"`
		ReviewerPublicKey string `json:"reviewer_public_key,omitempty"`
	}
}
type ApplyDecisionInput struct {
	ID   string `path:"id" format:"uuid"`
	Body struct {
		Proposal    string                   `json:"proposal" minLength:"1"`
		Signature   string                   `json:"signature" minLength:"1"`
		Annotations []store.ReviewAnnotation `json:"annotations,omitempty"`
	}
}

func registerWorkflowDecisions(api huma.API, deps Dependencies) {
	registerChatConfirmation(api, deps)
	const path = "/api/v1/tasks/{id}/workflow/decision"
	huma.Register(api, huma.Operation{OperationID: "read-pending-task-decision", Method: http.MethodGet, Path: path}, func(ctx context.Context, in *GetTaskInput) (*DecisionPreviewOutput, error) {
		w, err := deps.Repo.ReadWorkflow(ctx, in.ID)
		if err != nil {
			return nil, workflowError(err)
		}
		body, err := decisionBody(in.ID, w)
		if err != nil {
			return nil, workflowError(err)
		}
		out := &DecisionPreviewOutput{}
		out.Body.Text = body
		out.Body.Reviewer = w.Pending.Reviewer
		out.Body.ReviewerPublicKey = deps.WorkflowReviewerKeys[w.Pending.Reviewer]
		return out, nil
	})
	// This route consumes a completed governance decision. It cannot grant approval.
	huma.Register(api, huma.Operation{OperationID: "record-reviewed-task-decision", Method: http.MethodPost, Path: path}, func(ctx context.Context, in *ApplyDecisionInput) (*WorkflowReceiptOutput, error) {
		pr, err := deps.Repo.GetProposal(ctx, in.Body.Proposal)
		if err != nil {
			return nil, workflowError(err)
		}
		if pr.Kind != contracts.ProposalDecision || pr.TaskUUID != in.ID || pr.ReviewedBy == "" || pr.Status != contracts.ProposalApproved {
			return nil, workflowError(store.ErrWorkflowAuthority)
		}
		normAnns, annStatus, annMsg := validateAndScanAnnotations(deps.Scanner, in.Body.Annotations)
		if annStatus != http.StatusOK {
			return nil, huma.NewError(annStatus, annMsg)
		}
		key, err := base64.StdEncoding.DecodeString(deps.WorkflowReviewerKeys[pr.ReviewedBy])
		signature, sigErr := base64.StdEncoding.DecodeString(in.Body.Signature)
		var message []byte
		if len(normAnns) > 0 {
			message = []byte("sdd-harness/workflow-decision/v2\n" + pr.ID + "\n" + pr.BodyText + "\n" + store.HashReviewAnnotations(normAnns))
		} else {
			message = []byte("sdd-harness/workflow-decision/v1\n" + pr.ID + "\n" + pr.BodyText)
		}
		if err != nil || len(key) != ed25519.PublicKeySize || sigErr != nil || !ed25519.Verify(key, message, signature) {
			return nil, workflowError(store.ErrWorkflowAuthority)
		}
		reviewer, err := deps.Repo.GetActorByID(ctx, pr.ReviewedBy)
		if err != nil {
			return nil, workflowError(err)
		}
		if !reviewer.Active || reviewer.Role != contracts.RoleAdmin {
			return nil, workflowError(store.ErrWorkflowAuthority)
		}
		w, err := deps.Repo.ReadWorkflow(ctx, in.ID)
		if err != nil {
			return nil, workflowError(err)
		}
		for _, event := range w.Events {
			if event.DecisionID == pr.ID {
				if store.HashReviewAnnotations(event.Annotations) != store.HashReviewAnnotations(normAnns) {
					return nil, workflowError(store.ErrConflict)
				}
				return &WorkflowReceiptOutput{Body: store.WorkflowReceipt{Revision: event.Revision, Digest: event.DecisionDigest}}, nil
			}
		}
		body, err := decisionBody(in.ID, w)
		if err != nil {
			return nil, workflowError(err)
		}
		if pr.BodyText != body || pr.BlobSHA256 != store.HashBytes([]byte(body)) || w.Pending.Reviewer != pr.ReviewedBy {
			return nil, workflowError(store.ErrConflict)
		}
		d := w.Pending
		c := store.WorkflowCommand{Key: fmt.Sprintf("decision/%s", pr.ID), Expected: w.Revision, Action: d.Action, SubmissionID: d.SubmissionID, AssignmentID: d.Assignment, Version: d.Version, Reason: d.Reason, Annotations: normAnns, DecisionID: pr.ID}
		receipt, err := deps.Repo.WriteWorkflow(ctx, in.ID, pr.ReviewedBy, c, true)
		if err != nil {
			return nil, workflowError(err)
		}
		recordWorkflowDecisionNote(ctx, deps.Repo, in.ID, pr.ReviewedBy, d.Action, d.Version, pr.ID, pr.BlobSHA256, receipt.Revision)
		_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventWorkflowDecisionRecorded,
			EntityID: in.ID,
			Revision: receipt.Revision,
			Summary:  fmt.Sprintf("Workflow decision (%s) recorded for task %s (rev=%d)", d.Action, in.ID, receipt.Revision),
			Payload: map[string]any{
				"task_id":     in.ID,
				"revision":    receipt.Revision,
				"digest":      receipt.Digest,
				"action":      d.Action,
				"decision_id": pr.ID,
			},
		})
		return &WorkflowReceiptOutput{Body: receipt}, nil
	})
}
