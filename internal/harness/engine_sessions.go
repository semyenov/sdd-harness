package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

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
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			// Stop at git worktree boundary so isolated worktrees do not inherit an ancestor session (e.g. $HOME/.ctx).
			return ""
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
	if loaded.ActorID != "" && (!isPlaceholderActorID(loaded.ActorID) || isPlaceholderActorID(s.ActorID)) {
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

// DeliverTaskContextNotice доставляет metadata-only L0-уведомление всем активным и подписанным
// локальным агентским сессиям контекста задачи (по task_id, session_id, worktree_key или actor_id).
// Занятым сессиям добавляет в PendingNotices (для BeforeTurn), idle-сессиям возвращает WakeTarget.
func (e *Engine) DeliverTaskContextNotice(notice, taskID string, targetSessions, targetWorktrees, targetActors []string) ([]WakeTarget, bool) {
	notice = strings.TrimSpace(notice)
	if notice == "" {
		return nil, false
	}
	wantTaskID := strings.TrimSpace(taskID)
	sessSet := make(map[string]bool, len(targetSessions))
	for _, s := range targetSessions {
		if v := strings.TrimSpace(s); v != "" {
			sessSet[v] = true
		}
	}
	wtSet := make(map[string]bool, len(targetWorktrees))
	for _, w := range targetWorktrees {
		if v := contracts.SanitizeWorktreeKey(w); v != "" {
			wtSet[strings.ToLower(v)] = true
		}
	}
	actorSet := make(map[string]bool, len(targetActors))
	for _, a := range targetActors {
		if v := strings.TrimSpace(a); v != "" {
			actorSet[strings.ToLower(v)] = true
		}
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	var idleTargets []WakeTarget
	delivered := false
	for key, s := range e.sessions {
		if s == nil {
			continue
		}
		if !isActiveWorktreeDir(s.WorktreeRoot) {
			delete(e.sessions, key)
			continue
		}
		if s.LeaseReleased {
			continue
		}
		matched := false
		if wantTaskID != "" && strings.TrimSpace(s.TaskID) == wantTaskID {
			matched = true
		}
		if !matched && len(sessSet) > 0 {
			for sid := range sessSet {
				if sessionMatchesTarget(s, sid) {
					matched = true
					break
				}
			}
		}
		if !matched && len(wtSet) > 0 {
			wk := strings.ToLower(worktreeKeyForSession(s))
			altWK := strings.ToLower(WorktreeLogicalKey(s.RepoName, s.WorktreeRoot, ""))
			if (wk != "" && wtSet[wk]) || (altWK != "" && wtSet[altWK]) {
				matched = true
			}
		}
		if !matched && len(actorSet) > 0 {
			if actorSet[strings.ToLower(strings.TrimSpace(s.ActorID))] {
				matched = true
			}
		}
		if !matched {
			continue
		}
		delivered = true
		appendPendingNotice(s, notice)
		if s.IsBusy {
			continue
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
		if sessionID == "" {
			sessionID = strings.TrimSpace(s.SessionID)
		}
		if agentKind == "" && convID == "" && sessionID == "" {
			continue
		}
		idleTargets = append(idleTargets, WakeTarget{
			WorktreeRoot:   s.WorktreeRoot,
			ActorID:        strings.TrimSpace(s.ActorID),
			TaskID:         strings.TrimSpace(s.TaskID),
			AgentKind:      agentKind,
			ConversationID: convID,
			SessionID:      sessionID,
		})
	}
	return idleTargets, delivered
}

// DeliverPeerConsultNotice доставляет L0-уведомление целевой локальной сессии по recipient_session_id
// (с fallback по recipient_worktree_key), исключая сессию-отправителя (excludeSessionID) и чужих акторов
// (если задан recipientActorID) и освобожденные leases (LeaseReleased).
// Для занятых сессий (IsBusy=true) уведомление только ставится в PendingNotices (для BeforeTurn),
// а для свободных (IsBusy=false) дополнительно возвращаются WakeTarget для пробуждения через WakeRouter.
func (e *Engine) DeliverPeerConsultNotice(notice, recipientActorID, recipientSessionID, recipientWorktreeKey, excludeSessionID string) ([]WakeTarget, bool) {
	notice = strings.TrimSpace(notice)
	if notice == "" {
		return nil, false
	}
	wantActor := strings.TrimSpace(recipientActorID)
	wantSess := strings.TrimSpace(recipientSessionID)
	wantWT := contracts.SanitizeWorktreeKey(recipientWorktreeKey)
	exclSess := strings.TrimSpace(excludeSessionID)
	if wantSess == "" && wantWT == "" {
		return nil, false
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	var exactSession []*SessionBinding
	var exactWorktree []*SessionBinding
	releasedSessions := make(map[string]bool)
	for key, s := range e.sessions {
		if s == nil {
			continue
		}
		if !isActiveWorktreeDir(s.WorktreeRoot) {
			delete(e.sessions, key)
			continue
		}
		if s.LeaseReleased {
			if sid := strings.TrimSpace(s.LastHookSessionID); sid != "" {
				releasedSessions[sid] = true
			}
			if sid := strings.TrimSpace(s.SessionID); sid != "" {
				releasedSessions[sid] = true
			}
			continue
		}
		// Shared main/spec sessions without SpecSlug route exclusively through per-session peerPresence
		// so notices for one agent on main cannot leak into another agent's BeforeTurn.
		if s.Phase == contracts.PhaseSpec && strings.TrimSpace(s.SpecSlug) == "" {
			continue
		}
		if wantActor != "" && !strings.EqualFold(strings.TrimSpace(s.ActorID), wantActor) {
			continue
		}
		if exclSess != "" && sessionMatchesTarget(s, exclSess) {
			continue
		}
		if wantSess != "" && sessionMatchesTarget(s, wantSess) {
			exactSession = append(exactSession, s)
			continue
		}
		if wantSess == "" && wantWT != "" {
			wk := worktreeKeyForSession(s)
			altWK := WorktreeLogicalKey(s.RepoName, s.WorktreeRoot, "")
			if strings.EqualFold(wk, wantWT) || strings.EqualFold(altWK, wantWT) {
				exactWorktree = append(exactWorktree, s)
			}
		}
	}

	matched := exactSession
	if len(matched) == 0 {
		matched = exactWorktree
	}

	var idleTargets []WakeTarget
	matchedSessions := make(map[string]bool)
	delivered := false
	for _, s := range matched {
		delivered = true
		appendPendingNotice(s, notice)
		if sid := strings.TrimSpace(s.LastHookSessionID); sid != "" {
			matchedSessions[sid] = true
		}
		if sid := strings.TrimSpace(s.SessionID); sid != "" {
			matchedSessions[sid] = true
		}
		if s.IsBusy {
			continue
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
		if sessionID == "" {
			sessionID = strings.TrimSpace(s.SessionID)
		}
		if agentKind == "" && convID == "" && sessionID == "" {
			continue
		}
		idleTargets = append(idleTargets, WakeTarget{
			WorktreeRoot:   s.WorktreeRoot,
			ActorID:        strings.TrimSpace(s.ActorID),
			TaskID:         strings.TrimSpace(s.TaskID),
			AgentKind:      agentKind,
			ConversationID: convID,
			SessionID:      sessionID,
			IsBusy:         false,
		})
	}

	// Также проверяем живые presence-сессии на main (peerPresence), если целевая сессия не была
	// покрыта активным feature worktree.
	now := time.Now().UTC()
	for sid, p := range e.peerPresence {
		if now.Sub(p.LastActiveAt) > peerPresenceTTL || !isActiveWorktreeDir(p.WorktreeRoot) {
			delete(e.peerPresence, sid)
			delete(e.peerPendingNotices, sid)
			continue
		}
		if matchedSessions[p.SessionID] || releasedSessions[p.SessionID] {
			continue
		}
		if wantActor != "" && !strings.EqualFold(strings.TrimSpace(p.ActorID), wantActor) {
			continue
		}
		if exclSess != "" && strings.EqualFold(p.SessionID, exclSess) {
			continue
		}
		hit := false
		if wantSess != "" {
			hit = strings.EqualFold(p.SessionID, wantSess)
		} else if wantWT != "" {
			pwk := presenceWorktreeKey(p)
			baseWK := WorktreeLogicalKey(p.RepoName, p.WorktreeRoot, p.Branch)
			hit = strings.EqualFold(pwk, wantWT) || strings.EqualFold(baseWK, wantWT)
		}
		if !hit {
			continue
		}
		delivered = true
		appendPeerNoticeLocked(e.peerPendingNotices, p.SessionID, notice)
		if p.IsBusy {
			continue
		}
		convID := ""
		if p.AgentKind == hookwire.AgentAgy || p.AgentKind == hookwire.AgentCodex {
			convID = p.SessionID
		}
		idleTargets = append(idleTargets, WakeTarget{
			WorktreeRoot:   p.WorktreeRoot,
			ActorID:        strings.TrimSpace(p.ActorID),
			AgentKind:      p.AgentKind,
			ConversationID: convID,
			SessionID:      p.SessionID,
			IsBusy:         false,
		})
	}
	return idleTargets, delivered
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
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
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
