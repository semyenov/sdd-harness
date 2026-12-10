package harness

import (
	"fmt"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

const maxPendingPageDecisions = 16

// PageDecision представляет непрочитанный вердикт человека по ActionPage,
// ожидающий однократной доставки в ближайший вызов хука агентской сессии.
type PageDecision struct {
	PageID      string    `json:"page_id"`
	Decision    string    `json:"decision,omitempty"`
	ActorID     string    `json:"actor_id,omitempty"`
	SelectedIDs []string  `json:"selected_ids,omitempty"`
	Summary     string    `json:"summary,omitempty"`
	RecordedAt  time.Time `json:"recorded_at"`
	Delivered   bool      `json:"delivered"`
}

func sanitizePageDecision(in PageDecision) PageDecision {
	out := PageDecision{
		PageID:     sanitizeNoticeToken(in.PageID, 64),
		Decision:   sanitizeNoticeToken(in.Decision, 64),
		ActorID:    sanitizeNoticeToken(in.ActorID, 64),
		Summary:    sanitizeNoticeToken(in.Summary, 240),
		RecordedAt: in.RecordedAt,
		Delivered:  false,
	}
	if out.RecordedAt.IsZero() {
		out.RecordedAt = time.Now().UTC()
	}
	for _, raw := range in.SelectedIDs {
		if clean := sanitizeNoticeToken(raw, 64); clean != "" {
			out.SelectedIDs = append(out.SelectedIDs, clean)
		}
	}
	return out
}

func pageDecisionFromEvent(ev contracts.Event) PageDecision {
	pageID, _ := ev.Payload["page_id"].(string)
	if strings.TrimSpace(pageID) == "" {
		pageID = ev.EntityID
	}
	actorID, _ := ev.Payload["actor_id"].(string)
	decision, _ := ev.Payload["decision"].(string)
	if strings.TrimSpace(decision) == "" {
		decision, _ = ev.Payload["action"].(string)
	}
	return sanitizePageDecision(PageDecision{
		PageID:      pageID,
		Decision:    decision,
		ActorID:     actorID,
		SelectedIDs: extractEventStringSlice(ev, "selected_ids"),
		Summary:     ev.Summary,
		RecordedAt:  ev.CreatedAt,
	})
}

func appendPendingPageDecisionLocked(s *SessionBinding, dec PageDecision) {
	if s == nil || dec.PageID == "" {
		return
	}
	for i := range s.PendingPageDecisions {
		if !s.PendingPageDecisions[i].Delivered && s.PendingPageDecisions[i].PageID == dec.PageID {
			s.PendingPageDecisions[i] = dec
			return
		}
	}
	s.PendingPageDecisions = append(s.PendingPageDecisions, dec)
	if len(s.PendingPageDecisions) > maxPendingPageDecisions {
		s.PendingPageDecisions = s.PendingPageDecisions[len(s.PendingPageDecisions)-maxPendingPageDecisions:]
	}
}

// RecordPageDecision сохраняет непрочитанный вердикт человека по ActionPage в состоянии
// подходящих активных сессий для доставки при следующем вызове хука.
// Параметр target может быть путем worktree, session_id/conversation_id или пустой строкой (broadcast).
func (e *Engine) RecordPageDecision(target string, decision PageDecision) bool {
	if e == nil {
		return false
	}
	clean := sanitizePageDecision(decision)
	if clean.PageID == "" {
		return false
	}
	want := strings.TrimSpace(target)
	wantDir := ""
	if want != "" {
		wantDir = canonicalDir(want)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	recorded := false
	if want == "" {
		for _, s := range e.sessions {
			if s == nil {
				continue
			}
			appendPendingPageDecisionLocked(s, clean)
			recorded = true
		}
		return recorded
	}

	if s, ok := e.sessions[wantDir]; ok && s != nil {
		appendPendingPageDecisionLocked(s, clean)
		return true
	}

	for _, s := range e.sessions {
		if s == nil {
			continue
		}
		if sessionMatchesTarget(s, want) {
			appendPendingPageDecisionLocked(s, clean)
			recorded = true
		}
	}
	return recorded
}

// RecordPageDecisionForSession сохраняет непрочитанный вердикт ActionPage по правилам маршрутизации
// (точное совпадение targetSessionID -> taskID -> actorIDs).
func (e *Engine) RecordPageDecisionForSession(decision PageDecision, taskID, targetSessionID string, targetActors ...string) bool {
	if e == nil {
		return false
	}
	clean := sanitizePageDecision(decision)
	if clean.PageID == "" {
		return false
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
		appendPendingPageDecisionLocked(s, clean)
	}
	return len(deliver) > 0
}

// RecordPageDecision регистрирует непрочитанный вердикт ActionPage в движке демона.
func (d *Daemon) RecordPageDecision(target string, decision PageDecision) bool {
	if d == nil || d.engine == nil {
		return false
	}
	return d.engine.RecordPageDecision(target, decision)
}

func (e *Engine) drainPageDecisionContext(sess *SessionBinding) string {
	if e == nil || sess == nil {
		return ""
	}
	e.mu.Lock()
	if len(sess.PendingPageDecisions) == 0 {
		e.mu.Unlock()
		return ""
	}
	var unread []PageDecision
	for i := range sess.PendingPageDecisions {
		if !sess.PendingPageDecisions[i].Delivered {
			sess.PendingPageDecisions[i].Delivered = true
			unread = append(unread, sess.PendingPageDecisions[i])
		}
	}
	sess.PendingPageDecisions = nil
	e.mu.Unlock()

	if len(unread) == 0 {
		return ""
	}
	lines := make([]string, 0, len(unread))
	for _, dec := range unread {
		var parts []string
		parts = append(parts, fmt.Sprintf("ActionPage %s verdict received", dec.PageID))
		if dec.Decision != "" {
			parts = append(parts, "decision="+dec.Decision)
		}
		if dec.ActorID != "" {
			parts = append(parts, "by="+dec.ActorID)
		}
		if len(dec.SelectedIDs) > 0 {
			parts = append(parts, "selected=["+strings.Join(dec.SelectedIDs, ",")+"]")
		}
		if dec.Summary != "" {
			parts = append(parts, "summary="+dec.Summary)
		}
		parts = append(parts, fmt.Sprintf("next: ctx agent page get --id %s", dec.PageID))
		lines = append(lines, "[ActionPage Decision] "+strings.Join(parts, " "))
	}
	return strings.Join(lines, "\n")
}

func appendInjectContext(existing, addition string) string {
	existing = strings.TrimSpace(existing)
	addition = strings.TrimSpace(addition)
	if addition == "" {
		return existing
	}
	if existing == "" {
		return addition
	}
	return existing + "\n" + addition
}
