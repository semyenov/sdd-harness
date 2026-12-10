package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func (m *MemoryStore) UpsertTaskSubscription(_ context.Context, in TaskSubscriptionInput) (*TaskSubscription, error) {
	taskUUID, norm, err := normalizeTaskSubscriptionInput(in)
	if err != nil {
		return nil, err
	}
	taskID := taskUUID.String()

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.tasks[taskID]; !ok {
		return nil, fmt.Errorf("task %q: %w", taskID, ErrNotFound)
	}
	if _, ok := m.actors[norm.ActorID]; !ok {
		return nil, fmt.Errorf("actor %q: %w", norm.ActorID, ErrNotFound)
	}
	if m.taskSubscriptions == nil {
		m.taskSubscriptions = make(map[string]map[string]TaskSubscription)
	}
	byAddr := m.taskSubscriptions[taskID]
	if byAddr == nil {
		byAddr = make(map[string]TaskSubscription)
		m.taskSubscriptions[taskID] = byAddr
	}
	if existing, ok := byAddr[norm.SubscriberAddress]; ok {
		if norm.SessionID != "" {
			existing.SessionID = norm.SessionID
		}
		if norm.WorktreeKey != "" {
			existing.WorktreeKey = norm.WorktreeKey
		}
		if norm.Source == TaskSubscriptionSourceManual {
			existing.Source = TaskSubscriptionSourceManual
		}
		byAddr[norm.SubscriberAddress] = existing
		cp := existing
		return &cp, nil
	}
	norm.CreatedAt = m.nowUTC()
	byAddr[norm.SubscriberAddress] = norm
	cp := norm
	return &cp, nil
}

func (m *MemoryStore) DeleteTaskSubscription(_ context.Context, taskID, subscriberAddress string) error {
	taskUUID, err := uuid.Parse(strings.TrimSpace(taskID))
	if err != nil {
		return fmt.Errorf("invalid task_id: %w", err)
	}
	parsed, err := contracts.ParseMailAddress(subscriberAddress)
	if err != nil {
		return fmt.Errorf("invalid subscriber_address: %w", err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if byAddr := m.taskSubscriptions[taskUUID.String()]; byAddr != nil {
		delete(byAddr, parsed.Raw)
	}
	return nil
}

func (m *MemoryStore) ListTaskSubscriptions(_ context.Context, taskID string) ([]TaskSubscription, error) {
	taskUUID, err := uuid.Parse(strings.TrimSpace(taskID))
	if err != nil {
		return nil, fmt.Errorf("invalid task_id: %w", err)
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	byAddr := m.taskSubscriptions[taskUUID.String()]
	out := make([]TaskSubscription, 0, len(byAddr))
	for _, sub := range byAddr {
		out = append(out, sub)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].SubscriberAddress < out[j].SubscriberAddress
	})
	return out, nil
}

func (m *MemoryStore) ListSubscribedTaskIDs(_ context.Context, subscriberAddress string) ([]string, error) {
	parsed, err := contracts.ParseMailAddress(subscriberAddress)
	if err != nil {
		return nil, fmt.Errorf("invalid subscriber_address: %w", err)
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	type item struct {
		taskID string
		sub    TaskSubscription
	}
	var matched []item
	for taskID, byAddr := range m.taskSubscriptions {
		if sub, ok := byAddr[parsed.Raw]; ok {
			matched = append(matched, item{taskID: taskID, sub: sub})
		}
	}
	sort.Slice(matched, func(i, j int) bool {
		return matched[i].sub.CreatedAt.After(matched[j].sub.CreatedAt)
	})
	out := make([]string, 0, len(matched))
	for _, it := range matched {
		out = append(out, it.taskID)
	}
	return out, nil
}

func (m *MemoryStore) LinkProposalTask(_ context.Context, proposalID, taskID string) error {
	proposalID = strings.TrimSpace(proposalID)
	if proposalID == "" {
		return errors.New("proposal_id is required")
	}
	taskUUID, err := uuid.Parse(strings.TrimSpace(taskID))
	if err != nil {
		return fmt.Errorf("invalid task_id: %w", err)
	}
	tid := taskUUID.String()

	m.mu.Lock()
	defer m.mu.Unlock()

	pr, ok := m.proposals[proposalID]
	if !ok {
		return fmt.Errorf("proposal %q: %w", proposalID, ErrNotFound)
	}
	task, ok := m.tasks[tid]
	if !ok {
		return fmt.Errorf("task %q: %w", tid, ErrNotFound)
	}
	if pr.TaskUUID != "" && pr.TaskUUID != tid {
		return ErrConflict
	}
	if task.SourceProposalID != "" && task.SourceProposalID != proposalID {
		return ErrConflict
	}
	for otherID, other := range m.tasks {
		if otherID != tid && other.SourceProposalID == proposalID {
			return ErrConflict
		}
	}
	pr.TaskUUID = tid
	m.proposals[proposalID] = pr
	task.SourceProposalID = proposalID
	task.UpdatedAt = m.nowUTC()
	m.tasks[tid] = task
	return nil
}
