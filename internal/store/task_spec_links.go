package store

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func parseTaskUUIDLookup(raw string) (uuid.UUID, bool) {
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return uuid.Nil, false
	}
	return id, true
}

const (
	TaskSpecLinkRoleImplements = "implements"
	TaskSpecLinkRoleVerifies   = "verifies"
	TaskSpecLinkRoleDocuments  = "documents"
	TaskSpecLinkRoleRefines    = "refines"

	ScenarioEvidenceStatusPassing = "passing"
	ScenarioEvidenceStatusFailing = "failing"
	ScenarioEvidenceStatusPending = "pending"

	scenarioEvidenceKeyPrefix = "scenario_evidence:"
)

// TaskSpecLink связывает командную задачу с конкретной ревизией спецификации,
// требованиями и сценариями приемки.
type TaskSpecLink struct {
	ID              string    `json:"id"`
	TaskID          string    `json:"task_id"`
	SpecID          string    `json:"spec_id"`
	SpecRevision    int       `json:"spec_revision"`
	SpecSHA256      string    `json:"spec_sha256"`
	RequirementRefs []string  `json:"requirement_refs"`
	ScenarioIDs     []string  `json:"scenario_ids"`
	LinkRole        string    `json:"link_role"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// ScenarioEvidenceEntry фиксирует одно подтверждение сценария приемки для конкретной
// пары (spec_revision, spec_sha256).
type ScenarioEvidenceEntry struct {
	SpecID         string    `json:"spec_id"`
	SpecRevision   int       `json:"spec_revision"`
	SpecSHA256     string    `json:"spec_sha256"`
	ScenarioID     string    `json:"scenario_id"`
	RequirementRef string    `json:"requirement_ref,omitempty"`
	Status         string    `json:"status"`
	EvidenceHash   string    `json:"evidence_hash"`
	CommitSHA      string    `json:"commit_sha,omitempty"`
	AdmissionID    string    `json:"admission_id,omitempty"`
	ActorID        string    `json:"actor_id,omitempty"`
	Note           string    `json:"note,omitempty"`
	VerifiedAt     time.Time `json:"verified_at"`
}

// ScenarioEvidenceRecord хранит историю всех проверок сценария по задаче и спецификации
// поверх таблицы task_assignments(task_id, requirement_ref, coverage_json).
type ScenarioEvidenceRecord struct {
	TaskID         string                  `json:"task_id"`
	SpecID         string                  `json:"spec_id"`
	ScenarioID     string                  `json:"scenario_id"`
	RequirementRef string                  `json:"requirement_ref,omitempty"`
	LatestStatus   string                  `json:"latest_status"`
	History        []ScenarioEvidenceEntry `json:"history"`
	UpdatedAt      time.Time               `json:"updated_at"`
}

// TaskSpecLinkStore управляет связями задач со спецификациями, задача-привязанными admissions
// и историей подтверждений сценариев по ревизиям спецификаций.
type TaskSpecLinkStore interface {
	UpsertTaskSpecLink(ctx context.Context, link TaskSpecLink) (*TaskSpecLink, error)
	DeleteTaskSpecLink(ctx context.Context, taskID, specID string) (bool, error)
	ListTaskSpecLinks(ctx context.Context, taskID string) ([]TaskSpecLink, error)
	ListSpecTaskLinks(ctx context.Context, specID string) ([]TaskSpecLink, error)
	ListTaskAdmissions(ctx context.Context, taskID string, limit int) ([]contracts.Admission, error)

	RecordTaskScenarioEvidence(ctx context.Context, taskID string, entry ScenarioEvidenceEntry) (*ScenarioEvidenceRecord, error)
	ListTaskScenarioEvidence(ctx context.Context, taskID string) ([]ScenarioEvidenceRecord, error)
	ListSpecScenarioEvidence(ctx context.Context, specID string) ([]ScenarioEvidenceRecord, error)
}

// NormalizeTaskSpecLinkRole нормализует роль связи с безопасным значением по умолчанию.
func NormalizeTaskSpecLinkRole(raw string) (string, bool) {
	role := strings.TrimSpace(strings.ToLower(raw))
	if role == "" {
		return TaskSpecLinkRoleImplements, true
	}
	switch role {
	case TaskSpecLinkRoleImplements, TaskSpecLinkRoleVerifies, TaskSpecLinkRoleDocuments, TaskSpecLinkRoleRefines:
		return role, true
	default:
		return "", false
	}
}

// NormalizeScenarioEvidenceStatus проверяет допустимость статуса подтверждения сценария.
func NormalizeScenarioEvidenceStatus(raw string) (string, bool) {
	switch strings.TrimSpace(strings.ToLower(raw)) {
	case ScenarioEvidenceStatusPassing:
		return ScenarioEvidenceStatusPassing, true
	case ScenarioEvidenceStatusFailing:
		return ScenarioEvidenceStatusFailing, true
	case ScenarioEvidenceStatusPending:
		return ScenarioEvidenceStatusPending, true
	default:
		return "", false
	}
}

// NormalizeStringSet очищает, дедуплицирует и сортирует срез строковых идентификаторов.
func NormalizeStringSet(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}

func scenarioEvidenceAssignmentKey(specID, scenarioID string) string {
	return scenarioEvidenceKeyPrefix + strings.TrimSpace(specID) + ":" + strings.TrimSpace(scenarioID)
}

type scenarioEvidenceCoveragePayload struct {
	Kind           string                  `json:"kind"`
	SpecID         string                  `json:"spec_id"`
	ScenarioID     string                  `json:"scenario_id"`
	RequirementRef string                  `json:"requirement_ref,omitempty"`
	LatestStatus   string                  `json:"latest_status"`
	History        []ScenarioEvidenceEntry `json:"history"`
}

func decodeScenarioEvidencePayload(taskID string, raw []byte, updatedAt time.Time) (ScenarioEvidenceRecord, bool, error) {
	if len(raw) == 0 {
		return ScenarioEvidenceRecord{}, false, nil
	}
	var payload scenarioEvidenceCoveragePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return ScenarioEvidenceRecord{}, false, err
	}
	if payload.Kind != "scenario_evidence" {
		return ScenarioEvidenceRecord{}, false, nil
	}
	if payload.History == nil {
		payload.History = []ScenarioEvidenceEntry{}
	}
	return ScenarioEvidenceRecord{
		TaskID:         taskID,
		SpecID:         payload.SpecID,
		ScenarioID:     payload.ScenarioID,
		RequirementRef: payload.RequirementRef,
		LatestStatus:   payload.LatestStatus,
		History:        payload.History,
		UpdatedAt:      updatedAt,
	}, true, nil
}

func mergeScenarioEvidenceRecord(taskID string, existing *ScenarioEvidenceRecord, entry ScenarioEvidenceEntry, now time.Time) (ScenarioEvidenceRecord, []byte, error) {
	rec := ScenarioEvidenceRecord{
		TaskID:         taskID,
		SpecID:         strings.TrimSpace(entry.SpecID),
		ScenarioID:     strings.TrimSpace(entry.ScenarioID),
		RequirementRef: strings.TrimSpace(entry.RequirementRef),
		LatestStatus:   entry.Status,
		History:        []ScenarioEvidenceEntry{},
		UpdatedAt:      now,
	}
	if existing != nil {
		rec.History = slices.Clone(existing.History)
		if rec.RequirementRef == "" {
			rec.RequirementRef = existing.RequirementRef
		}
	}
	entry.SpecID = rec.SpecID
	entry.ScenarioID = rec.ScenarioID
	entry.RequirementRef = strings.TrimSpace(entry.RequirementRef)
	entry.SpecSHA256 = strings.TrimSpace(entry.SpecSHA256)
	entry.EvidenceHash = strings.TrimSpace(entry.EvidenceHash)
	entry.CommitSHA = strings.TrimSpace(entry.CommitSHA)
	entry.AdmissionID = strings.TrimSpace(entry.AdmissionID)
	entry.ActorID = strings.TrimSpace(entry.ActorID)
	entry.Note = strings.TrimSpace(entry.Note)
	if entry.VerifiedAt.IsZero() {
		entry.VerifiedAt = now
	}
	rec.History = append(rec.History, entry)

	payload := scenarioEvidenceCoveragePayload{
		Kind:           "scenario_evidence",
		SpecID:         rec.SpecID,
		ScenarioID:     rec.ScenarioID,
		RequirementRef: rec.RequirementRef,
		LatestStatus:   rec.LatestStatus,
		History:        rec.History,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return ScenarioEvidenceRecord{}, nil, fmt.Errorf("marshal scenario evidence payload: %w", err)
	}
	return rec, raw, nil
}

func cloneTaskSpecLink(l TaskSpecLink) TaskSpecLink {
	cp := l
	cp.RequirementRefs = slices.Clone(l.RequirementRefs)
	if cp.RequirementRefs == nil {
		cp.RequirementRefs = []string{}
	}
	cp.ScenarioIDs = slices.Clone(l.ScenarioIDs)
	if cp.ScenarioIDs == nil {
		cp.ScenarioIDs = []string{}
	}
	return cp
}

func cloneScenarioEvidenceRecord(r ScenarioEvidenceRecord) ScenarioEvidenceRecord {
	cp := r
	cp.History = slices.Clone(r.History)
	if cp.History == nil {
		cp.History = []ScenarioEvidenceEntry{}
	}
	return cp
}
