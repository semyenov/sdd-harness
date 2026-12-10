package service

import (
	"context"
	"errors"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// ThreadStore is a narrow subset of store.Repository used to load a task thread bundle.
type ThreadStore interface {
	GetTask(ctx context.Context, id string) (*contracts.Task, error)
	ListTaskMessages(ctx context.Context, filter store.TaskMessageFilter) ([]store.TaskMessage, error)
	ListActionPages(ctx context.Context, filter store.ActionPageFilter) ([]store.ActionPage, error)
	ListActors(ctx context.Context) ([]store.Actor, error)
	ReadWorkflow(ctx context.Context, taskID string) (store.Workflow, error)
}

// ThreadBundle holds the core persistence records required to render a task thread.
type ThreadBundle struct {
	Task        *contracts.Task
	Messages    []store.TaskMessage
	ActionPages []store.ActionPage
	Actors      []store.Actor
	Workflow    store.Workflow
}

// ThreadService encapsulates domain data loading for task thread views.
type ThreadService struct {
	store ThreadStore
}

// NewThreadService creates a ThreadService backed by a narrow ThreadStore.
func NewThreadService(repo ThreadStore) *ThreadService {
	return &ThreadService{store: repo}
}

// LoadThreadBundle loads the task and its ACL-filtered messages, action pages, actors, and workflow.
// If GetTask returns an error (including store.ErrNotFound), no dependent queries are issued.
func (s *ThreadService) LoadThreadBundle(ctx context.Context, taskID, viewerID string, viewerAdmin bool) (*ThreadBundle, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("thread store unavailable")
	}
	task, err := s.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	msgs, err := s.store.ListTaskMessages(ctx, store.TaskMessageFilter{
		TaskID:        task.ID,
		ViewerActorID: viewerID,
		ViewerIsAdmin: viewerAdmin,
		EnforceACL:    true,
		Limit:         500,
	})
	if err != nil {
		return nil, err
	}
	pages, err := s.store.ListActionPages(ctx, store.ActionPageFilter{
		TaskID:        task.ID,
		ViewerActorID: viewerID,
		ViewerIsAdmin: viewerAdmin,
		EnforceACL:    true,
		Limit:         100,
	})
	if err != nil {
		return nil, err
	}
	actors, _ := s.store.ListActors(ctx)
	wf, _ := s.store.ReadWorkflow(ctx, task.ID)
	return &ThreadBundle{
		Task:        task,
		Messages:    msgs,
		ActionPages: pages,
		Actors:      actors,
		Workflow:    wf,
	}, nil
}
