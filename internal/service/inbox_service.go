package service

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// InboxStore is a narrow subset of store.Repository used for unified inbox assembly.
type InboxStore interface {
	ListSubscribedTaskIDs(ctx context.Context, recipientAddress string) ([]string, error)
	ListAgentLeases(ctx context.Context, filter store.AgentLeaseFilter) ([]store.AgentLease, error)
	GetTask(ctx context.Context, id string) (*contracts.Task, error)
	ListTasks(ctx context.Context, filter store.TaskFilter) ([]contracts.Task, error)
	ListWorkflows(ctx context.Context, taskIDs []string) (map[string]store.Workflow, error)
	ReadWorkflow(ctx context.Context, taskID string) (store.Workflow, error)
}

// InboxExecutor describes the caller's execution identity passed from HTTP/MCP middleware.
type InboxExecutor struct {
	Kind          string
	AgentKind     string
	SessionID     string
	ExplicitHuman bool
}

// InboxViewer describes the resolved mail identity of the caller (human vs agent).
type InboxViewer struct {
	ActorID     string
	Kind        string // human | agent
	AgentKind   string
	SessionID   string
	WorktreeKey string
	Address     string
}

// InboxQuery carries normalized filter parameters for unified inbox assembly.
type InboxQuery struct {
	Scope        string
	GateFilter   string
	FilterTaskID string
	Query        string
	Limit        int
}

// InboxContext holds the preloaded viewer, agent task context, and batch-loaded tasks/workflows.
type InboxContext struct {
	Actor               *store.Actor
	IsAdmin             bool
	Query               InboxQuery
	Viewer              InboxViewer
	AgentContextTaskIDs map[string]bool
	Tasks               *InboxTaskCache
}

// InboxTaskCache caches batch-loaded tasks and workflows to avoid N+1 store lookups.
type InboxTaskCache struct {
	repo      InboxStore
	taskCache map[string]*contracts.Task
	wfCache   map[string]store.Workflow
}

// GetTask returns a task from cache or loads it on demand.
func (c *InboxTaskCache) GetTask(ctx context.Context, id string) *contracts.Task {
	if c == nil || id == "" {
		return nil
	}
	if t, ok := c.taskCache[id]; ok {
		return t
	}
	if c.repo == nil {
		return nil
	}
	t, _ := c.repo.GetTask(ctx, id)
	c.taskCache[id] = t
	return t
}

// GetWorkflow returns a workflow from cache or loads it on demand.
func (c *InboxTaskCache) GetWorkflow(ctx context.Context, id string) store.Workflow {
	if c == nil || id == "" {
		return store.Workflow{}
	}
	if wf, ok := c.wfCache[id]; ok {
		return wf
	}
	if c.repo == nil {
		return store.Workflow{}
	}
	wf, _ := c.repo.ReadWorkflow(ctx, id)
	c.wfCache[id] = wf
	return wf
}

// TasksList returns the cached tasks slice in deterministic iteration order of the initial batch.
func (c *InboxTaskCache) CachedTasks() []*contracts.Task {
	if c == nil {
		return nil
	}
	out := make([]*contracts.Task, 0, len(c.taskCache))
	for _, t := range c.taskCache {
		if t != nil {
			out = append(out, t)
		}
	}
	return out
}

// InboxService encapsulates domain orchestration for unified inbox assembly.
type InboxService struct {
	store InboxStore
}

// NewInboxService creates an InboxService backed by a narrow InboxStore.
func NewInboxService(repo InboxStore) *InboxService {
	return &InboxService{store: repo}
}

// NormalizeGateFilter normalizes a gate filter string to L0/L1/L2/L3 or empty string.
func NormalizeGateFilter(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case store.GateLevelL0:
		return store.GateLevelL0
	case store.GateLevelL1:
		return store.GateLevelL1
	case store.GateLevelL2:
		return store.GateLevelL2
	case store.GateLevelL3:
		return store.GateLevelL3
	default:
		return ""
	}
}

// GatePriorityRank returns the numeric priority rank for a gate level (0..3).
func GatePriorityRank(level string) int {
	switch strings.ToUpper(strings.TrimSpace(level)) {
	case store.GateLevelL3:
		return 3
	case store.GateLevelL2:
		return 2
	case store.GateLevelL1:
		return 1
	default:
		return 0
	}
}

// MatchesGateFilter reports whether itemGate satisfies the requested gateFilter.
func MatchesGateFilter(itemGate, gateFilter string) bool {
	gateFilter = NormalizeGateFilter(gateFilter)
	switch gateFilter {
	case "":
		return true
	case store.GateLevelL0:
		return strings.EqualFold(strings.TrimSpace(itemGate), store.GateLevelL0)
	case store.GateLevelL1:
		return GatePriorityRank(itemGate) >= 1
	case store.GateLevelL2:
		return GatePriorityRank(itemGate) >= 2
	case store.GateLevelL3:
		return GatePriorityRank(itemGate) >= 3
	default:
		return strings.EqualFold(strings.TrimSpace(itemGate), gateFilter)
	}
}

// NormalizeQuery clamps limits (1..200), normalizes gate/query strings, and validates FilterTaskID.
// Returns ok=false when FilterTaskID is non-empty and not a valid UUID.
func NormalizeQuery(in InboxQuery) (InboxQuery, bool) {
	out := in
	if out.FilterTaskID != "" {
		parsed, err := uuid.Parse(out.FilterTaskID)
		if err != nil {
			return out, false
		}
		out.FilterTaskID = parsed.String()
	}
	out.Query = strings.TrimSpace(out.Query)
	out.GateFilter = NormalizeGateFilter(out.GateFilter)
	if out.Limit <= 0 {
		out.Limit = 100
	}
	if out.Limit > 200 {
		out.Limit = 200
	}
	return out, true
}

// ResolveViewer determines the mail identity of the caller (human vs agent).
func (s *InboxService) ResolveViewer(ctx context.Context, actor *store.Actor, authMode string, exec InboxExecutor) InboxViewer {
	v := InboxViewer{
		ActorID: actor.ID,
		Kind:    contracts.MailRecipientHuman,
		Address: contracts.FormatHumanMailAddress(actor.ID),
	}
	if authMode == "cookie" || exec.ExplicitHuman {
		return v
	}
	if exec.Kind == contracts.ExecutorAgent || exec.SessionID != "" {
		v.Kind = contracts.MailRecipientAgent
		v.AgentKind = exec.AgentKind
		v.SessionID = exec.SessionID
		if v.SessionID != "" && s != nil && s.store != nil {
			if leases, err := s.store.ListAgentLeases(ctx, store.AgentLeaseFilter{ActiveOnly: true, Limit: 200}); err == nil {
				for _, l := range leases {
					if strings.TrimSpace(l.SessionID) == v.SessionID {
						v.WorktreeKey = contracts.SanitizeWorktreeKey(l.WorktreeKey)
						if v.AgentKind == "" {
							v.AgentKind = contracts.SanitizeAgentKind(l.AgentKind)
						}
						break
					}
				}
			}
		}
		v.Address = contracts.FormatAgentMailAddress(v.AgentKind, v.WorktreeKey, actor.ID)
	}
	return v
}

// LoadAgentContextTaskIDs loads subscribed and actively leased task IDs for an agent viewer.
func (s *InboxService) LoadAgentContextTaskIDs(ctx context.Context, viewer InboxViewer) map[string]bool {
	ids := make(map[string]bool)
	if viewer.Kind != contracts.MailRecipientAgent || s == nil || s.store == nil {
		return ids
	}
	if viewer.Address != "" {
		if subIDs, err := s.store.ListSubscribedTaskIDs(ctx, viewer.Address); err == nil {
			for _, tid := range subIDs {
				ids[tid] = true
			}
		}
	}
	if viewer.SessionID != "" || viewer.WorktreeKey != "" {
		if leases, err := s.store.ListAgentLeases(ctx, store.AgentLeaseFilter{ActiveOnly: true, Limit: 200}); err == nil {
			for _, l := range leases {
				if l.TaskID == "" {
					continue
				}
				if (viewer.SessionID != "" && l.SessionID == viewer.SessionID) ||
					(viewer.WorktreeKey != "" && l.WorktreeKey == viewer.WorktreeKey) {
					ids[l.TaskID] = true
				}
			}
		}
	}
	return ids
}

// LoadTasksAndWorkflows batch-loads tasks and their workflows without N+1 queries.
func (s *InboxService) LoadTasksAndWorkflows(ctx context.Context, filterTaskID, query string) (*InboxTaskCache, []contracts.Task, error) {
	var tasks []contracts.Task
	var err error
	if filterTaskID != "" {
		if t, gErr := s.store.GetTask(ctx, filterTaskID); gErr == nil && t != nil {
			tasks = []contracts.Task{*t}
		} else if gErr != nil && !errors.Is(gErr, store.ErrNotFound) {
			return nil, nil, gErr
		}
	} else {
		tasks, err = s.store.ListTasks(ctx, store.TaskFilter{Limit: 200})
		if err != nil {
			return nil, nil, err
		}
		if query != "" {
			if qTasks, qErr := s.store.ListTasks(ctx, store.TaskFilter{Query: query, Limit: 200}); qErr == nil && len(qTasks) > 0 {
				seenTask := make(map[string]struct{}, len(tasks))
				for i := range tasks {
					seenTask[tasks[i].ID] = struct{}{}
				}
				for _, qt := range qTasks {
					if _, dup := seenTask[qt.ID]; !dup {
						seenTask[qt.ID] = struct{}{}
						tasks = append(tasks, qt)
					}
				}
			}
		}
	}
	taskCache := make(map[string]*contracts.Task, len(tasks))
	taskIDs := make([]string, 0, len(tasks))
	for i := range tasks {
		t := tasks[i]
		taskCache[t.ID] = &t
		taskIDs = append(taskIDs, t.ID)
	}
	wfCache, wfErr := s.store.ListWorkflows(ctx, taskIDs)
	if wfErr != nil || wfCache == nil {
		wfCache = make(map[string]store.Workflow)
	}
	return &InboxTaskCache{
		repo:      s.store,
		taskCache: taskCache,
		wfCache:   wfCache,
	}, tasks, nil
}

// PrepareContext validates the actor and query, resolves viewer/agent context, and batch-loads tasks/workflows.
// Returns (nil, nil, nil) when the actor is nil/inactive or FilterTaskID is not a valid UUID.
func (s *InboxService) PrepareContext(ctx context.Context, actor *store.Actor, authMode string, exec InboxExecutor, in InboxQuery) (*InboxContext, []contracts.Task, error) {
	if actor == nil || !actor.Active {
		return nil, nil, nil
	}
	q, ok := NormalizeQuery(in)
	if !ok {
		return nil, nil, nil
	}
	viewer := s.ResolveViewer(ctx, actor, authMode, exec)
	agentTaskIDs := s.LoadAgentContextTaskIDs(ctx, viewer)
	cache, tasks, err := s.LoadTasksAndWorkflows(ctx, q.FilterTaskID, q.Query)
	if err != nil {
		return nil, nil, err
	}
	return &InboxContext{
		Actor:               actor,
		IsAdmin:             actor.Role == contracts.RoleAdmin,
		Query:               q,
		Viewer:              viewer,
		AgentContextTaskIDs: agentTaskIDs,
		Tasks:               cache,
	}, tasks, nil
}
