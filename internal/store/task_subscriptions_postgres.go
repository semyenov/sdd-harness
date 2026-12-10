package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store/dbgen"
)

func (s *PGStore) ensureHumanTaskSubscription(ctx context.Context, q *dbgen.Queries, taskUUID uuid.UUID, actorID string) error {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		return nil
	}
	_, err := q.UpsertTaskSubscription(ctx, dbgen.UpsertTaskSubscriptionParams{
		TaskID:            taskUUID,
		SubscriberAddress: actorID + "@human",
		SubscriberKind:    contracts.MailRecipientHuman,
		ActorID:           actorID,
		SessionID:         "",
		WorktreeKey:       "",
		Source:            TaskSubscriptionSourceAuto,
	})
	return err
}

func (s *PGStore) UpsertTaskSubscription(ctx context.Context, in TaskSubscriptionInput) (*TaskSubscription, error) {
	taskUUID, norm, err := normalizeTaskSubscriptionInput(in)
	if err != nil {
		return nil, err
	}
	row, err := s.q.UpsertTaskSubscription(ctx, dbgen.UpsertTaskSubscriptionParams{
		TaskID:            taskUUID,
		SubscriberAddress: norm.SubscriberAddress,
		SubscriberKind:    norm.SubscriberKind,
		ActorID:           norm.ActorID,
		SessionID:         norm.SessionID,
		WorktreeKey:       norm.WorktreeKey,
		Source:            norm.Source,
	})
	if err != nil {
		if isForeignKeyViolation(err) {
			return nil, fmt.Errorf("task or actor not found: %w", ErrNotFound)
		}
		return nil, err
	}
	out := TaskSubscription{
		TaskID:            row.TaskID.String(),
		SubscriberAddress: row.SubscriberAddress,
		SubscriberKind:    row.SubscriberKind,
		ActorID:           row.ActorID,
		SessionID:         row.SessionID,
		WorktreeKey:       row.WorktreeKey,
		Source:            row.Source,
		CreatedAt:         row.CreatedAt,
	}
	return &out, nil
}

func (s *PGStore) DeleteTaskSubscription(ctx context.Context, taskID, subscriberAddress string) error {
	taskUUID, err := uuid.Parse(strings.TrimSpace(taskID))
	if err != nil {
		return fmt.Errorf("invalid task_id: %w", err)
	}
	parsed, err := contracts.ParseMailAddress(subscriberAddress)
	if err != nil {
		return fmt.Errorf("invalid subscriber_address: %w", err)
	}
	return s.q.DeleteTaskSubscription(ctx, dbgen.DeleteTaskSubscriptionParams{
		TaskID:            taskUUID,
		SubscriberAddress: parsed.Raw,
	})
}

func (s *PGStore) ListTaskSubscriptions(ctx context.Context, taskID string) ([]TaskSubscription, error) {
	taskUUID, err := uuid.Parse(strings.TrimSpace(taskID))
	if err != nil {
		return nil, fmt.Errorf("invalid task_id: %w", err)
	}
	rows, err := s.q.ListTaskSubscriptions(ctx, taskUUID)
	if err != nil {
		return nil, err
	}
	out := make([]TaskSubscription, 0, len(rows))
	for _, r := range rows {
		out = append(out, TaskSubscription{
			TaskID:            r.TaskID.String(),
			SubscriberAddress: r.SubscriberAddress,
			SubscriberKind:    r.SubscriberKind,
			ActorID:           r.ActorID,
			SessionID:         r.SessionID,
			WorktreeKey:       r.WorktreeKey,
			Source:            r.Source,
			CreatedAt:         r.CreatedAt,
		})
	}
	return out, nil
}

func (s *PGStore) ListSubscribedTaskIDs(ctx context.Context, subscriberAddress string) ([]string, error) {
	parsed, err := contracts.ParseMailAddress(subscriberAddress)
	if err != nil {
		return nil, fmt.Errorf("invalid subscriber_address: %w", err)
	}
	ids, err := s.q.ListSubscribedTaskIDs(ctx, parsed.Raw)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.String())
	}
	return out, nil
}

func (s *PGStore) LinkProposalTask(ctx context.Context, proposalID, taskID string) error {
	proposalID = strings.TrimSpace(proposalID)
	if proposalID == "" {
		return fmt.Errorf("proposal_id is required")
	}
	taskUUID, err := uuid.Parse(strings.TrimSpace(taskID))
	if err != nil {
		return fmt.Errorf("invalid task_id: %w", err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := s.q.WithTx(tx)
	nProp, err := qtx.LinkProposalTaskProposal(ctx, dbgen.LinkProposalTaskProposalParams{
		TaskID:     taskUUID,
		ProposalID: proposalID,
	})
	if err != nil {
		if isForeignKeyViolation(err) {
			return fmt.Errorf("proposal or task not found: %w", ErrNotFound)
		}
		return err
	}
	if nProp == 0 {
		return ErrConflict
	}
	nTask, err := qtx.LinkProposalTaskRow(ctx, dbgen.LinkProposalTaskRowParams{
		ProposalID: &proposalID,
		TaskID:     taskUUID,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return ErrConflict
		}
		if isForeignKeyViolation(err) {
			return fmt.Errorf("proposal or task not found: %w", ErrNotFound)
		}
		return err
	}
	if nTask == 0 {
		return ErrConflict
	}
	return tx.Commit(ctx)
}
