package harness

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

// SessionBinding сохраняет метаданные SDD-сессии внутри worktree (.context/session.json).
type SessionBinding struct {
	SessionID              string             `json:"session_id"`
	ActorID                string             `json:"actor_id"`
	RepoName               string             `json:"repo_name"`
	WorktreeRoot           string             `json:"worktree_root"`
	Phase                  contracts.SDDPhase `json:"phase"`
	SpecID                 string             `json:"spec_id,omitempty"`
	SpecSlug               string             `json:"spec_slug,omitempty"`
	SpecTitle              string             `json:"spec_title,omitempty"`
	SpecSHA256             string             `json:"spec_sha256,omitempty"`
	SpecApproved           bool               `json:"spec_approved"`
	PinnedSpecPath         string             `json:"pinned_spec_path,omitempty"`
	SpecDrifted            bool               `json:"spec_drifted"`
	LastSeenSeq            int64              `json:"last_seen_seq"`
	PendingDelta           string             `json:"pending_delta,omitempty"`
	StopRetries            int                `json:"stop_retries"`
	MaxStopRetries         int                `json:"max_stop_retries,omitempty"`
	TaskID                 string             `json:"task_id,omitempty"`
	TaskKey                string             `json:"task_key,omitempty"`
	TaskTitle              string             `json:"task_title,omitempty"`
	TaskRepoName           string             `json:"task_repo_name,omitempty"`
	TaskRepoRole           string             `json:"task_repo_role,omitempty"`
	TaskRepoPath           string             `json:"task_repo_path,omitempty"`
	TaskDocPath            string             `json:"task_doc_path,omitempty"`
	TaskURI                string             `json:"task_uri,omitempty"`
	TargetRepoPath         string             `json:"target_repo_path,omitempty"`
	AgentConversationID    string             `json:"agent_conversation_id,omitempty"`
	AgentConversationOwner string             `json:"agent_conversation_owner,omitempty"`
	LeaseReleasedAt        string             `json:"lease_released_at,omitempty"`
	Branch                 string             `json:"branch,omitempty"`
	LastAgentKind          hookwire.AgentKind `json:"-"`
	LastHookSessionID      string             `json:"-"`
	LastActivitySummary    string             `json:"-"`
	LastDiskOwnerSig       string             `json:"-"`
	IsBusy                 bool               `json:"-"`
	LeaseReleased          bool               `json:"-"`
	LastActiveAt           time.Time          `json:"-"`
	LastGuidedFingerprint  string             `json:"-"`
	HubChecked             bool               `json:"-"`
	LastHubSpecs           map[string]string  `json:"-"`
	LastHubProposals       map[string]string  `json:"-"`
	LastHubSummary         string             `json:"-"`
	PendingNotices         []string           `json:"-"`
	AgentWrittenHashes     map[string]string  `json:"-"`
	ObservedFileHashes     map[string]string  `json:"-"`
	AgentWriteSeqs         map[string]uint64  `json:"-"`
	WriteSeq               uint64             `json:"-"`
	LastKnownMainSHA       string             `json:"-"`
	IsFallback             bool               `json:"-"`
}

// HubSpecDigest содержит легкие метаданные спецификации в control-plane без тела документа.
type HubSpecDigest struct {
	Slug           string
	Status         string
	Revision       int64
	ApprovedSHA256 string
	CurrentSHA256  string
}

// HubProposalDigest содержит легкие метаданные утвержденного предложения в control-plane.
type HubProposalDigest struct {
	ID         string
	Kind       string
	Title      string
	BlobSHA256 string
}

// HubSnapshot представляет легкий снимок состояния control-plane для проверки обновлений на BeforeTurn.
type HubSnapshot struct {
	Specs             []HubSpecDigest
	ApprovedProposals []HubProposalDigest
}

// ContextHint -- краткая ссылка, возвращаемая при Just-in-Time поиске тикетов на BeforeTurn.
type ContextHint struct {
	Title     string `json:"title"`
	VikingURI string `json:"viking_uri"`
	Zone      string `json:"zone,omitempty"`
}

// EngineCallbacks позволяет harnessd загружать события аудита, admissions и выполнять быстрый поиск контекста.
type EngineCallbacks struct {
	OnAudit            func(ctx context.Context, ev contracts.AuditEvent)
	OnAdmission        func(ctx context.Context, adm contracts.Admission) error
	OnLookupContext    func(ctx context.Context, query string) ([]ContextHint, error)
	OnFetchContextPack func(ctx context.Context, sess SessionBinding) ([]ContextMaterial, error)
	OnCheckHubUpdates  func(ctx context.Context, sess SessionBinding) (*HubSnapshot, error)
	OnLeaseDirty       func()
	AuditSpool         *AuditSpool
}

var (
	ticketRefRe          = regexp.MustCompile(`\b[A-Z]{2,12}-\d{1,8}\b`)
	nestedShellRe        = regexp.MustCompile(`^(?:cd\s+("[^"]+"|'[^']+'|[^\s;&|]+)\s*&&|git\s+-C\s+("[^"]+"|'[^']+'|[^\s;&|]+)\b)`)
	nestedWorktreePathRe = regexp.MustCompile(`(?:^|[\s"'=:/])(\.worktrees/[A-Za-z0-9._-]+)`)
	parentDirSegmentRe   = regexp.MustCompile(`(?:^|[\s"'=/])\.\.(?:$|[\s"'=/;&|)])`)
)

// Engine детерминированно обрабатывает канонические сообщения hookwire.Request.
type Engine struct {
	mu             sync.Mutex
	scanner        *Scanner
	policy         *PolicyEngine
	sessions        map[string]*SessionBinding     // ключ -- очищенный реальный путь worktree
	remoteLeases    map[string]RemoteLease         // ключ -- логический worktree_key
	touchedFiles    map[string]map[string]struct{} // ключ -- очищенный путь worktree -> множество измененных relPath
	touchedPeers    map[string]touchedPeerMeta     // ключ -- очищенный путь worktree -> метаданные peer-сессии
	touchedWriteSeq map[string]uint64              // seq последней локальной записи PostTool по worktree
	touchedSeq      uint64
	pendingByCall   map[string]string   // ключ sessionID:call:toolCallID -> actionID
	pendingByTool   map[string][]string // FIFO-очередь sessionID:tool:toolName -> []actionID
	defaultActorID string
	cb             EngineCallbacks
}

// NewEngine создает готовый к работе Engine со сканером секретов и движком CEL-политик.
func NewEngine(cb EngineCallbacks, extraRules ...PolicyRule) (*Engine, error) {
	scanner, err := NewScanner()
	if err != nil {
		return nil, err
	}
	policy, err := NewPolicyEngine(extraRules...)
	if err != nil {
		return nil, err
	}
	return &Engine{
		scanner:         scanner,
		policy:          policy,
		sessions:        make(map[string]*SessionBinding),
		remoteLeases:    make(map[string]RemoteLease),
		touchedFiles:    make(map[string]map[string]struct{}),
		touchedPeers:    make(map[string]touchedPeerMeta),
		touchedWriteSeq: make(map[string]uint64),
		pendingByCall:   make(map[string]string),
		pendingByTool:   make(map[string][]string),
		cb:              cb,
	}, nil
}

// SetAuditSpool подключает надежный AuditSpool для маркеров и fail-closed контроля аудита.
func (e *Engine) SetAuditSpool(spool *AuditSpool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cb.AuditSpool = spool
}

// SetDefaultActorID задает реальный actor_id из control-plane (GET /api/v1/me), который
// подставляется вместо placeholder-значений ("", "unknown", "dev", "agent-host").
func (e *Engine) SetDefaultActorID(actorID string) {
	id := strings.TrimSpace(actorID)
	if id == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.defaultActorID = id
	for _, s := range e.sessions {
		if s != nil && isPlaceholderActorID(s.ActorID) {
			s.ActorID = id
		}
	}
}

func isPlaceholderActorID(id string) bool {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "", "unknown", "dev", "agent-host":
		return true
	default:
		return false
	}
}

// RegisterSession регистрирует (или обновляет) активную SDD-привязку worktree.
func (e *Engine) RegisterSession(b SessionBinding) {
	e.mu.Lock()
	defer e.mu.Unlock()
	key := canonicalDir(b.WorktreeRoot)
	b.WorktreeRoot = key
	if strings.TrimSpace(b.Branch) == "" {
		b.Branch = readGitBranchFast(key)
	}
	if b.SessionID == "" {
		b.SessionID = uuid.NewString()
	}
	if b.MaxStopRetries <= 0 {
		b.MaxStopRetries = defaultMaxStopRetries
	}
	if isPlaceholderActorID(b.ActorID) && e.defaultActorID != "" {
		b.ActorID = e.defaultActorID
	}
	e.sessions[key] = &b
}

// SessionsSnapshot возвращает все активные зарегистрированные сессии для распространения обновлений SSE.
func (e *Engine) SessionsSnapshot() []SessionBinding {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]SessionBinding, 0, len(e.sessions))
	for _, s := range e.sessions {
		out = append(out, *s)
	}
	return out
}

// MarkContextDelta фиксирует входящее обновление командного контекста или спецификации для соответствующей сессии worktree.
func (e *Engine) MarkContextDelta(worktreeRoot string, seq int64, summary string, specDrifted bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	key := canonicalDir(worktreeRoot)
	if s, ok := e.sessions[key]; ok {
		if seq > s.LastSeenSeq {
			s.LastSeenSeq = seq
		}
		if specDrifted {
			s.SpecDrifted = true
		}
		if summary != "" {
			s.PendingDelta = summary
		}
	}
}

// BroadcastNotice ставит безопасное метаданные-уведомление (например, ответ на ActionPage
// или подтверждение решения team-task) в ограниченную очередь всех активных сессий,
// не затирая непрочитанный PendingDelta.
func (e *Engine) BroadcastNotice(seq int64, notice string) {
	e.BroadcastNoticeForActors(seq, notice)
}

// BroadcastNoticeForActors доставляет уведомление только сессиям с ActorID из targetActors.
// Если targetActors пуст (обратная совместимость для неадресных событий), уведомление получают все активные сессии.
func (e *Engine) BroadcastNoticeForActors(seq int64, notice string, targetActors ...string) {
	e.BroadcastNoticeForSession(seq, notice, "", "", targetActors...)
}

// BroadcastNoticeForSession доставляет уведомление строго в активную сессию targetSessionID (при точном совпадении),
// а при отсутствии совпадения откатывается к фильтрации по (targetActors, taskID), вычищая неактивные zombie-worktree.
func (e *Engine) BroadcastNoticeForSession(_ int64, notice, taskID, targetSessionID string, targetActors ...string) {
	notice = strings.TrimSpace(notice)
	if notice == "" {
		return
	}
	wantTask := strings.TrimSpace(taskID)
	wantSession := strings.TrimSpace(targetSessionID)
	var allowed map[string]struct{}
	for _, raw := range targetActors {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if allowed == nil {
			allowed = make(map[string]struct{}, len(targetActors))
		}
		allowed[id] = struct{}{}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var exactSession []*SessionBinding
	var exactTask []*SessionBinding
	var taskUnbound []*SessionBinding
	var actorAll []*SessionBinding
	for key, s := range e.sessions {
		if s == nil {
			continue
		}
		if !isActiveWorktreeDir(s.WorktreeRoot) {
			delete(e.sessions, key)
			continue
		}
		if allowed != nil {
			if _, ok := allowed[strings.TrimSpace(s.ActorID)]; !ok {
				continue
			}
		}
		actorAll = append(actorAll, s)
		if wantSession != "" && sessionMatchesTarget(s, wantSession) {
			exactSession = append(exactSession, s)
			continue
		}
		if wantTask != "" {
			st := strings.TrimSpace(s.TaskID)
			if strings.EqualFold(st, wantTask) {
				exactTask = append(exactTask, s)
			} else if st == "" {
				taskUnbound = append(taskUnbound, s)
			}
		}
	}
	var deliver []*SessionBinding
	switch {
	case len(exactSession) > 0:
		deliver = exactSession
	case wantTask != "" && len(exactTask) > 0:
		deliver = exactTask
	case wantTask != "" && len(taskUnbound) > 0:
		deliver = taskUnbound
	default:
		deliver = actorAll
	}
	for _, s := range deliver {
		appendPendingNotice(s, notice)
	}
}

func sessionMatchesTarget(s *SessionBinding, targetSessionID string) bool {
	if s == nil || targetSessionID == "" {
		return false
	}
	return strings.TrimSpace(s.SessionID) == targetSessionID ||
		strings.TrimSpace(s.AgentConversationID) == targetSessionID ||
		strings.TrimSpace(s.LastHookSessionID) == targetSessionID
}

// BroadcastNoticeExcludingActors доставляет уведомление всем активным сессиям, кроме перечисленных ActorID (защита от self-wakeup).
func (e *Engine) BroadcastNoticeExcludingActors(_ int64, notice string, excludeActors ...string) {
	notice = strings.TrimSpace(notice)
	if notice == "" {
		return
	}
	var excluded map[string]struct{}
	for _, raw := range excludeActors {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if excluded == nil {
			excluded = make(map[string]struct{}, len(excludeActors))
		}
		excluded[id] = struct{}{}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.sessions {
		if excluded != nil {
			if _, skip := excluded[strings.TrimSpace(s.ActorID)]; skip {
				continue
			}
		}
		appendPendingNotice(s, notice)
	}
}

func appendPendingNotice(s *SessionBinding, notice string) {
	for _, existing := range s.PendingNotices {
		if existing == notice {
			return
		}
	}
	s.PendingNotices = append(s.PendingNotices, notice)
	if len(s.PendingNotices) > 10 {
		s.PendingNotices = s.PendingNotices[len(s.PendingNotices)-10:]
	}
}

// Handle оценивает один нормализованный запрос хука и отправляет отредактированную телеметрию аудита.
func (e *Engine) Handle(ctx context.Context, req hookwire.Request) hookwire.Response {
	start := time.Now()
	effectiveCWD := req.CWD
	if req.Event == hookwire.EventPreTool || req.Event == hookwire.EventPostTool {
		if nested := findNestedSessionRootForTool(req.CWD, req.ToolName, req.ToolArgs); nested != "" {
			effectiveCWD = nested
		}
	}
	sess := e.resolveSession(effectiveCWD, req.SessionID)
	e.mu.Lock()
	sessSpecSlug := sess.SpecSlug
	sessPhase := sess.Phase
	sessWorktreeRoot := sess.WorktreeRoot
	e.mu.Unlock()
	if (req.Event == hookwire.EventSessionStart || req.Event == hookwire.EventBeforeTurn || req.Event == hookwire.EventStop) &&
		sessSpecSlug == "" && (sessPhase == contracts.PhaseSpec || !HasSessionFile(sessWorktreeRoot)) {
		if matchedNested := e.findMatchingNestedWorktreeForSession(sessWorktreeRoot, req.Agent, req.SessionID); matchedNested != "" {
			if attached, ok := e.tryAttachNestedWorktree(matchedNested, req.Agent, req.SessionID, req.Event); ok {
				sess = attached
			}
		} else if nested := findSingleActiveNestedWorktree(sessWorktreeRoot); nested != "" {
			if attached, ok := e.tryAttachNestedWorktree(nested, req.Agent, req.SessionID, req.Event); ok {
				sess = attached
			}
		}
	}
	now := time.Now().UTC()
	e.mu.Lock()
	incomingHookSession := strings.TrimSpace(req.SessionID)
	isOwnerEvent := req.Event == hookwire.EventSessionStart || req.Event == hookwire.EventBeforeTurn
	ownerAgent, ownerSess, hasActiveOwner := hasActiveLocalOwnerLocked(sess, now)
	matchesOwner := (ownerAgent == "" || (req.Agent != "" && strings.EqualFold(ownerAgent, string(req.Agent)))) &&
		(ownerSess == "" || (incomingHookSession != "" && ownerSess == incomingHookSession))
	leaseChanged := false
	if isOwnerEvent && (!hasActiveOwner || matchesOwner) {
		if req.Agent != "" {
			sess.LastAgentKind = req.Agent
		}
		if incomingHookSession != "" {
			sess.LastHookSessionID = incomingHookSession
		}
		sess.LeaseReleased = false
		sess.LastActiveAt = now
		leaseChanged = true
	} else if matchesOwner {
		sess.LastActiveAt = now
	}
	switch req.Event {
	case hookwire.EventBeforeTurn:
		if !hasActiveOwner || matchesOwner {
			sess.IsBusy = true
			sess.LeaseReleased = false
			leaseChanged = true
		}
	case hookwire.EventPreTool:
		if matchesOwner {
			sess.IsBusy = true
		}
	case hookwire.EventStop:
		if matchesOwner {
			sess.IsBusy = false
			leaseChanged = true
		}
	}
	sessID := sess.SessionID
	sessActorID := sess.ActorID
	sessPhase = sess.Phase
	sessWorktreeRoot = sess.WorktreeRoot
	e.mu.Unlock()
	if e.cb.OnLeaseDirty != nil && leaseChanged {
		e.cb.OnLeaseDirty()
	}
	spool := e.cb.AuditSpool

	exemptCtxAgent := isExemptCtxAgentCall(req)
	exemptReadOnly := (req.Event == hookwire.EventPreTool || req.Event == hookwire.EventPostTool) &&
		isReadOnlyAuditExemptCall(req.ToolName, req.ToolArgs)
	exemptOrchestration := req.Event == hookwire.EventPreTool && isOrchestrationTool(req.ToolName)

	// Fail-closed блокировка при наличии неразрешенных pre-action маркеров или пробелов пост-аудита.
	// Чистые команды `ctx agent ...` и оркестрационные инструменты субагентов на PreToolUse остаются
	// доступными (с записью в аудит), чтобы агент всегда мог прочитать статус и сообщить координатору.
	if spool != nil && (req.Event == hookwire.EventPreTool || req.Event == hookwire.EventStop) && !exemptCtxAgent && !exemptOrchestration {
		if blocked, reason := spool.CheckGateBlocked(sessID); blocked {
			return hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Status:   "audit_unavailable",
				Reason:   reason,
			}
		}
	}

	var resp hookwire.Response
	var filePath, fileSHA, cmdSHA string
	var markerActionID string

	switch req.Event {
	case hookwire.EventSessionStart:
		resp = e.handleSessionStart(ctx, sess)
	case hookwire.EventBeforeTurn:
		resp = e.handleBeforeTurn(ctx, sess, req)
	case hookwire.EventPreTool:
		resp = e.handlePreTool(sess, req)
		if cmd := extractCommand(req.ToolArgs); cmd != "" {
			sum := sha256.Sum256([]byte(cmd))
			cmdSHA = hex.EncodeToString(sum[:])
		}
		if spool != nil && resp.Decision == hookwire.DecisionAllow && !isOrchestrationTool(req.ToolName) && !exemptCtxAgent && !exemptReadOnly {
			actionID := strings.ToLower(uuid.NewString())
			if err := spool.WritePendingMarker(PendingActionMarker{
				ActionID:     actionID,
				SessionID:    sessID,
				WorktreeRoot: sessWorktreeRoot,
				ActorID:      sessActorID,
				AgentKind:    string(req.Agent),
				Phase:        sessPhase,
				ToolName:     req.ToolName,
				ToolCallID:   req.ToolCallID,
				HookEvent:    string(req.Event),
			}); err != nil {
				resp = hookwire.Response{
					Decision: hookwire.DecisionDeny,
					Status:   "audit_unavailable",
					Reason:   "durable pre-action audit marker unavailable; pending action denied",
				}
			} else {
				markerActionID = actionID
				e.rememberPendingAction(sessID, req.ToolCallID, req.ToolName, actionID)
			}
		}
	case hookwire.EventPostTool:
		resp, filePath, fileSHA = e.handlePostTool(ctx, sess, req)
	case hookwire.EventStop:
		resp = e.handleStop(ctx, sess, req)
	default:
		resp = hookwire.Response{Decision: hookwire.DecisionAllow}
	}

	e.mu.Lock()
	auditActorID := sess.ActorID
	auditSessionID := sess.SessionID
	auditPhase := sess.Phase
	e.mu.Unlock()
	auditEv := contracts.AuditEvent{
		OccurredAt:    time.Now().UTC(),
		ActorID:       auditActorID,
		AgentKind:     string(req.Agent),
		SessionID:     auditSessionID,
		Phase:         auditPhase,
		HookEvent:     string(req.Event),
		ToolName:      req.ToolName,
		Decision:      string(resp.Decision),
		Reason:        resp.Reason,
		FilePath:      filePath,
		FileSHA256:    fileSHA,
		CommandSHA256: cmdSHA,
		DurationMS:    time.Since(start).Milliseconds(),
	}

	if spool != nil {
		switch req.Event {
		case hookwire.EventPostTool:
			if isOrchestrationTool(req.ToolName) || exemptCtxAgent || exemptReadOnly {
				// Обратная совместимость: если маркер все же был создан с тем же toolCallID, разрешаем его.
				if req.ToolCallID != "" {
					actionID, matchedSessID := e.consumePendingAction(sess, req.ToolCallID, "")
					if actionID == "" {
						actionID, matchedSessID = e.matchPendingMarkerOnDisk(spool, sess, req.ToolCallID, "")
					}
					if actionID != "" {
						if matchedSessID != "" {
							auditEv.SessionID = matchedSessID
						}
						if _, err := spool.ResolvePendingMarker(actionID, auditEv); err != nil {
							spool.MarkSessionBlocked(auditEv.SessionID, "post-action audit failed; action completed without durable audit; operator reconciliation required")
							resp = hookwire.Response{
								Decision: hookwire.DecisionAuditUnavailable,
								Status:   "audit_unavailable",
								Reason:   "post-action audit could not be persisted after action completed (action was not undone); subsequent gated actions and admissions are blocked until operator reconciliation",
							}
						}
						break
					}
				}
				_, _ = spool.EnqueueEvent(auditEv)
				break
			}
			actionID, matchedSessID := e.consumePendingAction(sess, req.ToolCallID, req.ToolName)
			if actionID == "" {
				actionID, matchedSessID = e.matchPendingMarkerOnDisk(spool, sess, req.ToolCallID, req.ToolName)
			}
			if matchedSessID != "" {
				auditEv.SessionID = matchedSessID
			}
			if _, err := spool.ResolvePendingMarker(actionID, auditEv); err != nil {
				spool.MarkSessionBlocked(auditEv.SessionID, "post-action audit failed; action completed without durable audit; operator reconciliation required")
				resp = hookwire.Response{
					Decision: hookwire.DecisionAuditUnavailable,
					Status:   "audit_unavailable",
					Reason:   "post-action audit could not be persisted after action completed (action was not undone); subsequent gated actions and admissions are blocked until operator reconciliation",
				}
			}
		case hookwire.EventPreTool:
			if resp.Decision == hookwire.DecisionAllow {
				if _, err := spool.EnqueueEvent(auditEv); err != nil {
					if markerActionID != "" {
						// Удалить неиспользованный pre-action маркер, так как действие отклоняется до выполнения.
						_ = os.Remove(filepath.Join(spool.markersDir, markerActionID+".json"))
						e.consumePendingAction(sess, req.ToolCallID, req.ToolName)
					}
					resp = hookwire.Response{
						Decision: hookwire.DecisionDeny,
						Status:   "audit_unavailable",
						Reason:   "durable pre-action audit spool unavailable; pending action denied",
					}
				}
			} else {
				_, _ = spool.EnqueueEvent(auditEv)
			}
		default:
			_, _ = spool.EnqueueEvent(auditEv)
		}
	}

	if (req.Event == hookwire.EventPreTool && resp.Decision == hookwire.DecisionAllow) ||
		(req.Event == hookwire.EventPostTool && strings.TrimSpace(req.ToolError) == "") {
		if summary := formatSafeActivitySummary(sessWorktreeRoot, req.ToolName, req.ToolArgs); summary != "" {
			e.mu.Lock()
			sess.LastActivitySummary = summary
			e.mu.Unlock()
		}
	}

	if e.cb.OnAudit != nil {
		e.cb.OnAudit(ctx, auditEv)
	}
	return resp
}

func isExemptCtxAgentCall(req hookwire.Request) bool {
	if req.Event != hookwire.EventPreTool && req.Event != hookwire.EventPostTool {
		return false
	}
	if !isShellTool(strings.ToLower(strings.TrimSpace(req.ToolName))) {
		return false
	}
	return isPureCtxAgentCommand(extractCommand(req.ToolArgs))
}

func (e *Engine) rememberPendingAction(sessionID, toolCallID, toolName, actionID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if toolCallID != "" {
		e.pendingByCall[sessionID+":call:"+toolCallID] = actionID
	}
	if toolName != "" {
		k := sessionID + ":tool:" + toolName
		e.pendingByTool[k] = append(e.pendingByTool[k], actionID)
	}
}

func (e *Engine) consumePendingAction(sess *SessionBinding, toolCallID, toolName string) (string, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if sess == nil {
		return "", ""
	}
	if id := e.popPendingForSessionLocked(sess.SessionID, toolCallID, toolName); id != "" {
		return id, sess.SessionID
	}
	// Резервный поиск во вложенных сессиях worktree, если клиент (например, старый pi-go)
	// не передал целевой путь в событии after_tool.
	if sess.WorktreeRoot != "" {
		prefix := sess.WorktreeRoot + string(filepath.Separator)
		nestedRoots := make([]string, 0)
		for root, s := range e.sessions {
			if s != nil && s.SessionID != sess.SessionID && strings.HasPrefix(root, prefix) {
				nestedRoots = append(nestedRoots, root)
			}
		}
		sort.Strings(nestedRoots)
		for _, root := range nestedRoots {
			ns := e.sessions[root]
			if id := e.popPendingForSessionLocked(ns.SessionID, toolCallID, toolName); id != "" {
				return id, ns.SessionID
			}
		}
	}
	return "", ""
}

func (e *Engine) matchPendingMarkerOnDisk(spool *AuditSpool, sess *SessionBinding, toolCallID, toolName string) (string, string) {
	if spool == nil || sess == nil {
		return "", ""
	}
	if id := spool.MatchPendingMarker(sess.SessionID, toolCallID, toolName); id != "" {
		return id, sess.SessionID
	}
	if sess.WorktreeRoot == "" {
		return "", ""
	}
	e.mu.Lock()
	prefix := sess.WorktreeRoot + string(filepath.Separator)
	var nestedSessions []string
	var nestedRoots []string
	for root, s := range e.sessions {
		if s != nil && s.SessionID != sess.SessionID && strings.HasPrefix(root, prefix) {
			nestedRoots = append(nestedRoots, root)
		}
	}
	sort.Strings(nestedRoots)
	for _, root := range nestedRoots {
		nestedSessions = append(nestedSessions, e.sessions[root].SessionID)
	}
	e.mu.Unlock()
	for _, sid := range nestedSessions {
		if id := spool.MatchPendingMarker(sid, toolCallID, toolName); id != "" {
			return id, sid
		}
	}
	return spool.MatchPendingMarkerInSubtree(sess.WorktreeRoot, toolCallID, toolName)
}

func (e *Engine) popPendingForSessionLocked(sessionID, toolCallID, toolName string) string {
	if toolCallID != "" {
		k := sessionID + ":call:" + toolCallID
		if id, ok := e.pendingByCall[k]; ok {
			delete(e.pendingByCall, k)
			if toolName != "" {
				tk := sessionID + ":tool:" + toolName
				q := e.pendingByTool[tk]
				for i, qid := range q {
					if qid == id {
						q = append(q[:i], q[i+1:]...)
						break
					}
				}
				if len(q) == 0 {
					delete(e.pendingByTool, tk)
				} else {
					e.pendingByTool[tk] = q
				}
			}
			return id
		}
	}
	if toolName != "" {
		tk := sessionID + ":tool:" + toolName
		q := e.pendingByTool[tk]
		if len(q) > 0 {
			id := q[0]
			if len(q) == 1 {
				delete(e.pendingByTool, tk)
			} else {
				e.pendingByTool[tk] = q[1:]
			}
			return id
		}
	}
	return ""
}

func (e *Engine) handleSessionStart(ctx context.Context, sess *SessionBinding) hookwire.Response {
	if sess.Phase == contracts.PhaseImplement && (!sess.SpecApproved || sess.SpecSlug == "" || sess.SpecSHA256 == "") {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Reason:   "SDD implement phase requires an approved spec_id and spec_sha256 binding; run `ctx agent phase implement --dir . --spec <change>`",
		}
	}
	hubDelta, hubSummary := e.checkHubUpdates(ctx, sess)
	activeChanges := listActiveOpenSpecChanges(sess.WorktreeRoot)
	localSpec := detectLocalSpecChange(sess)
	openTasks := readOpenTasksSummary(sess.WorktreeRoot, 6)
	fp := guidanceFingerprint(sess, activeChanges, localSpec, len(openTasks) > 0)
	e.mu.Lock()
	sess.LastGuidedFingerprint = fp
	e.mu.Unlock()

	msg := e.buildGuidanceBlock(ctx, sess, activeChanges, openTasks, localSpec, hubSummary)
	e.seedCoEditBaseline(ctx, sess)
	if mainNotice := e.detectMainBranchAdvance(sess); mainNotice != "" {
		msg += "\n" + mainNotice
	}
	if hubDelta != "" {
		msg += "\n" + hubDelta
	}
	return hookwire.Response{
		Decision:      hookwire.DecisionAllow,
		InjectContext: msg,
	}
}

// checkHubUpdates выполняет быструю проверку метаданных control-plane без эмбеддингов.
// При отсутствии изменений возвращает пустой deltaLine; при новых утвержденных решениях
// или обновленных спецификациях возвращает короткую строку-сигнал для агента.
func (e *Engine) checkHubUpdates(ctx context.Context, sess *SessionBinding) (deltaLine string, summaryLine string) {
	if e.cb.OnCheckHubUpdates == nil || sess == nil {
		return "", ""
	}
	e.mu.Lock()
	sessCopy := *sess
	e.mu.Unlock()

	checkCtx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	snap, err := e.cb.OnCheckHubUpdates(checkCtx, sessCopy)
	if err != nil || snap == nil {
		return "", ""
	}

	curSpecs := make(map[string]string, len(snap.Specs))
	for _, sp := range snap.Specs {
		curSpecs[sp.Slug] = fmt.Sprintf("%d:%s:%s:%s", sp.Revision, sp.Status, sp.ApprovedSHA256, sp.CurrentSHA256)
	}
	curProps := make(map[string]string, len(snap.ApprovedProposals))
	for _, p := range snap.ApprovedProposals {
		curProps[p.ID] = p.BlobSHA256
	}

	summary := fmt.Sprintf("Team hub: %d specs, %d approved decisions (pull on demand via `ctx agent pack` / `search` / `spec get` / `proposal list`)", len(snap.Specs), len(snap.ApprovedProposals))

	e.mu.Lock()
	defer e.mu.Unlock()

	if sess.SpecID != "" && sess.SpecSlug != "" && sess.SpecSHA256 != "" {
		for _, sp := range snap.Specs {
			if sp.Slug != sess.SpecSlug {
				continue
			}
			liveSHA := sp.ApprovedSHA256
			if liveSHA == "" {
				liveSHA = sp.CurrentSHA256
			}
			if liveSHA != "" && !strings.EqualFold(liveSHA, sess.SpecSHA256) {
				sess.SpecDrifted = true
			}
			break
		}
	}

	sess.LastHubSummary = summary
	if !sess.HubChecked {
		sess.HubChecked = true
		sess.LastHubSpecs = curSpecs
		sess.LastHubProposals = curProps
		return "", summary
	}

	var changedSpecs []string
	for _, sp := range snap.Specs {
		if prev, ok := sess.LastHubSpecs[sp.Slug]; !ok || prev != curSpecs[sp.Slug] {
			changedSpecs = append(changedSpecs, fmt.Sprintf("%s (rev=%d)", sp.Slug, sp.Revision))
		}
	}
	var newProps []string
	for _, p := range snap.ApprovedProposals {
		if prev, ok := sess.LastHubProposals[p.ID]; !ok || prev != p.BlobSHA256 {
			title := strings.TrimSpace(p.Title)
			if title == "" {
				title = p.ID
			}
			newProps = append(newProps, title)
		}
	}

	sess.LastHubSpecs = curSpecs
	sess.LastHubProposals = curProps

	if len(changedSpecs) == 0 && len(newProps) == 0 {
		return "", summary
	}

	var changes []string
	if len(changedSpecs) > 0 {
		changes = append(changes, "specs=["+strings.Join(changedSpecs, ", ")+"]")
	}
	if len(newProps) > 0 {
		changes = append(changes, "approved decisions=["+strings.Join(newProps, ", ")+"]")
	}
	return "Team hub updated: " + strings.Join(changes, "; ") + " — pull details via `ctx agent spec get` / `ctx agent proposal list`.", summary
}

func (e *Engine) handleBeforeTurn(ctx context.Context, sess *SessionBinding, req hookwire.Request) hookwire.Response {
	if sess.Phase == contracts.PhaseImplement && (!sess.SpecApproved || sess.SpecSlug == "" || sess.SpecSHA256 == "") {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Reason:   "SDD implement phase requires an approved spec binding before invoking the model; run `ctx agent phase implement --dir . --spec <change>`",
		}
	}
	if findings := e.scanner.DetectSecrets(req.Prompt); len(findings) > 0 {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Reason:   fmt.Sprintf("secret detected in prompt (%s); remove sensitive credentials before sending", findings[0].RuleID),
		}
	}

	// На каждом BeforeTurn быстро опрашиваем сервер; если ничего нового нет, ход проходит без лишнего шума.
	hubDelta, hubSummary := e.checkHubUpdates(ctx, sess)

	activeChanges := listActiveOpenSpecChanges(sess.WorktreeRoot)
	localSpec := detectLocalSpecChange(sess)
	openTasks := readOpenTasksSummary(sess.WorktreeRoot, 6)

	e.mu.Lock()
	fp := guidanceFingerprint(sess, activeChanges, localSpec, len(openTasks) > 0)
	sess.StopRetries = 0
	delta := sess.PendingDelta
	sess.PendingDelta = ""
	notices := append([]string(nil), sess.PendingNotices...)
	sess.PendingNotices = nil
	drifted := sess.SpecDrifted
	needFullGuidance := sess.LastGuidedFingerprint != fp
	if needFullGuidance {
		sess.LastGuidedFingerprint = fp
	}
	e.mu.Unlock()

	var parts []string
	if needFullGuidance {
		parts = append(parts, e.buildGuidanceBlock(ctx, sess, activeChanges, openTasks, localSpec, hubSummary))
	} else {
		specLabel := sess.SpecSlug
		if specLabel == "" {
			specLabel = "none"
		}
		stepFile := deriveWorkflowStepFile(sess, activeChanges, len(openTasks), localSpec)
		nextHint := deriveNextStepHint(sess, activeChanges, len(openTasks), localSpec)
		parts = append(parts, fmt.Sprintf("SDD[phase=%s, spec=%s, step=%s, next=%s] (follow sdd-harness skill step; report observed status & check results)", sess.Phase, specLabel, stepFile, nextHint))
	}
	if localSpec.Changed {
		parts = append(parts, formatLocalSpecChangedNotice(sess.SpecSlug, sess.SpecSHA256, localSpec))
	}
	if humanNotice := e.detectHumanEdits(ctx, sess); humanNotice != "" {
		parts = append(parts, humanNotice)
	}
	if mainNotice := e.detectMainBranchAdvance(sess); mainNotice != "" {
		parts = append(parts, mainNotice)
	}
	if drifted {
		parts = append(parts, "SPEC DRIFT: pinned spec has a newer revision in control-plane. Inspect via `ctx agent spec get` before finishing.")
	}
	if hubDelta != "" {
		parts = append(parts, hubDelta)
	}
	if delta != "" {
		parts = append(parts, "Team context updated: "+truncateUTF8(delta, 700))
	}
	if len(notices) > 0 {
		// Сохраняем самые свежие уведомления при ограничении бюджета 700 байт UTF-8.
		joined := strings.Join(notices, "\n")
		for len(joined) > 700 && len(notices) > 1 {
			notices = notices[1:]
			joined = strings.Join(notices, "\n")
		}
		parts = append(parts, truncateUTF8(joined, 700))
	}
	if e.cb.OnLookupContext != nil && strings.TrimSpace(req.Prompt) != "" {
		if hintLine := e.lookupPromptTickets(ctx, req.Prompt); hintLine != "" {
			parts = append(parts, hintLine)
		}
	}
	return hookwire.Response{
		Decision:      hookwire.DecisionAllow,
		InjectContext: strings.Join(parts, "\n"),
	}
}

func listActiveOpenSpecChanges(worktreeRoot string) []string {
	if worktreeRoot == "" {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(worktreeRoot, "openspec", "changes"))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && e.Name() != "archive" && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

type localSpecState struct {
	LiveSHA string
	Invalid bool
	Changed bool
}

func detectLocalSpecChange(sess *SessionBinding) localSpecState {
	if sess == nil || (sess.Phase != contracts.PhaseImplement && sess.Phase != contracts.PhaseReview) || sess.SpecSlug == "" || sess.SpecSHA256 == "" || sess.WorktreeRoot == "" {
		return localSpecState{}
	}
	changeDir := filepath.Join(sess.WorktreeRoot, "openspec", "changes", sess.SpecSlug)
	if st, err := os.Stat(changeDir); err != nil || !st.IsDir() {
		return localSpecState{}
	}
	if issues := openspec.ValidateChange(sess.WorktreeRoot, sess.SpecSlug); len(issues) > 0 {
		return localSpecState{Invalid: true, Changed: true}
	}
	_, liveSHA, ok := openspec.ChangeSpecBundle(sess.WorktreeRoot, sess.SpecSlug)
	if !ok {
		return localSpecState{Invalid: true, Changed: true}
	}
	if !strings.EqualFold(liveSHA, sess.SpecSHA256) {
		return localSpecState{LiveSHA: liveSHA, Changed: true}
	}
	return localSpecState{LiveSHA: liveSHA}
}

func formatLocalSpecChangedNotice(slug, pinnedSHA string, st localSpecState) string {
	if st.Invalid {
		return fmt.Sprintf("LOCAL SPEC CHANGED: `openspec/changes/%s/` fails validation. Fix and run `ctx agent spec validate --dir . --change %s`, review with user, and re-pin via `ctx agent spec repin %s --dir .`.", slug, slug, slug)
	}
	return fmt.Sprintf("LOCAL SPEC CHANGED: `openspec/changes/%s/specs/*/spec.md` differs from pinned sha256 (%s != %s). Run `ctx agent spec validate --dir . --change %s`, confirm diff with user, and run `ctx agent spec repin %s --dir .`.", slug, shortSHA(pinnedSHA), shortSHA(st.LiveSHA), slug, slug)
}

func guidanceFingerprint(sess *SessionBinding, activeChanges []string, localSpec localSpecState, hasOpenTasks bool) string {
	return fmt.Sprintf("%s|%s|%s|%v|%v|%v|%v|%v|%s|%d|%s",
		sess.Phase,
		sess.SpecSlug,
		shortSHA(sess.SpecSHA256),
		sess.SpecApproved,
		sess.SpecDrifted,
		localSpec.Changed,
		localSpec.Invalid,
		hasOpenTasks,
		shortSHA(localSpec.LiveSHA),
		sess.LastSeenSeq,
		strings.Join(activeChanges, ","),
	)
}

// DeriveSkillStep является единым источником маршрутизации шагов навыка sdd-harness
// для harnessd и ctxclient.
func DeriveSkillStep(phase contracts.SDDPhase, specSlug string, localDrifted bool, activeChangesCount, openTasksCount int) string {
	switch phase {
	case contracts.PhaseSpec:
		if activeChangesCount == 1 {
			return "step-02-spec.md"
		}
		return "step-01-brief-and-route.md"
	case contracts.PhaseImplement:
		if localDrifted || openTasksCount > 0 {
			return "step-03-implement.md"
		}
		if specSlug != "" {
			return "step-04-review.md"
		}
		return "step-03-implement.md"
	case contracts.PhaseReview:
		if specSlug != "" {
			if localDrifted {
				return "step-03-implement.md"
			}
			return "step-05-finalize-and-sync.md"
		}
		return "step-01-brief-and-route.md"
	default:
		return "step-01-brief-and-route.md"
	}
}

func deriveWorkflowStepFile(sess *SessionBinding, activeChanges []string, openTasksCount int, localSpec localSpecState) string {
	return DeriveSkillStep(sess.Phase, sess.SpecSlug, localSpec.Changed, len(activeChanges), openTasksCount)
}

func deriveNextStepHint(sess *SessionBinding, activeChanges []string, openTasksCount int, localSpec localSpecState) string {
	switch sess.Phase {
	case contracts.PhaseSpec:
		switch len(activeChanges) {
		case 0:
			return "ctx agent start <slug>"
		case 1:
			return fmt.Sprintf("ctx agent spec validate --dir . --change %s -> ctx agent checkpoint create --stage plan --change %s -> ctx agent phase implement --dir . --spec %s", activeChanges[0], activeChanges[0], activeChanges[0])
		default:
			return fmt.Sprintf("choose active change (%s) and run ctx agent phase implement --dir . --spec <change>", strings.Join(activeChanges, ", "))
		}
	case contracts.PhaseImplement:
		if localSpec.Changed && sess.SpecSlug != "" {
			return fmt.Sprintf("ctx agent spec validate --dir . --change %s -> user confirmation -> ctx agent spec repin %s --dir .", sess.SpecSlug, sess.SpecSlug)
		}
		if openTasksCount > 0 {
			return "implement open tasks in tasks.md and run verification checks"
		}
		if sess.SpecSlug != "" {
			return fmt.Sprintf("ctx agent check --dir . -> ctx agent checkpoint create --stage review --change %s -> ctx agent finish %s --dir .", sess.SpecSlug, sess.SpecSlug)
		}
		return "run verification checks before stopping"
	case contracts.PhaseReview:
		return "read-only review; switch phase via ctx agent phase if edits are required"
	default:
		return "ctx agent brief --dir ."
	}
}

func (e *Engine) buildGuidanceBlock(ctx context.Context, sess *SessionBinding, activeChanges []string, tasks []string, localSpec localSpecState, hubSummary string) string {
	var b strings.Builder
	gitCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	snap, gitErr := InspectGit(gitCtx, sess.WorktreeRoot)
	cancel()

	if gitErr == nil && snap != nil {
		gitState := "clean"
		if snap.HasChanges {
			gitState = "dirty"
		}
		fmt.Fprintf(&b, "SDD harness active (phase=%s, worktree=%s, branch=%s, git=%s).", sess.Phase, sess.WorktreeRoot, snap.Branch, gitState)
	} else {
		fmt.Fprintf(&b, "SDD harness active (phase=%s, worktree=%s).", sess.Phase, sess.WorktreeRoot)
	}
	if sess.SpecSlug != "" {
		fmt.Fprintf(&b, " Pinned spec: %s (approved=%v, sha256=%s).", sess.SpecSlug, sess.SpecApproved, shortSHA(sess.SpecSHA256))
	}
	if len(activeChanges) > 0 {
		fmt.Fprintf(&b, "\nActive OpenSpec changes: %s", strings.Join(activeChanges, ", "))
	}
	wtCtx, wtCancel := context.WithTimeout(ctx, 400*time.Millisecond)
	linkedWT := InspectLinkedWorktrees(wtCtx, sess.WorktreeRoot, 4)
	wtCancel()
	if len(linkedWT) > 0 {
		items := make([]string, 0, len(linkedWT))
		for _, wt := range linkedWT {
			entry := fmt.Sprintf("%s [phase=%s", wt.Branch, wt.Phase)
			if wt.ChangeName != "" {
				entry += ", change=" + wt.ChangeName
				if wt.TotalTasks > 0 {
					entry += fmt.Sprintf(", tasks=%d/%d", wt.DoneTasks, wt.TotalTasks)
				}
			}
			if wt.TaskID != "" {
				entry += ", task=" + wt.TaskID
			}
			if touched, total := e.TouchedFilesSnapshot(wt.Path, 3); len(touched) > 0 {
				summary := strings.Join(touched, ",")
				if total > len(touched) {
					summary += fmt.Sprintf(",+%d", total-len(touched))
				}
				entry += ", files=" + summary
			}
			entry += "]"
			items = append(items, entry)
		}
		fmt.Fprintf(&b, "\nLinked worktrees/tasks: %s", strings.Join(items, "; "))
	}
	stepFile := deriveWorkflowStepFile(sess, activeChanges, len(tasks), localSpec)
	fmt.Fprintf(&b, "\nSkill step: %s | Next step: %s", stepFile, deriveNextStepHint(sess, activeChanges, len(tasks), localSpec))
	if len(tasks) > 0 {
		b.WriteString("\nOpen tasks:\n")
		for _, t := range tasks {
			fmt.Fprintf(&b, "  %s\n", t)
		}
	}
	if hubSummary != "" {
		fmt.Fprintf(&b, "\n%s", hubSummary)
	}
	if sess.Phase == contracts.PhaseSpec {
		if caps := listExistingCapabilities(sess.WorktreeRoot, 16); len(caps) > 0 {
			fmt.Fprintf(&b, "\nExisting OpenSpec capabilities (`openspec/specs/`): %s. Put delta specs under `openspec/changes/<change>/specs/<capability>/spec.md` using existing capability names when modifying them.", strings.Join(caps, ", "))
		}
	}
	const maxGuidanceBytes = 1800
	const truncatedSuffixBytes = len("\n\n... (truncated)\n")
	footer := "\nCLI (ctx agent): brief | start | phase | task (checklist) | team-task | log (note) | propose | checkpoint | page | mail | spec | pack | search | proposal | check | diff | wave | finish | sync | lease | handoff | maintainers | audit." +
		"\nMANDATORY: Use `ctx agent ...` for SDD/context; log L0 progress via `ctx agent log`, discoveries via `ctx agent propose`, full-doc gates via `ctx agent checkpoint create`; follow current Skill step; never bypass SDD gates; re-pin spec drift via `ctx agent spec repin` with confirmation; report actual checks."
	prefix := b.String()
	maxPrefix := maxGuidanceBytes - len(footer)
	if len(prefix) > maxPrefix {
		cut := maxPrefix - truncatedSuffixBytes
		if cut < 0 {
			cut = 0
		}
		prefix = strings.TrimRight(truncateUTF8(prefix, cut), "\n")
	}
	msg := prefix + footer
	if len(msg) > maxGuidanceBytes {
		msg = truncateUTF8(msg, maxGuidanceBytes-truncatedSuffixBytes)
	}
	return msg
}

func (e *Engine) lookupPromptTickets(ctx context.Context, prompt string) string {
	rawIDs := ticketRefRe.FindAllString(prompt, 6)
	if len(rawIDs) == 0 {
		return ""
	}
	seenID := make(map[string]bool)
	var ids []string
	for _, id := range rawIDs {
		if seenID[id] {
			continue
		}
		seenID[id] = true
		ids = append(ids, id)
		if len(ids) >= 3 {
			break
		}
	}

	lookupCtx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()

	seenURI := make(map[string]bool)
	var hints []string
	for _, id := range ids {
		if lookupCtx.Err() != nil {
			break
		}
		res, err := e.cb.OnLookupContext(lookupCtx, id)
		if err != nil {
			continue
		}
		for _, h := range res {
			if h.VikingURI == "" || seenURI[h.VikingURI] {
				continue
			}
			seenURI[h.VikingURI] = true
			hints = append(hints, fmt.Sprintf("%s: %s (%s)", id, h.Title, h.VikingURI))
			if len(hints) >= 4 {
				break
			}
		}
		if len(hints) >= 4 {
			break
		}
	}
	if len(hints) == 0 {
		return ""
	}
	return "Relevant shared context (use MCP to read full text): " + strings.Join(hints, "; ")
}

func readOpenTasksSummary(worktreeRoot string, maxItems int) []string {
	if worktreeRoot == "" || maxItems <= 0 {
		return nil
	}
	changesDir := filepath.Join(worktreeRoot, "openspec", "changes")
	entries, err := os.ReadDir(changesDir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && e.Name() != "archive" {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	var out []string
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(changesDir, name, "tasks.md"))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "- [ ] ") {
				if len(trimmed) > 100 {
					trimmed = trimmed[:97] + "..."
				}
				out = append(out, trimmed)
				if len(out) >= maxItems {
					return out
				}
			}
		}
	}
	return out
}

func (e *Engine) handlePreTool(sess *SessionBinding, req hookwire.Request) hookwire.Response {
	var inMergeConflict bool
	var mergeConflictPaths map[string]struct{}
	if isWriteTool(strings.ToLower(strings.TrimSpace(req.ToolName))) && sess.Phase != contracts.PhaseReview {
		branch := readGitBranchFast(sess.WorktreeRoot)
		if branch != "" && branch != "main" && branch != "master" && hasGitMergeHeadFast(sess.WorktreeRoot) {
			if paths := listGitUnmergedPaths(sess.WorktreeRoot); len(paths) > 0 {
				inMergeConflict = true
				mergeConflictPaths = paths
			}
		}
	}
	resp := e.policy.Evaluate(ToolCheckInput{
		Phase:              sess.Phase,
		WorktreeRoot:       sess.WorktreeRoot,
		PinnedSpecPath:     sess.PinnedSpecPath,
		ToolName:           req.ToolName,
		ToolArgs:           req.ToolArgs,
		InMergeConflict:    inMergeConflict,
		MergeConflictPaths: mergeConflictPaths,
	})
	if resp.Decision != hookwire.DecisionAllow {
		return resp
	}
	if isMutatingToolCall(req.ToolName, req.ToolArgs) {
		conflict, reason, claimed := e.CheckAndClaimWorktreeLease(sess, req)
		if conflict {
			return hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Status:   "lease_conflict",
				Reason:   reason,
			}
		}
		if claimed && e.cb.OnLeaseDirty != nil {
			e.cb.OnLeaseDirty()
		}
		if overlap, reason := e.CheckFileOverlapConflict(sess, req); overlap {
			return hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Status:   "file_overlap_conflict",
				Reason:   reason,
			}
		}
	}
	return resp
}

func (e *Engine) handlePostTool(ctx context.Context, sess *SessionBinding, req hookwire.Request) (hookwire.Response, string, string) {
	if req.ToolError != "" {
		return hookwire.Response{Decision: hookwire.DecisionAllow}, "", ""
	}
	toolLower := strings.ToLower(strings.TrimSpace(req.ToolName))
	if isWriteTool(toolLower) {
		if p := extractPath(req.ToolArgs); p != "" {
			if ev, err := CaptureFileEvidence(sess.WorktreeRoot, p); err == nil {
				e.mu.Lock()
				recordAgentWriteLocked(sess, ev.RelPath, ev.SHA256)
				e.recordTouchedFileLocked(sess, ev.RelPath)
				e.mu.Unlock()
				return hookwire.Response{Decision: hookwire.DecisionAllow}, ev.RelPath, ev.SHA256
			} else if errors.Is(err, os.ErrNotExist) {
				if rel, rErr := resolveInsideWorktree(sess.WorktreeRoot, p); rErr == nil {
					relSlash := filepath.ToSlash(rel)
					e.mu.Lock()
					recordAgentWriteLocked(sess, relSlash, "DELETED")
					e.recordTouchedFileLocked(sess, relSlash)
					e.mu.Unlock()
					return hookwire.Response{Decision: hookwire.DecisionAllow}, relSlash, "DELETED"
				}
			}
			return hookwire.Response{Decision: hookwire.DecisionAllow}, "", ""
		}
		// Инструменты без одиночного пути (например apply_patch): обновляем снимок измененных файлов.
		e.recordAgentDirtySnapshot(ctx, sess)
		return hookwire.Response{Decision: hookwire.DecisionAllow}, "", ""
	}
	if isMutatingToolCall(req.ToolName, req.ToolArgs) {
		e.recordAgentDirtySnapshot(ctx, sess)
	}
	return hookwire.Response{Decision: hookwire.DecisionAllow}, "", ""
}

func (e *Engine) handleStop(ctx context.Context, sess *SessionBinding, req hookwire.Request) hookwire.Response {
	if sess.Phase == contracts.PhaseSpec {
		if issues := openspec.ValidateAllActive(sess.WorktreeRoot); len(issues) > 0 {
			e.mu.Lock()
			sess.StopRetries++
			retries := sess.StopRetries
			maxRetries := sess.MaxStopRetries
			e.mu.Unlock()
			if maxRetries <= 0 {
				maxRetries = defaultMaxStopRetries
			}
			var sb strings.Builder
			for _, is := range issues {
				sb.WriteString("- " + is.String() + "\n")
			}
			if retries > maxRetries {
				return hookwire.Response{
					Decision: hookwire.DecisionAllow,
					Status:   "openspec_validation_limit_reached",
					Reason:   sb.String(),
				}
			}
			return hookwire.Response{
				Decision: hookwire.DecisionContinue,
				Reason:   fmt.Sprintf("OpenSpec validation failed (attempt %d/%d). Fix spec before stopping:\n%s", retries, maxRetries, sb.String()),
			}
		}
		return hookwire.Response{Decision: hookwire.DecisionAllow, Status: "spec_valid"}
	}
	if sess.Phase != contracts.PhaseImplement {
		return hookwire.Response{Decision: hookwire.DecisionAllow}
	}
	if sess.SpecDrifted {
		return hookwire.Response{
			Decision: hookwire.DecisionAllow,
			Status:   "spec_drift_blocks_admission",
			Reason:   "spec drift detected; admission skipped until re-pinned to latest approved spec",
		}
	}
	if localSpec := detectLocalSpecChange(sess); localSpec.Changed {
		return hookwire.Response{
			Decision: hookwire.DecisionAllow,
			Status:   "local_spec_changed_blocks_admission",
			Reason:   formatLocalSpecChangedNotice(sess.SpecSlug, sess.SpecSHA256, localSpec),
		}
	}

	snap, err := InspectGit(ctx, sess.WorktreeRoot)
	if err != nil {
		return hookwire.Response{
			Decision: hookwire.DecisionAllow,
			Status:   "git_unavailable",
			Reason:   err.Error(),
		}
	}

	plan, err := LoadChecksPlan(sess.WorktreeRoot)
	if err != nil {
		return hookwire.Response{
			Decision: hookwire.DecisionContinue,
			Reason:   fmt.Sprintf("invalid .harness/checks.json: %v", err),
		}
	}
	maxRetries := sess.MaxStopRetries
	if plan != nil && plan.MaxStopRetries > 0 {
		maxRetries = plan.MaxStopRetries
	}
	if maxRetries <= 0 {
		maxRetries = defaultMaxStopRetries
	}

	results, passed := RunChecks(ctx, sess.WorktreeRoot, plan)
	if !passed {
		e.mu.Lock()
		sess.StopRetries++
		retries := sess.StopRetries
		e.mu.Unlock()

		var failMsg strings.Builder
		for _, r := range results {
			if !r.Passed {
				fmt.Fprintf(&failMsg, "check %q failed (exit %d):\n%s", r.Name, r.ExitCode, r.Output)
			}
		}
		if retries > maxRetries {
			adm := contracts.Admission{
				ID:           uuid.NewString(),
				SessionID:    sess.SessionID,
				ActorID:      sess.ActorID,
				RepoName:     sess.RepoName,
				BranchName:   snap.Branch,
				CommitSHA:    snap.HeadSHA,
				SpecID:       sess.SpecID,
				SpecSHA256:   sess.SpecSHA256,
				ChecksPassed: false,
				Checks:       results,
				CreatedAt:    time.Now().UTC(),
			}
			if e.cb.OnAdmission != nil {
				_ = e.cb.OnAdmission(ctx, adm)
			}
			return hookwire.Response{
				Decision: hookwire.DecisionAllow,
				Status:   "checks_failed_limit_reached",
				Reason:   fmt.Sprintf("circuit breaker reached (%d/%d): %s", retries-1, maxRetries, failMsg.String()),
			}
		}
		return hookwire.Response{
			Decision: hookwire.DecisionContinue,
			Reason:   fmt.Sprintf("Deterministic Stop gate failed (attempt %d/%d). Fix before stopping:\n%s", retries, maxRetries, failMsg.String()),
		}
	}

	adm := contracts.Admission{
		ID:           uuid.NewString(),
		SessionID:    sess.SessionID,
		ActorID:      sess.ActorID,
		RepoName:     sess.RepoName,
		BranchName:   snap.Branch,
		CommitSHA:    snap.HeadSHA,
		SpecID:       sess.SpecID,
		SpecSHA256:   sess.SpecSHA256,
		ChecksPassed: true,
		Checks:       results,
		CreatedAt:    time.Now().UTC(),
	}
	_, _ = WriteAdmission(sess.WorktreeRoot, adm)
	if e.cb.OnAdmission != nil {
		_ = e.cb.OnAdmission(ctx, adm)
	}
	return hookwire.Response{
		Decision: hookwire.DecisionAllow,
		Status:   "admitted",
	}
}

func (e *Engine) resolveSession(cwd, sessionID string) *SessionBinding {
	e.mu.Lock()
	defer e.mu.Unlock()
	key := canonicalDir(cwd)

	// 1. Сначала ищем ближайший .context/session.json вверх от cwd, чтобы вложенный worktree
	// (.worktrees/<name>) никогда не перехватывался сессией родительского репозитория.
	if nearest := findNearestSessionRoot(key); nearest != "" {
		if s, ok := e.sessions[nearest]; ok {
			refreshSessionFromDisk(s)
			if isPlaceholderActorID(s.ActorID) && e.defaultActorID != "" {
				s.ActorID = e.defaultActorID
			}
			return s
		}
		if loaded, ok := loadSessionFile(nearest); ok {
			loaded.WorktreeRoot = nearest
			if loaded.MaxStopRetries <= 0 {
				loaded.MaxStopRetries = defaultMaxStopRetries
			}
			if isPlaceholderActorID(loaded.ActorID) && e.defaultActorID != "" {
				loaded.ActorID = e.defaultActorID
			}
			e.sessions[nearest] = loaded
			return loaded
		}
	}

	if s, ok := e.sessions[key]; ok {
		refreshSessionFromDisk(s)
		if isPlaceholderActorID(s.ActorID) && e.defaultActorID != "" {
			s.ActorID = e.defaultActorID
		}
		return s
	}

	// 2. Если .context/session.json не найден, ищем самый длинный родительский префикс в кэше.
	var bestRoot string
	var bestSession *SessionBinding
	for root, s := range e.sessions {
		if strings.HasPrefix(key, root+string(filepath.Separator)) && len(root) > len(bestRoot) {
			bestRoot = root
			bestSession = s
		}
	}
	if bestSession != nil {
		refreshSessionFromDisk(bestSession)
		if isPlaceholderActorID(bestSession.ActorID) && e.defaultActorID != "" {
			bestSession.ActorID = e.defaultActorID
		}
		return bestSession
	}

	// 3. Безопасный режим по умолчанию: review (только чтение), если явная SDD-сессия не была подготовлена.
	actorID := "unknown"
	if e.defaultActorID != "" {
		actorID = e.defaultActorID
	}
	s := &SessionBinding{
		SessionID:      firstNonEmpty(sessionID, uuid.NewString()),
		ActorID:        actorID,
		WorktreeRoot:   key,
		Phase:          contracts.PhaseReview,
		MaxStopRetries: defaultMaxStopRetries,
		IsFallback:     true,
	}
	e.sessions[key] = s
	return s
}

func findNearestSessionRoot(dir string) string {
	cur := canonicalDir(dir)
	for cur != "" {
		if HasSessionFile(cur) {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}

func (e *Engine) findMatchingNestedWorktreeForSession(rootDir string, agent hookwire.AgentKind, hookSessionID string) string {
	want := strings.TrimSpace(hookSessionID)
	if want == "" {
		return ""
	}
	wtBase := filepath.Join(canonicalDir(rootDir), ".worktrees")
	entries, err := os.ReadDir(wtBase)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dir := filepath.Join(wtBase, entry.Name())
		info, statErr := os.Stat(dir)
		if statErr != nil || !info.IsDir() || !HasSessionFile(dir) {
			continue
		}
		key := canonicalDir(dir)
		e.mu.Lock()
		if existing, ok := e.sessions[key]; ok && sessionMatchesTarget(existing, want) {
			if existing.LastAgentKind == "" || agent == "" || existing.LastAgentKind == agent {
				e.mu.Unlock()
				return dir
			}
		}
		e.mu.Unlock()
		if loaded, ok := loadSessionFile(dir); ok && sessionMatchesTarget(loaded, want) {
			if loaded.AgentConversationOwner == "" || agent == "" || strings.EqualFold(loaded.AgentConversationOwner, string(agent)) {
				return dir
			}
		}
	}
	return ""
}

func findSingleActiveNestedWorktree(rootDir string) string {
	wtBase := filepath.Join(canonicalDir(rootDir), ".worktrees")
	entries, err := os.ReadDir(wtBase)
	if err != nil {
		return ""
	}
	var activeFeatureCount int
	var implOrReview []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(wtBase, e.Name())
		info, statErr := os.Stat(dir)
		if statErr != nil || !info.IsDir() || !HasSessionFile(dir) {
			continue
		}
		loaded, ok := loadSessionFile(dir)
		if !ok {
			continue
		}
		// Игнорируем холостые/архивированные worktree (phase=spec и пустой spec_slug).
		if loaded.Phase == contracts.PhaseSpec && strings.TrimSpace(loaded.SpecSlug) == "" {
			continue
		}
		activeFeatureCount++
		if (loaded.Phase == contracts.PhaseImplement || loaded.Phase == contracts.PhaseReview) && strings.TrimSpace(loaded.SpecSlug) != "" {
			implOrReview = append(implOrReview, dir)
		}
	}
	if activeFeatureCount == 1 && len(implOrReview) == 1 {
		return implOrReview[0]
	}
	return ""
}

func findNestedSessionRootForTool(cwd, toolName string, toolArgs map[string]any) string {
	rawPath := extractPath(toolArgs)
	if rawPath == "" && isShellTool(strings.ToLower(strings.TrimSpace(toolName))) {
		rawPath = extractNestedWorktreeFromShell(extractCommand(toolArgs))
	}
	if rawPath == "" {
		return ""
	}
	cwdRoot := canonicalDir(cwd)
	rel, err := resolveInsideWorktree(cwdRoot, rawPath)
	if err != nil || rel == "" {
		return ""
	}
	candidate := filepath.Join(cwdRoot, filepath.FromSlash(rel))
	info, statErr := os.Stat(candidate)
	dir := candidate
	if statErr != nil || !info.IsDir() {
		dir = filepath.Dir(candidate)
	}
	for dir != "" && dir != cwdRoot && strings.HasPrefix(dir, cwdRoot+string(filepath.Separator)) {
		if HasSessionFile(dir) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

func extractNestedWorktreeFromShell(cmd string) string {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" || parentDirSegmentRe.MatchString(trimmed) {
		return ""
	}
	if m := nestedShellRe.FindStringSubmatch(trimmed); len(m) > 0 {
		target := strings.Trim(firstNonEmpty(m[1], m[2]), `"'`)
		if target != "" && !strings.Contains(target, "..") {
			return target
		}
	}
	matches := nestedWorktreePathRe.FindAllStringSubmatch(trimmed, -1)
	if len(matches) == 0 {
		return ""
	}
	var unique string
	for _, m := range matches {
		candidate := strings.TrimSpace(m[1])
		if candidate == "" || strings.Contains(candidate, "..") {
			return ""
		}
		if unique == "" {
			unique = candidate
		} else if unique != candidate {
			return ""
		}
	}
	return unique
}

// refreshSessionFromDisk перезагружает изменяемые метаданные сессии из .context/session.json,
// чтобы переключения фаз или утверждения спецификаций вступали в силу немедленно без перезапуска harnessd.
func refreshSessionFromDisk(s *SessionBinding) {
	if s == nil || s.WorktreeRoot == "" {
		return
	}
	loaded, ok := loadSessionFile(s.WorktreeRoot)
	if !ok {
		return
	}
	if loaded.SessionID != "" && (s.SessionID == "" || s.IsFallback || s.ActorID == "unknown") {
		s.SessionID = loaded.SessionID
	}
	s.IsFallback = false
	if loaded.Phase != "" {
		s.Phase = loaded.Phase
	}
	specChanged := loaded.SpecSlug != s.SpecSlug || loaded.SpecSHA256 != s.SpecSHA256
	s.SpecSlug = loaded.SpecSlug
	s.SpecID = loaded.SpecID
	s.SpecSHA256 = loaded.SpecSHA256
	s.PinnedSpecPath = loaded.PinnedSpecPath
	s.SpecApproved = loaded.SpecApproved
	if loaded.SpecDrifted || specChanged {
		s.SpecDrifted = loaded.SpecDrifted
	}
	if loaded.RepoName != "" {
		s.RepoName = loaded.RepoName
	}
	if loaded.ActorID != "" {
		s.ActorID = loaded.ActorID
	}
	if loaded.MaxStopRetries > 0 {
		s.MaxStopRetries = loaded.MaxStopRetries
	}
	s.TaskID = loaded.TaskID
	if loaded.Branch != "" {
		s.Branch = loaded.Branch
	} else if b := readGitBranchFast(s.WorktreeRoot); b != "" {
		s.Branch = b
	}
	diskConvID := strings.TrimSpace(loaded.AgentConversationID)
	diskOwner := strings.TrimSpace(loaded.AgentConversationOwner)
	diskReleasedAt := strings.TrimSpace(loaded.LeaseReleasedAt)
	diskSig := diskOwnerSignature(diskConvID, diskOwner, diskReleasedAt)
	if s.LastDiskOwnerSig == "" {
		s.LastDiskOwnerSig = diskOwnerSignature(s.AgentConversationID, s.AgentConversationOwner, s.LeaseReleasedAt)
	}
	if diskSig != s.LastDiskOwnerSig {
		s.LastDiskOwnerSig = diskSig
		s.AgentConversationID = diskConvID
		s.AgentConversationOwner = diskOwner
		s.LeaseReleasedAt = diskReleasedAt
		if diskConvID == "" && diskOwner == "" {
			// Локальный lease освобожден через CLI/файл сессии.
			s.LastHookSessionID = ""
			s.LastAgentKind = ""
			s.LastActivitySummary = ""
			s.IsBusy = false
			s.LeaseReleased = true
		} else {
			// Локальный takeover в .ctx/session.json: немедленно переводим in-memory владельца.
			s.LastHookSessionID = diskConvID
			if diskOwner != "" {
				s.LastAgentKind = hookwire.AgentKind(diskOwner)
			}
			s.LastActivitySummary = ""
			s.IsBusy = false
			s.LeaseReleased = false
			s.LastActiveAt = time.Now().UTC()
		}
	}
}

// EvictSession удаляет кэшированную сессию удаленного worktree из памяти Engine.
func (e *Engine) EvictSession(worktreeRoot string) {
	key := canonicalDir(worktreeRoot)
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.sessions, key)
	delete(e.touchedFiles, key)
	delete(e.touchedPeers, key)
	delete(e.touchedWriteSeq, key)
}

// tryAttachNestedWorktree атомарно проверяет владельца вложенного worktree (в памяти и в .ctx/session.json)
// и привязывает текущую сессию, предотвращая перехват активного worktree другим параллельным агентом.
func (e *Engine) tryAttachNestedWorktree(nestedRoot string, agent hookwire.AgentKind, hookSessionID string, ev hookwire.EventKind) (*SessionBinding, bool) {
	key := canonicalDir(nestedRoot)
	incoming := strings.TrimSpace(hookSessionID)

	e.mu.Lock()
	defer e.mu.Unlock()

	existing, ok := e.sessions[key]
	if !ok || existing == nil {
		loaded, loadedOK := loadSessionFile(key)
		if !loadedOK {
			return nil, false
		}
		loaded.WorktreeRoot = key
		if strings.TrimSpace(loaded.Branch) == "" {
			loaded.Branch = readGitBranchFast(key)
		}
		if loaded.MaxStopRetries <= 0 {
			loaded.MaxStopRetries = defaultMaxStopRetries
		}
		if isPlaceholderActorID(loaded.ActorID) && e.defaultActorID != "" {
			loaded.ActorID = e.defaultActorID
		}
		existing = loaded
		e.sessions[key] = existing
	} else {
		refreshSessionFromDisk(existing)
		if isPlaceholderActorID(existing.ActorID) && e.defaultActorID != "" {
			existing.ActorID = e.defaultActorID
		}
	}

	ownerAgent := existing.LastAgentKind
	if ownerAgent == "" && strings.TrimSpace(existing.AgentConversationOwner) != "" {
		ownerAgent = hookwire.AgentKind(strings.TrimSpace(existing.AgentConversationOwner))
	}
	ownerSession := strings.TrimSpace(existing.LastHookSessionID)
	if ownerSession == "" {
		ownerSession = strings.TrimSpace(existing.AgentConversationID)
	}

	if ownerAgent != "" {
		if agent == "" || ownerAgent != agent {
			return nil, false
		}
		if ownerSession != "" {
			if incoming == "" {
				return nil, false
			}
			if ownerSession != incoming {
				staleIdle := !existing.IsBusy && !existing.LastActiveAt.IsZero() && time.Since(existing.LastActiveAt) > 30*time.Minute
				if !staleIdle {
					return nil, false
				}
			}
		}
	}

	if ev == hookwire.EventSessionStart || ev == hookwire.EventBeforeTurn {
		if agent != "" {
			existing.LastAgentKind = agent
		}
		if incoming != "" {
			existing.LastHookSessionID = incoming
		}
		existing.LastActiveAt = time.Now().UTC()
	}
	return existing, true
}

// FindWakeTargets возвращает активные агентские сессии, которым адресовано событие пробуждения.
// Если задан targetSessionID и найдена совпадающая сессия, возвращается строго она (для параллельных агентов одного актора).
func (e *Engine) FindWakeTargets(actorIDs []string, excludeActorID, taskID string, targetSessionID ...string) []WakeTarget {
	allow := make(map[string]struct{}, len(actorIDs))
	for _, a := range actorIDs {
		if trimmed := strings.TrimSpace(a); trimmed != "" {
			allow[trimmed] = struct{}{}
		}
	}
	exclude := strings.TrimSpace(excludeActorID)
	wantTask := strings.TrimSpace(taskID)
	wantSession := ""
	if len(targetSessionID) > 0 {
		wantSession = strings.TrimSpace(targetSessionID[0])
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	var exactSession []WakeTarget
	var exactTask []WakeTarget
	var fallbackMatches []WakeTarget
	for key, s := range e.sessions {
		if s == nil {
			continue
		}
		if !isActiveWorktreeDir(s.WorktreeRoot) {
			delete(e.sessions, key)
			continue
		}
		actor := strings.TrimSpace(s.ActorID)
		if exclude != "" && actor == exclude {
			continue
		}
		if len(allow) > 0 {
			if _, ok := allow[actor]; !ok {
				continue
			}
		}
		agentKind := s.LastAgentKind
		convID := strings.TrimSpace(s.AgentConversationID)
		if agentKind == "" && strings.EqualFold(strings.TrimSpace(s.AgentConversationOwner), string(hookwire.AgentAgy)) && convID != "" {
			agentKind = hookwire.AgentAgy
		}
		if convID == "" && agentKind == hookwire.AgentAgy {
			convID = strings.TrimSpace(s.LastHookSessionID)
		}
		sessionID := strings.TrimSpace(s.LastHookSessionID)
		if agentKind == "" && convID == "" {
			continue
		}
		tgt := WakeTarget{
			WorktreeRoot:   s.WorktreeRoot,
			ActorID:        actor,
			TaskID:         strings.TrimSpace(s.TaskID),
			AgentKind:      agentKind,
			ConversationID: convID,
			SessionID:      sessionID,
			IsBusy:         s.IsBusy,
		}
		if wantSession != "" && sessionMatchesTarget(s, wantSession) {
			exactSession = append(exactSession, tgt)
			continue
		}
		if wantTask != "" {
			if strings.EqualFold(tgt.TaskID, wantTask) {
				exactTask = append(exactTask, tgt)
			} else if tgt.TaskID == "" {
				fallbackMatches = append(fallbackMatches, tgt)
			}
			continue
		}
		fallbackMatches = append(fallbackMatches, tgt)
	}
	if len(exactSession) > 0 {
		return exactSession
	}
	if len(exactTask) > 0 {
		return exactTask
	}
	return fallbackMatches
}

func diskOwnerSignature(convID, owner, releasedAt string) string {
	return strings.TrimSpace(convID) + "|" + strings.ToLower(strings.TrimSpace(owner)) + "|" + strings.TrimSpace(releasedAt)
}

func loadSessionFile(dir string) (*SessionBinding, bool) {
	raw, err := os.ReadFile(SessionFilePath(dir))
	if err != nil {
		return nil, false
	}
	var b SessionBinding
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, false
	}
	b.LastDiskOwnerSig = diskOwnerSignature(b.AgentConversationID, b.AgentConversationOwner, b.LeaseReleasedAt)
	return &b, true
}

func canonicalDir(dir string) string {
	if dir == "" {
		dir, _ = os.Getwd()
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return dir
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func listExistingCapabilities(worktreeRoot string, limit int) []string {
	entries, err := os.ReadDir(filepath.Join(worktreeRoot, "openspec", "specs"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		out = append(out, e.Name())
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

var (
	safeShellBinPathRe = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	safeShellBinNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	safeShellSubcmdRe  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,23}$`)

	shellSubcommandBinaries = map[string]bool{
		"go":      true,
		"git":     true,
		"docker":  true,
		"make":    true,
		"ctx":     true,
		"kubectl": true,
		"psql":    true,
		"goose":   true,
		"sqlc":    true,
	}
)

// formatSafeActivitySummary формирует безопасную короткую сводку активности инструмента
// без сырых аргументов, флагов, токенов, промптов и абсолютных путей ФС хоста.
func formatSafeActivitySummary(worktreeRoot, toolName string, args map[string]any) string {
	tool := sanitizeActivityText(toolName)
	tool = strings.ReplaceAll(tool, " ", "")
	if tool == "" {
		return ""
	}
	var summary string
	if p := extractPath(args); p != "" {
		if rel, err := resolveInsideWorktree(worktreeRoot, p); err == nil {
			rel = filepath.ToSlash(strings.TrimSpace(rel))
			if rel != "" && rel != "." {
				summary = tool + " " + rel
			} else {
				summary = tool
			}
		} else {
			summary = tool
		}
	} else if isShellTool(strings.ToLower(tool)) {
		if prefix := safeShellCommandPrefix(extractCommand(args)); prefix != "" {
			summary = tool + " " + prefix
		} else {
			summary = tool
		}
	} else {
		summary = tool
	}
	return sanitizeActivityText(summary)
}

func safeShellCommandPrefix(cmd string) string {
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return ""
	}
	rawBin := fields[0]
	if strings.HasPrefix(rawBin, "-") || !safeShellBinPathRe.MatchString(rawBin) {
		return ""
	}
	bin := filepath.Base(rawBin)
	if bin == "." || bin == ".." || bin == "/" || !safeShellBinNameRe.MatchString(bin) {
		return ""
	}
	if len(fields) > 1 && shellSubcommandBinaries[strings.ToLower(bin)] && safeShellSubcmdRe.MatchString(fields[1]) {
		return bin + " " + fields[1]
	}
	return bin
}

func sanitizeActivityText(raw string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		switch {
		case r == '\r' || r == '\n' || r == '\t':
			b.WriteByte(' ')
		case r < 0x20 || r == 0x7f:
			continue
		default:
			b.WriteRune(r)
		}
	}
	cleaned := strings.Join(strings.Fields(b.String()), " ")
	if utf8.RuneCountInString(cleaned) > 160 {
		runes := []rune(cleaned)
		cleaned = string(runes[:160])
	}
	return cleaned
}
