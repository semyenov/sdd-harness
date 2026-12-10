package service

import (
	"context"
	"errors"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type stubThreadStore struct {
	task          *contracts.Task
	taskErr       error
	messagesCalls int
}

func (s *stubThreadStore) GetTask(context.Context, string) (*contracts.Task, error) {
	return s.task, s.taskErr
}
func (s *stubThreadStore) ListTaskMessages(context.Context, store.TaskMessageFilter) ([]store.TaskMessage, error) {
	s.messagesCalls++
	return []store.TaskMessage{{ID: "m1"}}, nil
}
func (s *stubThreadStore) ListActionPages(context.Context, store.ActionPageFilter) ([]store.ActionPage, error) {
	return []store.ActionPage{{ID: "p1"}}, nil
}
func (s *stubThreadStore) ListActors(context.Context) ([]store.Actor, error) {
	return []store.Actor{{ID: "a1", Name: "Alice", Active: true}}, nil
}
func (s *stubThreadStore) ReadWorkflow(context.Context, string) (store.Workflow, error) {
	return store.Workflow{}, nil
}

func TestThreadService_LoadThreadBundle_NotFoundShortCircuits(t *testing.T) {
	repo := &stubThreadStore{taskErr: store.ErrNotFound}
	svc := NewThreadService(repo)

	bundle, err := svc.LoadThreadBundle(context.Background(), "missing", "u1", false)
	if !errors.Is(err, store.ErrNotFound) || bundle != nil {
		t.Fatalf("expected ErrNotFound and nil bundle, got bundle=%v err=%v", bundle, err)
	}
	if repo.messagesCalls != 0 {
		t.Fatalf("expected no dependent queries when task not found, got %d", repo.messagesCalls)
	}
}

func TestThreadService_LoadThreadBundle_Success(t *testing.T) {
	repo := &stubThreadStore{task: &contracts.Task{ID: "t1", Title: "Demo"}}
	svc := NewThreadService(repo)

	bundle, err := svc.LoadThreadBundle(context.Background(), "t1", "u1", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bundle.Task.ID != "t1" || len(bundle.Messages) != 1 || len(bundle.ActionPages) != 1 || len(bundle.Actors) != 1 {
		t.Fatalf("unexpected bundle: %+v", bundle)
	}
}
