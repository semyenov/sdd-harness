package harness

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

type sessionActivitySnapshot struct {
	sessionID    string
	actorID      string
	phase        contracts.SDDPhase
	worktreeRoot string
	leaseChanged bool
	auditSpool   *AuditSpool
}

func (e *Engine) updateSessionActivityAndPresence(sess *SessionBinding, req hookwire.Request) sessionActivitySnapshot {
	const preToolRenewThrottle = 15 * time.Second

	e.mu.Lock()
	now := time.Now().UTC()
	incomingHookSession := strings.TrimSpace(req.SessionID)
	isOwnerEvent := req.Event == hookwire.EventSessionStart || req.Event == hookwire.EventBeforeTurn
	ownerAgent, ownerSess, hasActiveOwner := hasActiveLocalOwnerLocked(sess, now)
	matchesOwner := (ownerAgent == "" || (req.Agent != "" && strings.EqualFold(ownerAgent, string(req.Agent)))) &&
		(ownerSess == "" || (incomingHookSession != "" && ownerSess == incomingHookSession))
	leaseChanged := false
	prevActiveAt := sess.LastActiveAt
	if isOwnerEvent && (!hasActiveOwner || matchesOwner) {
		if req.Agent != "" {
			sess.LastAgentKind = req.Agent
		}
		if incomingHookSession != "" {
			sess.LastHookSessionID = incomingHookSession
		}
		sess.LeaseReleased = false
		advanceLastActiveAtLocked(sess, now)
		leaseChanged = true
	} else if matchesOwner {
		advanceLastActiveAtLocked(sess, now)
	}
	switch req.Event {
	case hookwire.EventBeforeTurn:
		if !hasActiveOwner || matchesOwner {
			sess.IsBusy = true
			sess.LeaseReleased = false
			leaseChanged = true
		}
	case hookwire.EventPreTool:
		if hasActiveOwner && matchesOwner && !sess.LeaseReleased {
			if !sess.IsBusy || prevActiveAt.IsZero() || now.Sub(prevActiveAt) >= preToolRenewThrottle {
				leaseChanged = true
			}
			sess.IsBusy = true
		}
	case hookwire.EventStop:
		if matchesOwner {
			sess.IsBusy = false
			leaseChanged = true
		}
	}
	if e.updatePeerPresenceLocked(sess, req, incomingHookSession, now, preToolRenewThrottle) {
		leaseChanged = true
	}
	snap := sessionActivitySnapshot{
		sessionID:    sess.SessionID,
		actorID:      sess.ActorID,
		phase:        sess.Phase,
		worktreeRoot: sess.WorktreeRoot,
		leaseChanged: leaseChanged,
		auditSpool:   e.cb.AuditSpool,
	}
	e.mu.Unlock()
	return snap
}

func (e *Engine) updatePeerPresenceLocked(sess *SessionBinding, req hookwire.Request, incomingHookSession string, now time.Time, renewThrottle time.Duration) bool {
	cleanPeerSID := contracts.SanitizeAgentSession(incomingHookSession)
	if cleanPeerSID == "" {
		return false
	}
	isPresenceSession := sess.IsFallback || (sess.Phase == contracts.PhaseSpec && strings.TrimSpace(sess.SpecSlug) == "")
	if !isPresenceSession {
		if _, had := e.peerPresence[cleanPeerSID]; had {
			delete(e.peerPresence, cleanPeerSID)
			return true
		}
		return false
	}
	if req.Agent == "" || !isActiveWorktreeDir(sess.WorktreeRoot) {
		return false
	}
	branch := worktreeBranchForSession(sess)
	if branch == "" {
		return false
	}
	repo := strings.TrimSpace(sess.RepoName)
	if repo == "" {
		repo = filepath.Base(sess.WorktreeRoot)
	}
	actor := strings.TrimSpace(sess.ActorID)
	if isPlaceholderActorID(actor) && e.defaultActorID != "" {
		actor = e.defaultActorID
	}
	prev, hadPrev := e.peerPresence[cleanPeerSID]
	isBusy := prev.IsBusy
	switch req.Event {
	case hookwire.EventBeforeTurn, hookwire.EventPreTool:
		isBusy = true
	case hookwire.EventStop, hookwire.EventSessionStart:
		isBusy = false
	}
	if !hadPrev && len(e.peerPresence) >= 128 {
		var oldestSID string
		var oldestAt time.Time
		for sid, item := range e.peerPresence {
			if oldestSID == "" || item.LastActiveAt.Before(oldestAt) {
				oldestSID = sid
				oldestAt = item.LastActiveAt
			}
		}
		if oldestSID != "" {
			delete(e.peerPresence, oldestSID)
			delete(e.peerPendingNotices, oldestSID)
		}
	}
	e.peerPresence[cleanPeerSID] = PeerPresence{
		SessionID:    cleanPeerSID,
		AgentKind:    req.Agent,
		WorktreeRoot: sess.WorktreeRoot,
		RepoName:     repo,
		Branch:       branch,
		ActorID:      actor,
		LastActiveAt: now,
		IsBusy:       isBusy,
	}
	return !hadPrev || prev.IsBusy != isBusy || prev.WorktreeRoot != sess.WorktreeRoot || prev.Branch != branch || now.Sub(prev.LastActiveAt) >= renewThrottle
}
