package store

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type SourceReference struct {
	MaterialID string `json:"material_id"`
	Version    string `json:"version"`
	Status     string `json:"status"`
}
type WorkflowQuestion struct {
	Text         string   `json:"text"`
	Requirements []string `json:"requirements"`
	Blocking     bool     `json:"blocking"`
	Resolution   string   `json:"resolution,omitempty"`
}
type WorkflowVersion struct {
	Editorial    []string           `json:"editorial,omitempty"`
	Requirements map[string]string  `json:"requirements"`
	Questions    []WorkflowQuestion `json:"questions,omitempty"`
	Sources      []SourceReference  `json:"sources,omitempty"`
}
type Assignment struct {
	Coverage     map[string]int64  `json:"coverage,omitempty"`
	Revisit      map[string]string `json:"revisit,omitempty"`
	SubmissionID string            `json:"submission_id,omitempty"`
	ID           string            `json:"id"`
	Assignee     string            `json:"assignee"`
	Requirements []string          `json:"requirements"`
	Version      string            `json:"version"`
	Outcome      string            `json:"outcome"`
	Criterion    string            `json:"criterion"`
	Result       string            `json:"result,omitempty"`
	Check        string            `json:"check,omitempty"`
	Status       string            `json:"status"`
}
type WorkflowEvent struct {
	SubmissionID         string             `json:"submission_id,omitempty"`
	RequirementRevisions map[string]int64   `json:"requirement_revisions,omitempty"`
	DecisionID           string             `json:"decision_id,omitempty"`
	DecisionDigest       string             `json:"decision_digest,omitempty"`
	Revision             int64              `json:"revision"`
	Actor                string             `json:"actor"`
	Operation            string             `json:"operation"`
	Assignment           string             `json:"assignment,omitempty"`
	Plan                 *Assignment        `json:"plan,omitempty"`
	Version              string             `json:"version,omitempty"`
	Evidence             string             `json:"evidence,omitempty"`
	Check                string             `json:"check,omitempty"`
	Reason               string             `json:"reason,omitempty"`
	Annotations          []ReviewAnnotation `json:"annotations,omitempty"`
}
type Workflow struct {
	RequirementRevisions map[string]int64           `json:"requirement_revisions,omitempty"` // Retain counters for deleted keys.
	Submissions          map[string]Submission      `json:"submissions,omitempty"`
	Revision             int64                      `json:"revision"`
	Versions             map[string]WorkflowVersion `json:"versions"`
	Draft                string                     `json:"draft,omitempty"`
	Approved             string                     `json:"approved,omitempty"`
	Assignments          map[string]Assignment      `json:"assignments"`
	Events               []WorkflowEvent            `json:"events"`
	Ready                bool                       `json:"ready"`
	Pending              *WorkflowDecision          `json:"pending,omitempty"`
}
type WorkflowDecision struct {
	SubmissionID string `json:"submission_id,omitempty"`
	Reviewer     string `json:"reviewer"`
	Action       string `json:"action"`
	Version      string `json:"version"`
	Assignment   string `json:"assignment,omitempty"`
	Reason       string `json:"reason,omitempty"`
	Key          string `json:"key"`
}
type WorkflowCommand struct {
	SubmissionID string             `json:"submission_id,omitempty"`
	DecisionID   string             `json:"-"`
	Decision     *WorkflowDecision  `json:"decision,omitempty"`
	Key          string             `json:"key" minLength:"1" maxLength:"128"`
	Expected     int64              `json:"expected" minimum:"0"`
	Action       string             `json:"action" enum:"draft,assign,submit,approve,accept,return,request,cancel"`
	Spec         *WorkflowVersion   `json:"spec,omitempty"`
	Version      string             `json:"version,omitempty"`
	AssignmentID string             `json:"assignment_id,omitempty"`
	Assignee     string             `json:"assignee,omitempty"`
	Requirements []string           `json:"requirements,omitempty"`
	Outcome      string             `json:"outcome,omitempty"`
	Criterion    string             `json:"criterion,omitempty"`
	Result       string             `json:"result,omitempty"`
	Check        string             `json:"check,omitempty"`
	Reason       string             `json:"reason,omitempty"`
	Annotations  []ReviewAnnotation `json:"annotations,omitempty"`
}
type WorkflowReceipt struct {
	Revision int64  `json:"revision"`
	Digest   string `json:"digest"`
}
type workflowRecord struct {
	Workflow
	Receipts map[string]WorkflowReceipt `json:"receipts"`
}

func digest(value any) string {
	data, _ := json.Marshal(value)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
func validKeys(keys []string, requirements map[string]string) bool {
	for _, k := range keys {
		if _, ok := requirements[k]; !ok {
			return false
		}
	}
	return true
}
func (v WorkflowVersion) valid() bool {
	if v.Requirements == nil || !validKeys(v.Editorial, v.Requirements) {
		return false
	}
	for k, text := range v.Requirements {
		if strings.TrimSpace(k) == "" || strings.TrimSpace(text) == "" {
			return false
		}
	}
	for _, q := range v.Questions {
		if strings.TrimSpace(q.Text) == "" || !validKeys(q.Requirements, v.Requirements) {
			return false
		}
	}
	for _, src := range v.Sources {
		if src.MaterialID == "" || src.Version == "" || src.Status == "" {
			return false
		}
	}
	return true
}

func (w *Workflow) apply(actor string, c WorkflowCommand, human bool) error {
	entry := WorkflowEvent{Actor: actor, Operation: c.Action, Assignment: c.AssignmentID, Version: c.Version, Revision: w.Revision + 1}
	a, exists := w.Assignments[c.AssignmentID]
	switch c.Action {
	case "request":
		d := c.Decision
		if d == nil || d.Reviewer == "" || d.Version == "" || d.Key != c.Key {
			return ErrWorkflowInput
		}
		if w.Pending != nil {
			return ErrConflict
		}
		switch d.Action {
		case "approve":
			if d.Version != w.Draft || d.Assignment != "" {
				return ErrConflict
			}
		case "accept", "return":
			a, ok := w.Assignments[d.Assignment]
			if !ok || a.Status != "review" || a.Version != d.Version {
				return ErrConflict
			}
			if a.SubmissionID == "" || d.SubmissionID != a.SubmissionID {
				return ErrConflict
			}
			if d.Action == "return" && strings.TrimSpace(d.Reason) == "" {
				return ErrWorkflowInput
			}
		default:
			return ErrWorkflowInput
		}
		w.Pending = d
	case "cancel":
		if w.Pending == nil {
			return ErrConflict
		}
	case "draft":
		if c.Spec == nil || !c.Spec.valid() || (len(c.Spec.Requirements) == 0 && w.Approved == "") {
			return ErrWorkflowInput
		}
		w.Draft = digest(*c.Spec)
		if w.Versions == nil {
			w.Versions = make(map[string]WorkflowVersion)
		}
		w.Versions[w.Draft] = *c.Spec
		entry.Version = w.Draft
	case "approve":
		if !human {
			return ErrWorkflowAuthority
		}
		if c.Version == "" || c.Version != w.Draft {
			return ErrConflict
		}
		if err := w.approveRequirements(c.Version); err != nil {
			return err
		}
		entry.RequirementRevisions = w.RequirementRevisions
		w.Approved = c.Version
	case "assign":
		if c.Version == "" || c.Version != w.Approved {
			return ErrConflict
		}
		if c.AssignmentID == "" || c.Outcome == "" || c.Criterion == "" || c.Assignee == "" || len(c.Requirements) == 0 || !validKeys(c.Requirements, w.Versions[c.Version].Requirements) {
			return ErrWorkflowInput
		}
		if exists && a.Status != "revisit" {
			return ErrConflict
		}
		if w.Assignments == nil {
			w.Assignments = make(map[string]Assignment)
		}
		plan := Assignment{ID: c.AssignmentID, Assignee: c.Assignee, Requirements: c.Requirements, Version: c.Version, Outcome: c.Outcome, Criterion: c.Criterion, Status: "assigned"}
		plan.Coverage = w.coverage(plan.Requirements)
		w.Assignments[c.AssignmentID] = plan
		entry.Plan = &plan
	case "submit":
		if !exists || a.Assignee != actor {
			return ErrWorkflowAuthority
		}
		if !slices.Contains([]string{"assigned", "returned", "review"}, a.Status) || c.Version != a.Version || len(a.Coverage) == 0 {
			return ErrConflict
		}
		if c.Result == "" || c.Check == "" {
			return ErrWorkflowInput
		}
		sub := Submission{ID: strconv.FormatInt(w.Revision+1, 10), AssignmentID: a.ID, Actor: actor, Criterion: a.Criterion, Version: a.Version, Coverage: a.Coverage, Result: c.Result, Check: c.Check}
		if w.Submissions == nil {
			w.Submissions = make(map[string]Submission)
		}
		w.Submissions[sub.ID] = sub
		a.SubmissionID, entry.SubmissionID = sub.ID, sub.ID
		a.Result, a.Check, a.Status = c.Result, c.Check, "review"
		entry.Evidence, entry.Check = c.Result, c.Check
		w.Assignments[a.ID] = a
	case "accept", "return":
		if !human {
			return ErrWorkflowAuthority
		}
		if !exists || a.Status != "review" || c.Version != a.Version || c.SubmissionID == "" || c.SubmissionID != a.SubmissionID {
			return ErrConflict
		}
		entry.SubmissionID = a.SubmissionID
		a.Status = "accepted"
		if c.Action == "return" {
			if strings.TrimSpace(c.Reason) == "" {
				return ErrWorkflowInput
			}
			a.Status = "returned"
		}
		entry.Evidence, entry.Check, entry.Reason = a.Result, a.Check, c.Reason
		w.Assignments[a.ID] = a
	default:
		return ErrWorkflowInput
	}
	if len(c.Annotations) > 0 {
		norm, err := NormalizeReviewAnnotations(c.Annotations)
		if err != nil {
			return ErrWorkflowInput
		}
		c.Annotations = norm
		entry.Annotations = norm
	}
	if c.DecisionID != "" {
		entry.DecisionID = c.DecisionID
		entry.DecisionDigest = digest(c)
	}
	if c.Action != "request" {
		w.Pending = nil
	}
	w.Events = append(w.Events, entry)
	w.Revision++
	w.Ready = w.ready()
	return nil
}

func (w Workflow) ready() bool {
	if w.Approved == "" || w.Approved != w.Draft {
		return false
	}
	version := w.Versions[w.Approved]
	for _, q := range version.Questions {
		if q.Blocking && q.Resolution == "" {
			return false
		}
	}
	covered := map[string]bool{}
	for _, a := range w.Assignments {
		if a.Status == "withdrawn" {
			continue
		}
		if a.Status != "accepted" {
			return false
		}
		for _, k := range a.Requirements {
			covered[k] = true
		}
	}
	for k := range version.Requirements {
		if !covered[k] {
			return false
		}
	}
	return true
}
