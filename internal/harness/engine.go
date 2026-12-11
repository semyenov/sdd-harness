package harness

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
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
	PendingPageDecisions   []PageDecision     `json:"-"`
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

// PeerPresence хранит in-memory присутствие конкретной IDE-сессии агента (codex/agy/pi-go)
// по реальному hook session_id, позволяя нескольким агентам одновременно присутствовать на main.
type PeerPresence struct {
	SessionID    string
	AgentKind    hookwire.AgentKind
	WorktreeRoot string
	RepoName     string
	Branch       string
	ActorID      string
	LastActiveAt time.Time
	IsBusy       bool
}

const peerPresenceTTL = 10 * time.Minute

// Engine детерминированно обрабатывает канонические сообщения hookwire.Request.
type Engine struct {
	mu                 sync.Mutex
	scanner            *Scanner
	policy             *PolicyEngine
	sessions           map[string]*SessionBinding     // ключ -- очищенный реальный путь worktree
	peerPresence       map[string]PeerPresence        // ключ -- реальный hook session_id
	peerPendingNotices map[string][]string            // ключ -- реальный hook session_id -> L0-подсказки
	remoteLeases       map[string]RemoteLease         // ключ -- логический worktree_key
	touchedFiles       map[string]map[string]struct{} // ключ -- очищенный путь worktree -> множество измененных relPath
	touchedPeers       map[string]touchedPeerMeta     // ключ -- очищенный путь worktree -> метаданные peer-сессии
	touchedWriteSeq    map[string]uint64              // seq последней локальной записи PostTool по worktree
	touchedSeq         uint64
	pendingByCall      map[string]string   // ключ sessionID:call:toolCallID -> actionID
	pendingByTool      map[string][]string // FIFO-очередь sessionID:tool:toolName -> []actionID
	defaultActorID     string
	cb                 EngineCallbacks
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
		scanner:            scanner,
		policy:             policy,
		sessions:           make(map[string]*SessionBinding),
		peerPresence:       make(map[string]PeerPresence),
		peerPendingNotices: make(map[string][]string),
		remoteLeases:       make(map[string]RemoteLease),
		touchedFiles:       make(map[string]map[string]struct{}),
		touchedPeers:       make(map[string]touchedPeerMeta),
		touchedWriteSeq:    make(map[string]uint64),
		pendingByCall:      make(map[string]string),
		pendingByTool:      make(map[string][]string),
		cb:                 cb,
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
	for sid, p := range e.peerPresence {
		if isPlaceholderActorID(p.ActorID) {
			p.ActorID = id
			e.peerPresence[sid] = p
		}
	}
}

// PeerPresenceSnapshot возвращает свежие записи присутствия IDE-агентов (TTL 10 минут)
// и очищает истекшие записи.
func (e *Engine) PeerPresenceSnapshot() []PeerPresence {
	now := time.Now().UTC()
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]PeerPresence, 0, len(e.peerPresence))
	for sid, p := range e.peerPresence {
		if now.Sub(p.LastActiveAt) > peerPresenceTTL || !isActiveWorktreeDir(p.WorktreeRoot) {
			delete(e.peerPresence, sid)
			delete(e.peerPendingNotices, sid)
			continue
		}
		out = append(out, p)
	}
	return out
}

func appendPeerNoticeLocked(m map[string][]string, sid, notice string) {
	if m == nil || sid == "" || notice == "" {
		return
	}
	if slices.Contains(m[sid], notice) {
		return
	}
	list := m[sid]
	list = append(list, notice)
	if len(list) > 10 {
		list = list[len(list)-10:]
	}
	m[sid] = list
}

func presenceWorktreeKey(p PeerPresence) string {
	repo := strings.TrimSpace(p.RepoName)
	branch := strings.TrimSpace(p.Branch)
	agent := contracts.SanitizeAgentKind(string(p.AgentKind))
	if repo == "" || branch == "" {
		base := WorktreeLogicalKey(repo, p.WorktreeRoot, branch)
		if base == "" {
			return ""
		}
		if agent == "" {
			return base
		}
		return contracts.SanitizeWorktreeKey(base + "@" + agent)
	}
	if agent == "" {
		return contracts.SanitizeWorktreeKey(repo + "/" + branch)
	}
	return contracts.SanitizeWorktreeKey(fmt.Sprintf("%s/%s@%s", repo, branch, agent))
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
// Все ссылочные поля (map/slice) копируются независимо, исключая гонки при конкурентном чтении снимков.
func (e *Engine) SessionsSnapshot() []SessionBinding {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]SessionBinding, 0, len(e.sessions))
	for _, s := range e.sessions {
		if s == nil {
			continue
		}
		out = append(out, cloneSessionBindingSnapshot(s))
	}
	return out
}

func cloneSessionBindingSnapshot(s *SessionBinding) SessionBinding {
	cp := *s
	cp.LastHubSpecs = maps.Clone(s.LastHubSpecs)
	cp.LastHubProposals = maps.Clone(s.LastHubProposals)
	cp.PendingNotices = slices.Clone(s.PendingNotices)
	if len(s.PendingPageDecisions) > 0 {
		cp.PendingPageDecisions = make([]PageDecision, len(s.PendingPageDecisions))
		for i, d := range s.PendingPageDecisions {
			d.SelectedIDs = slices.Clone(d.SelectedIDs)
			cp.PendingPageDecisions[i] = d
		}
	} else {
		cp.PendingPageDecisions = nil
	}
	cp.AgentWrittenHashes = maps.Clone(s.AgentWrittenHashes)
	cp.ObservedFileHashes = maps.Clone(s.ObservedFileHashes)
	cp.AgentWriteSeqs = maps.Clone(s.AgentWriteSeqs)
	return cp
}

func advanceLastActiveAtLocked(s *SessionBinding, now time.Time) {
	if s == nil {
		return
	}
	if s.LastActiveAt.IsZero() || now.After(s.LastActiveAt) {
		s.LastActiveAt = now
	}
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
	if slices.Contains(s.PendingNotices, notice) {
		return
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
	activity := e.updateSessionActivityAndPresence(sess, req)
	sessID := activity.sessionID
	sessActorID := activity.actorID
	sessPhase = activity.phase
	sessWorktreeRoot = activity.worktreeRoot
	if e.cb.OnLeaseDirty != nil && activity.leaseChanged {
		e.cb.OnLeaseDirty()
	}
	spool := activity.auditSpool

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
	var auditReasonOverride string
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
		resp, auditReasonOverride = e.handleStop(ctx, sess, req)
	default:
		resp = hookwire.Response{Decision: hookwire.DecisionAllow}
	}

	switch req.Event {
	case hookwire.EventSessionStart, hookwire.EventBeforeTurn, hookwire.EventPreTool, hookwire.EventPostTool, hookwire.EventStop:
		if decCtx := e.drainPageDecisionContext(sess); decCtx != "" {
			resp.InjectContext = appendInjectContext(resp.InjectContext, decCtx)
		}
	}

	e.mu.Lock()
	auditActorID := sess.ActorID
	auditSessionID := sess.SessionID
	auditPhase := sess.Phase
	e.mu.Unlock()
	auditReason := resp.Reason
	if auditReasonOverride != "" {
		auditReason = auditReasonOverride
	}
	auditEv := contracts.AuditEvent{
		OccurredAt:    time.Now().UTC(),
		ActorID:       auditActorID,
		AgentKind:     string(req.Agent),
		SessionID:     auditSessionID,
		Phase:         auditPhase,
		HookEvent:     string(req.Event),
		ToolName:      req.ToolName,
		Decision:      string(resp.Decision),
		Reason:        auditReason,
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
						// Remove unused pre-action marker since action is denied before execution.
						_ = spool.RemovePendingMarker(markerActionID)
						e.removePendingActionByID(sessID, markerActionID)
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

// sessionSnapshot хранит потокобезопасный снимок скалярных полей SessionBinding,
// снятый под e.mu.Lock(), исключая гонки при чтении вне мьютекса.
type sessionSnapshot struct {
	SessionID      string
	ActorID        string
	RepoName       string
	WorktreeRoot   string
	Branch         string
	Phase          contracts.SDDPhase
	SpecID         string
	SpecSlug       string
	SpecSHA256     string
	SpecApproved   bool
	PinnedSpecPath string
	SpecDrifted    bool
	LastSeenSeq    int64
	MaxStopRetries int
	TaskID         string
}

func snapshotSessionLocked(s *SessionBinding) sessionSnapshot {
	if s == nil {
		return sessionSnapshot{}
	}
	return sessionSnapshot{
		SessionID:      s.SessionID,
		ActorID:        s.ActorID,
		RepoName:       s.RepoName,
		WorktreeRoot:   s.WorktreeRoot,
		Branch:         s.Branch,
		Phase:          s.Phase,
		SpecID:         s.SpecID,
		SpecSlug:       s.SpecSlug,
		SpecSHA256:     s.SpecSHA256,
		SpecApproved:   s.SpecApproved,
		PinnedSpecPath: s.PinnedSpecPath,
		SpecDrifted:    s.SpecDrifted,
		LastSeenSeq:    s.LastSeenSeq,
		MaxStopRetries: s.MaxStopRetries,
		TaskID:         s.TaskID,
	}
}

func (e *Engine) snapshotSession(s *SessionBinding) sessionSnapshot {
	if s == nil {
		return sessionSnapshot{}
	}
	e.mu.Lock()
	snap := snapshotSessionLocked(s)
	e.mu.Unlock()
	return snap
}

func (e *Engine) matchPendingMarkerOnDisk(spool *AuditSpool, sess *SessionBinding, toolCallID, toolName string) (string, string) {
	if spool == nil || sess == nil {
		return "", ""
	}
	e.mu.Lock()
	sessID := sess.SessionID
	worktreeRoot := sess.WorktreeRoot
	e.mu.Unlock()
	if id := spool.MatchPendingMarker(sessID, toolCallID, toolName); id != "" {
		return id, sessID
	}
	if worktreeRoot == "" {
		return "", ""
	}
	e.mu.Lock()
	prefix := worktreeRoot + string(filepath.Separator)
	var nestedSessions []string
	var nestedRoots []string
	for root, s := range e.sessions {
		if s != nil && s.SessionID != sessID && strings.HasPrefix(root, prefix) {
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
	return spool.MatchPendingMarkerInSubtree(worktreeRoot, toolCallID, toolName)
}

func (e *Engine) removePendingActionByID(sessionID, actionID string) {
	if actionID == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.removePendingActionByIDLocked(sessionID, actionID)
}

func (e *Engine) removePendingActionByIDLocked(sessionID, actionID string) {
	callPrefix := sessionID + ":call:"
	for k, id := range e.pendingByCall {
		if strings.HasPrefix(k, callPrefix) && id == actionID {
			delete(e.pendingByCall, k)
		}
	}
	toolPrefix := sessionID + ":tool:"
	for tk, q := range e.pendingByTool {
		if !strings.HasPrefix(tk, toolPrefix) {
			continue
		}
		filtered := q[:0]
		for _, qid := range q {
			if qid != actionID {
				filtered = append(filtered, qid)
			}
		}
		if len(filtered) == 0 {
			delete(e.pendingByTool, tk)
		} else {
			e.pendingByTool[tk] = filtered
		}
	}
}

func (e *Engine) popPendingForSessionLocked(sessionID, toolCallID, toolName string) string {
	if toolCallID != "" {
		k := sessionID + ":call:" + toolCallID
		if id, ok := e.pendingByCall[k]; ok {
			e.removePendingActionByIDLocked(sessionID, id)
			return id
		}
	}
	if toolName != "" {
		tk := sessionID + ":tool:" + toolName
		if q := e.pendingByTool[tk]; len(q) > 0 {
			for _, id := range q {
				if toolCallID != "" && e.isActionBoundToCallLocked(sessionID, id) {
					continue
				}
				e.removePendingActionByIDLocked(sessionID, id)
				return id
			}
		}
	}
	return ""
}

func (e *Engine) isActionBoundToCallLocked(sessionID, actionID string) bool {
	callPrefix := sessionID + ":call:"
	for k, id := range e.pendingByCall {
		if strings.HasPrefix(k, callPrefix) && id == actionID {
			return true
		}
	}
	return false
}
