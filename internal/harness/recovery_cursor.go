package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/tmaxmax/go-sse"
)

const RecoveryV1Version = "recovery.v1"

// CursorCheckpoint -- надежный курсор SSE и состояние восстановления, сохраняемые на томе состояния демона.
type CursorCheckpoint struct {
	ControlPlaneURL   string            `json:"control_plane_url"`
	Epoch             string            `json:"epoch"`
	Cursor            int64             `json:"cursor"`
	RecoveryPending   bool              `json:"recovery_pending"`
	PendingSnapshotID string            `json:"pending_snapshot_id,omitempty"`
	PendingLeaseToken string            `json:"pending_lease_token,omitempty"`
	PendingWork       map[string]string `json:"pending_work,omitempty"` // worktreeRoot -> ожидающая сводка
}

// InstalledSnapshot представляет полное локально установленное состояние recovery.v1.
type InstalledSnapshot struct {
	Version     string                    `json:"version"`
	SnapshotID  string                    `json:"snapshot_id"`
	Epoch       string                    `json:"epoch"`
	Cursor      int64                     `json:"cursor"`
	Items       map[string]map[string]any `json:"items"` // "kind::uri" -> авторитетное значение
	InstalledAt time.Time                 `json:"installed_at"`
}

// RecoveryError отражает явные ошибки протокола (426, 409 replay_gap, stream_reset, recovery_expired).
type RecoveryError struct {
	StatusCode int
	Code       string
	Epoch      string
	Boundary   string
}

func (e *RecoveryError) Error() string {
	return fmt.Sprintf("recovery.v1 HTTP %d (%s epoch=%s boundary=%s)", e.StatusCode, e.Code, e.Epoch, e.Boundary)
}

func (d *Daemon) cursorPath() string {
	return filepath.Join(d.cfg.StateDir, "sse_cursor.json")
}

func (d *Daemon) snapshotStatePath() string {
	return filepath.Join(d.cfg.StateDir, "recovery_snapshot.json")
}

// LoadCursorCheckpoint загружает надежную контрольную точку курсора, привязанную к control-plane.
func (d *Daemon) LoadCursorCheckpoint() (CursorCheckpoint, error) {
	raw, err := os.ReadFile(d.cursorPath())
	if err != nil {
		if os.IsNotExist(err) {
			return CursorCheckpoint{
				ControlPlaneURL: strings.TrimRight(d.cfg.ControlPlaneURL, "/"),
				PendingWork:     make(map[string]string),
			}, nil
		}
		return CursorCheckpoint{}, err
	}
	var cp CursorCheckpoint
	if err := json.Unmarshal(raw, &cp); err != nil {
		return CursorCheckpoint{}, fmt.Errorf("corrupt cursor checkpoint: %w", err)
	}
	if cp.PendingWork == nil {
		cp.PendingWork = make(map[string]string)
	}
	return cp, nil
}

// SaveCursorCheckpoint атомарно записывает и вызывает fsync для контрольной точки курсора с правами 0600.
func (d *Daemon) SaveCursorCheckpoint(cp CursorCheckpoint) error {
	if err := os.MkdirAll(d.cfg.StateDir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(d.cursorPath(), append(raw, '\n'), 0o600)
}

// LoadInstalledSnapshot возвращает последнее атомарно установленное состояние снимка recovery.v1.
func (d *Daemon) LoadInstalledSnapshot() (*InstalledSnapshot, error) {
	raw, err := os.ReadFile(d.snapshotStatePath())
	if err != nil {
		return nil, err
	}
	var snap InstalledSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, err
	}
	return &snap, nil
}

// ApplyEventEffectsDurably применяет идемпотентные эффекты контекста и дрейфа ДО продвижения курсора.
// Если любая обязательная материализация завершается ошибкой, возвращается ошибка, чтобы вызывающий код НЕ продвигал курсор.
func (d *Daemon) ApplyEventEffectsDurably(ctx context.Context, ev contracts.Event) error {
	if d.beforeEffectFail != nil {
		if err := d.beforeEffectFail(ev); err != nil {
			return err
		}
	}
	switch ev.Kind {
	case contracts.EventActionPageResponded:
		createdBy, _ := ev.Payload["created_by"].(string)
		createdBy = strings.TrimSpace(createdBy)
		createdBySession, _ := ev.Payload["created_by_session"].(string)
		createdBySession = strings.TrimSpace(createdBySession)
		recipient, _ := ev.Payload["recipient_actor_id"].(string)
		recipient = strings.TrimSpace(recipient)
		if createdBy == "" && recipient == "" {
			d.engine.BroadcastNotice(ev.Seq, formatActionPageNotice(ev))
			d.dispatchWake(nil, "", "", ev)
			return nil
		}
		responder, _ := ev.Payload["actor_id"].(string)
		responder = strings.TrimSpace(responder)
		taskID, _ := ev.Payload["task_id"].(string)
		taskID = strings.TrimSpace(taskID)
		notice := formatActionPageNotice(ev)
		// Всегда уведомляем создателя страницы (при наличии created_by_session -- строго его сессию, fallback по task_id).
		if createdBy != "" {
			d.engine.BroadcastNoticeForSession(ev.Seq, notice, taskID, createdBySession, createdBy)
			d.dispatchWake([]string{createdBy}, "", createdBySession, ev)
		}
		// Адресата уведомляем только если ответил кто-то другой (например admin) и он еще не уведомлен.
		if recipient != "" && recipient != responder && recipient != createdBy {
			d.engine.BroadcastNoticeForSession(ev.Seq, notice, taskID, "", recipient)
			d.dispatchWake([]string{recipient}, "", "", ev)
		}
		return nil
	case contracts.EventProposalApproved:
		proposalID, _ := ev.Payload["proposal_id"].(string)
		proposalID = strings.TrimSpace(proposalID)
		if proposalID == "" {
			proposalID = strings.TrimSpace(ev.EntityID)
		}
		taskID, _ := ev.Payload["task_id"].(string)
		taskID = strings.TrimSpace(taskID)
		ticketKey, _ := ev.Payload["ticket_key"].(string)
		ticketKey = strings.TrimSpace(ticketKey)
		authorActor, _ := ev.Payload["author_actor_id"].(string)
		authorActor = strings.TrimSpace(authorActor)
		subAddrs := extractEventStringSlice(ev, "subscriber_addresses")
		var targetWorktrees []string
		var targetActors []string
		if authorActor != "" {
			targetActors = append(targetActors, authorActor)
		}
		for _, rawAddr := range subAddrs {
			if parsed, err := contracts.ParseMailAddress(rawAddr); err == nil {
				switch parsed.Kind {
				case contracts.MailRecipientAgent:
					targetWorktrees = append(targetWorktrees, parsed.Target)
				case contracts.MailRecipientHuman:
					targetActors = append(targetActors, parsed.Local)
				}
			}
		}
		notice := fmt.Sprintf("[proposal.approved] Предложение %s утверждено", proposalID)
		if taskID != "" {
			label := ticketKey
			if label == "" {
				label = taskID
			}
			notice = fmt.Sprintf("[proposal.approved] Предложение %s утверждено -> задача %s (/tasks/%s)", proposalID, label, taskID)
		}
		idleTargets, _ := d.engine.DeliverTaskContextNotice(notice, taskID, nil, targetWorktrees, targetActors)
		if len(idleTargets) > 0 {
			d.mu.Lock()
			wr := d.wakeRouter
			d.mu.Unlock()
			if wr != nil {
				wr.Dispatch(idleTargets, buildWakeSignal(ev))
			}
		}
		return nil
	case contracts.EventTaskMessagePosted:
		kind, _ := ev.Payload["kind"].(string)
		kind = strings.TrimSpace(kind)
		authorKind, _ := ev.Payload["author_kind"].(string)
		isHumanAuthor := strings.EqualFold(strings.TrimSpace(authorKind), contracts.ExecutorHuman)
		recipientSession, _ := ev.Payload["recipient_session_id"].(string)
		recipientSession = strings.TrimSpace(recipientSession)
		recipientWorktree, _ := ev.Payload["recipient_worktree_key"].(string)
		recipientWorktree = strings.TrimSpace(recipientWorktree)
		authorSession, _ := ev.Payload["author_session"].(string)
		authorSession = strings.TrimSpace(authorSession)
		isPeerAddressed := recipientSession != "" || recipientWorktree != ""

		if isHumanAuthor {
			// status_note не пробуждает агентов.
			if kind == "status_note" {
				return nil
			}
			notice := formatTaskMessageNotice(ev)
			var idleTargets []WakeTarget
			if isPeerAddressed {
				recipientActor, _ := ev.Payload["recipient_actor_id"].(string)
				recipientActor = strings.TrimSpace(recipientActor)
				idleTargets, _ = d.engine.DeliverPeerConsultNotice(notice, recipientActor, recipientSession, recipientWorktree, "")
			} else {
				taskID, _ := ev.Payload["task_id"].(string)
				taskID = strings.TrimSpace(taskID)
				targetSessions := extractEventStringSlice(ev, "subscriber_sessions")
				targetWorktrees := extractEventStringSlice(ev, "subscriber_worktrees")
				for _, rawAddr := range extractEventStringSlice(ev, "subscriber_addresses") {
					if parsed, err := contracts.ParseMailAddress(rawAddr); err == nil && parsed.Kind == contracts.MailRecipientAgent {
						targetWorktrees = append(targetWorktrees, parsed.Target)
					}
				}
				idleTargets, _ = d.engine.DeliverTaskContextNotice(notice, taskID, targetSessions, targetWorktrees, nil)
			}
			if len(idleTargets) > 0 {
				d.mu.Lock()
				wr := d.wakeRouter
				d.mu.Unlock()
				if wr != nil {
					wr.Dispatch(idleTargets, buildWakeSignal(ev))
				}
			}
			return nil
		}

		// Обычная реплика reply агента (без recipient_session_id/worktree_key) и status_note не пробуждают агентов.
		if kind != "question" && kind != "handoff" && kind != "consult" && kind != "draft_answer" && !(kind == "reply" && isPeerAddressed) {
			return nil
		}
		if isPeerAddressed {
			if recipientSession != "" && authorSession != "" && recipientSession == authorSession {
				return nil
			}
			recipientActor, _ := ev.Payload["recipient_actor_id"].(string)
			recipientActor = strings.TrimSpace(recipientActor)
			notice := formatPeerConsultNotice(ev)
			if isHumanAuthor {
				notice = formatTaskMessageNotice(ev)
			}
			idleTargets, _ := d.engine.DeliverPeerConsultNotice(notice, recipientActor, recipientSession, recipientWorktree, authorSession)
			if len(idleTargets) > 0 {
				d.mu.Lock()
				wr := d.wakeRouter
				d.mu.Unlock()
				if wr != nil {
					wr.Dispatch(idleTargets, buildWakeSignal(ev))
				}
			}
			return nil
		}
		author, _ := ev.Payload["author_actor_id"].(string)
		author = strings.TrimSpace(author)
		recipient, _ := ev.Payload["recipient_actor_id"].(string)
		recipient = strings.TrimSpace(recipient)
		excludeActor := author
		if isHumanAuthor {
			excludeActor = ""
		}
		if recipient == "" {
			audience, _ := ev.Payload["audience"].(string)
			if strings.TrimSpace(audience) == "restricted" {
				visible := extractEventStringSlice(ev, "visible_actors")
				targets := make([]string, 0, len(visible))
				for _, id := range visible {
					if id != "" && (isHumanAuthor || id != author) {
						targets = append(targets, id)
					}
				}
				if len(targets) > 0 {
					d.engine.BroadcastNoticeForActors(ev.Seq, formatTaskMessageNotice(ev), targets...)
					d.dispatchWake(targets, excludeActor, "", ev)
				}
				return nil
			}
			d.engine.BroadcastNoticeExcludingActors(ev.Seq, formatTaskMessageNotice(ev), excludeActor)
			d.dispatchWake(nil, excludeActor, "", ev)
			return nil
		}
		if recipient == author && !isHumanAuthor {
			return nil
		}
		d.engine.BroadcastNoticeForActors(ev.Seq, formatTaskMessageNotice(ev), recipient)
		d.dispatchWake([]string{recipient}, excludeActor, "", ev)
		return nil
	case contracts.EventWorkflowDecisionRecorded:
		d.engine.BroadcastNotice(ev.Seq, formatWorkflowDecisionNotice(ev))
		d.dispatchWake(nil, "", "", ev)
		return nil
	case contracts.EventTaskHandoffUpdated:
		status, _ := ev.Payload["status"].(string)
		status = strings.TrimSpace(status)
		actingActor, _ := ev.Payload["acting_actor_id"].(string)
		actingActor = strings.TrimSpace(actingActor)
		fromActor, _ := ev.Payload["from_actor_id"].(string)
		fromActor = strings.TrimSpace(fromActor)
		toActor, _ := ev.Payload["to_actor_id"].(string)
		toActor = strings.TrimSpace(toActor)
		fromSession, _ := ev.Payload["from_session_id"].(string)
		fromSession = strings.TrimSpace(fromSession)
		taskID, _ := ev.Payload["task_id"].(string)
		taskID = strings.TrimSpace(taskID)
		notice := formatTaskHandoffNotice(ev)
		switch status {
		case "open":
			if toActor != "" && toActor != fromActor && toActor != actingActor {
				d.engine.BroadcastNoticeForActors(ev.Seq, notice, toActor)
				d.dispatchWake([]string{toActor}, actingActor, "", ev)
			}
		case "accepted", "completed", "declined":
			if fromActor != "" && actingActor != fromActor {
				d.engine.BroadcastNoticeForSession(ev.Seq, notice, taskID, fromSession, fromActor)
				d.dispatchWake([]string{fromActor}, actingActor, fromSession, ev)
			}
			if (status == "completed" || status == "declined") && toActor != "" && actingActor != toActor && toActor != fromActor {
				d.engine.BroadcastNoticeForActors(ev.Seq, notice, toActor)
				d.dispatchWake([]string{toActor}, actingActor, "", ev)
			}
		}
		return nil
	case contracts.EventAgentLeaseUpdated:
		action, _ := ev.Payload["action"].(string)
		wk, _ := ev.Payload["worktree_key"].(string)
		if strings.TrimSpace(wk) == "" {
			wk = ev.EntityID
		}
		actorID, _ := ev.Payload["actor_id"].(string)
		agentKind, _ := ev.Payload["agent_kind"].(string)
		sessionID, _ := ev.Payload["session_id"].(string)
		d.engine.HandleRemoteLeaseEvent(action, wk, actorID, agentKind, sessionID)
		d.notifyLeaseDirty()
		return nil
	case contracts.EventSpecUpdated, contracts.EventContextUpdated:
	default:
		return nil
	}
	for _, sess := range d.engine.SessionsSnapshot() {
		if !isActiveWorktreeDir(sess.WorktreeRoot) {
			d.engine.EvictSession(sess.WorktreeRoot)
			continue
		}
		drifted := false
		if ev.Kind == contracts.EventSpecUpdated && sess.SpecSlug != "" {
			if slug, ok := ev.Payload["slug"].(string); ok && slug == sess.SpecSlug {
				if curSHA, ok := ev.Payload["current_sha256"].(string); ok && curSHA != "" && curSHA != sess.SpecSHA256 {
					drifted = true
				}
			}
		}
		materials, fetchErr := d.fetchContextPack(ctx, sess)
		if fetchErr != nil && d.logger != nil {
			d.logger.Warn("context pack sync failed; preserving existing materials", "worktree", sess.WorktreeRoot, "err", fetchErr)
		}
		specBody := ""
		if raw, err := os.ReadFile(StateFilePath(sess.WorktreeRoot, "spec.md")); err == nil {
			specBody = string(raw)
		}
		if _, err := MaterializeContext(BriefInput{
			WorktreeRoot:      sess.WorktreeRoot,
			SessionID:         sess.SessionID,
			Phase:             sess.Phase,
			SpecSlug:          sess.SpecSlug,
			SpecTitle:         sess.SpecTitle,
			SpecSHA256:        sess.SpecSHA256,
			SpecBody:          specBody,
			SpecDrifted:       drifted || sess.SpecDrifted,
			LatestSeq:         ev.Seq,
			DeltaSummary:      ev.Summary,
			TaskKey:           sess.TaskKey,
			TaskTitle:         sess.TaskTitle,
			TaskRepoName:      sess.TaskRepoName,
			TaskRepoRole:      sess.TaskRepoRole,
			TaskDocPath:       sess.TaskDocPath,
			TaskURI:           sess.TaskURI,
			Materials:         materials,
			PreserveMaterials: len(materials) == 0,
		}); err != nil {
			return fmt.Errorf("materialize context for %s: %w", sess.WorktreeRoot, err)
		}
		d.engine.MarkContextDelta(sess.WorktreeRoot, ev.Seq, ev.Summary, drifted)
	}
	return nil
}

func (d *Daemon) dispatchWake(actorIDs []string, excludeActorID, targetSessionID string, ev contracts.Event) {
	d.mu.Lock()
	wr := d.wakeRouter
	d.mu.Unlock()
	if wr == nil || d.engine == nil {
		return
	}
	taskID, _ := ev.Payload["task_id"].(string)
	targets := d.engine.FindWakeTargets(actorIDs, excludeActorID, taskID, targetSessionID)
	if len(targets) == 0 {
		return
	}
	wr.Dispatch(targets, buildWakeSignal(ev))
}

// SetWakeRouter позволяет подменить WakeRouter в тестах.
func (d *Daemon) SetWakeRouter(r *WakeRouter) {
	d.mu.Lock()
	d.wakeRouter = r
	d.mu.Unlock()
}

func isActiveWorktreeDir(root string) bool {
	root = strings.TrimSpace(root)
	if root == "" {
		return false
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return false
	}
	// Для связанных каталогов под .worktrees/ требуем живой .git,
	// чтобы удаленный worktree с остаточным .ctx/ не считался активным и не воскрешался.
	if filepath.Base(filepath.Dir(root)) == ".worktrees" {
		_, err := os.Stat(filepath.Join(root, ".git"))
		return err == nil
	}
	return true
}

func sanitizeNoticeToken(s string, maxRunes int) string {
	s = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(strings.TrimSpace(s))
	if maxRunes > 0 {
		runes := []rune(s)
		if len(runes) > maxRunes {
			s = string(runes[:maxRunes])
		}
	}
	return s
}

func formatActionPageNotice(ev contracts.Event) string {
	pageID := sanitizeNoticeToken(ev.EntityID, 64)
	if v, ok := ev.Payload["page_id"].(string); ok && strings.TrimSpace(v) != "" {
		pageID = sanitizeNoticeToken(v, 64)
	}
	actor := ""
	if v, ok := ev.Payload["actor_id"].(string); ok {
		actor = sanitizeNoticeToken(v, 64)
	}
	var selected []string
	appendSel := func(raw string) {
		clean := sanitizeNoticeToken(raw, 64)
		if clean != "" && len(selected) < 10 {
			selected = append(selected, clean)
		}
	}
	switch raw := ev.Payload["selected_ids"].(type) {
	case []string:
		for _, item := range raw {
			appendSel(item)
		}
	case []any:
		for _, item := range raw {
			if s, ok := item.(string); ok {
				appendSel(s)
			}
		}
	}
	if pageID == "" {
		return "Action page answered."
	}
	parts := []string{"Action page " + pageID + " answered"}
	if actor != "" {
		parts = append(parts, "by "+actor)
	}
	if len(selected) > 0 {
		parts = append(parts, "selected=["+strings.Join(selected, ",")+"]")
	}
	if gate, ok := ev.Payload["gate_level"].(string); ok && strings.TrimSpace(gate) != "" {
		parts = append(parts, "gate="+sanitizeSafeIdentifier(gate, 8))
	}
	switch cnt := ev.Payload["annotations_count"].(type) {
	case float64:
		if int(cnt) > 0 {
			parts = append(parts, fmt.Sprintf("annotations=%d", int(cnt)))
		}
	case int:
		if cnt > 0 {
			parts = append(parts, fmt.Sprintf("annotations=%d", cnt))
		}
	}
	return strings.Join(parts, " ") + " (run `ctx agent page get --id " + pageID + "`)"
}

func extractEventStringSlice(ev contracts.Event, key string) []string {
	if ev.Payload == nil {
		return nil
	}
	var out []string
	seen := make(map[string]struct{})
	add := func(raw string) {
		id := strings.TrimSpace(raw)
		if id == "" {
			return
		}
		if _, dup := seen[id]; !dup {
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	switch raw := ev.Payload[key].(type) {
	case []string:
		for _, item := range raw {
			add(item)
		}
	case []any:
		for _, item := range raw {
			if s, ok := item.(string); ok {
				add(s)
			}
		}
	}
	return out
}

func sanitizeSafeIdentifier(s string, maxRunes int) string {
	s = sanitizeNoticeToken(s, maxRunes)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '/' || r == '-' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func formatTaskMessageNotice(ev contracts.Event) string {
	taskID := ""
	if v, ok := ev.Payload["task_id"].(string); ok {
		taskID = sanitizeSafeIdentifier(v, 64)
	}
	kind := "message"
	if v, ok := ev.Payload["kind"].(string); ok && strings.TrimSpace(v) != "" {
		kind = sanitizeSafeIdentifier(v, 32)
	}
	author := ""
	if v, ok := ev.Payload["from_address"].(string); ok {
		author = contracts.NormalizeMailAddress(v)
	}
	if author == "" {
		if v, ok := ev.Payload["author_actor_id"].(string); ok {
			author = sanitizeSafeIdentifier(v, 64)
		}
	}
	toAddr := ""
	if v, ok := ev.Payload["to_address"].(string); ok {
		toAddr = contracts.NormalizeMailAddress(v)
	}
	reqRef := ""
	if v, ok := ev.Payload["requirement_ref"].(string); ok {
		reqRef = sanitizeSafeIdentifier(v, 32)
	}
	verRef := ""
	if v, ok := ev.Payload["version_ref"].(string); ok {
		verRef = sanitizeSafeIdentifier(v, 32)
	}
	if taskID == "" {
		if kind == "consult" {
			return fmt.Sprintf("CONSULT (hop %d/2) received (run `ctx agent mail inbox`)", extractEventInt(ev, "hop_count", 1))
		}
		if kind == "draft_answer" {
			return "DRAFT ANSWER (L2 signoff) received (run `ctx agent mail inbox`)"
		}
		return "New task mail (" + kind + ") received (run `ctx agent mail inbox`)"
	}
	header := "Task mail (" + kind + ") for " + taskID
	switch kind {
	case "consult":
		header = fmt.Sprintf("CONSULT (hop %d/2) for %s", extractEventInt(ev, "hop_count", 1), taskID)
	case "draft_answer":
		header = "DRAFT ANSWER (L2 signoff) for " + taskID
	}
	parts := []string{header}
	if author != "" {
		parts = append(parts, "from "+author)
	}
	if toAddr != "" {
		parts = append(parts, "to "+toAddr)
	}
	if reqRef != "" || verRef != "" {
		ref := strings.Trim(reqRef+"/"+verRef, "/")
		parts = append(parts, "ref="+ref)
	}
	return strings.Join(parts, " ") + " (run `ctx agent mail thread --task-id " + taskID + "`)"
}

func formatPeerConsultNotice(ev contracts.Event) string {
	msgID := sanitizeSafeIdentifier(ev.EntityID, 64)
	if v, ok := ev.Payload["message_id"].(string); ok && strings.TrimSpace(v) != "" {
		msgID = sanitizeSafeIdentifier(v, 64)
	}
	taskID := ""
	if v, ok := ev.Payload["task_id"].(string); ok {
		taskID = sanitizeSafeIdentifier(v, 64)
	}
	source := ""
	if v, ok := ev.Payload["author_worktree_key"].(string); ok && strings.TrimSpace(v) != "" {
		source = sanitizeSafeIdentifier(v, 64)
	}
	if source == "" {
		if v, ok := ev.Payload["author_actor_id"].(string); ok && strings.TrimSpace(v) != "" {
			source = sanitizeSafeIdentifier(v, 64)
		}
	}
	if source == "" {
		source = "peer"
	}
	if taskID == "" {
		return fmt.Sprintf("Peer consult [msg=%s] from %s -- read via ctx agent mail inbox", msgID, source)
	}
	return fmt.Sprintf("Peer consult [msg=%s, task=%s] from %s -- read via ctx agent mail list --task-id %s", msgID, taskID, source, taskID)
}

func extractEventInt(ev contracts.Event, key string, fallback int) int {
	if ev.Payload == nil {
		return fallback
	}
	switch v := ev.Payload[key].(type) {
	case int:
		if v > 0 {
			return v
		}
	case int64:
		if v > 0 {
			return int(v)
		}
	case float64:
		if int(v) > 0 {
			return int(v)
		}
	}
	return fallback
}

func formatTaskHandoffNotice(ev contracts.Event) string {
	handoffID := sanitizeSafeIdentifier(ev.EntityID, 64)
	if v, ok := ev.Payload["handoff_id"].(string); ok && strings.TrimSpace(v) != "" {
		handoffID = sanitizeSafeIdentifier(v, 64)
	}
	taskID := ""
	if v, ok := ev.Payload["task_id"].(string); ok {
		taskID = sanitizeSafeIdentifier(v, 64)
	}
	status := "updated"
	if v, ok := ev.Payload["status"].(string); ok && strings.TrimSpace(v) != "" {
		status = sanitizeSafeIdentifier(v, 24)
	}
	fromActor := ""
	if v, ok := ev.Payload["from_actor_id"].(string); ok {
		fromActor = sanitizeSafeIdentifier(v, 64)
	}
	toActor := ""
	if v, ok := ev.Payload["to_actor_id"].(string); ok {
		toActor = sanitizeSafeIdentifier(v, 64)
	}
	parts := []string{"HANDOFF", status}
	if handoffID != "" {
		parts = append(parts, handoffID)
	}
	if fromActor != "" || toActor != "" {
		parts = append(parts, fromActor+"->"+toActor)
	}
	if taskID != "" {
		return strings.Join(parts, " ") + " (run `ctx agent handoff list --task " + taskID + "`)"
	}
	return strings.Join(parts, " ") + " (run `ctx agent handoff list`)"
}

func formatWorkflowDecisionNotice(ev contracts.Event) string {
	taskID := sanitizeNoticeToken(ev.EntityID, 64)
	if v, ok := ev.Payload["task_id"].(string); ok && strings.TrimSpace(v) != "" {
		taskID = sanitizeNoticeToken(v, 64)
	}
	action := ""
	if v, ok := ev.Payload["action"].(string); ok {
		action = sanitizeNoticeToken(v, 32)
	}
	if taskID == "" {
		return "Workflow decision recorded."
	}
	if action != "" {
		return fmt.Sprintf("Workflow decision (%s) recorded for task %s (rev=%d; run `ctx agent team-task workflow --id %s`)", action, taskID, ev.Revision, taskID)
	}
	return fmt.Sprintf("Workflow decision recorded for task %s (rev=%d; run `ctx agent team-task workflow --id %s`)", taskID, ev.Revision, taskID)
}

// ProcessSSEStreamFrame проверяет входящий кадр SSE recovery.v1 (id, epoch, монотонность курсора),
// надежно применяет идемпотентные эффекты и сохраняет контрольную точку курсора ТОЛЬКО после успеха эффектов.
func (d *Daemon) ProcessSSEStreamFrame(ctx context.Context, streamEpoch string, frame sse.Event) error {
	idStr := strings.TrimSpace(frame.LastEventID)
	if idStr == "" {
		return errors.New("SSE frame missing id")
	}
	frameSeq, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || frameSeq <= 0 {
		return fmt.Errorf("malformed SSE frame id %q", idStr)
	}

	var envelope struct {
		Version   string              `json:"version"`
		Epoch     string              `json:"epoch"`
		Cursor    string              `json:"cursor"`
		Seq       int64               `json:"seq"`
		Kind      contracts.EventKind `json:"kind"`
		EntityID  string              `json:"entity_id"`
		SpecID    string              `json:"spec_id"`
		Revision  int64               `json:"revision"`
		Summary   string              `json:"summary"`
		Payload   map[string]any      `json:"payload"`
		CreatedAt time.Time           `json:"created_at"`
	}
	if err := json.Unmarshal([]byte(frame.Data), &envelope); err != nil {
		return fmt.Errorf("malformed SSE frame data: %w", err)
	}
	if envelope.Version != RecoveryV1Version {
		return fmt.Errorf("incompatible SSE frame version %q", envelope.Version)
	}
	if envelope.Epoch != streamEpoch || envelope.Cursor != idStr {
		return fmt.Errorf("SSE frame header/data mismatch (epoch=%q vs %q, cursor=%q vs %q)", envelope.Epoch, streamEpoch, envelope.Cursor, idStr)
	}

	d.mu.Lock()
	curCP := d.cursor
	d.mu.Unlock()

	if curCP.RecoveryPending {
		return errors.New("incremental processing blocked while recovery handoff is pending")
	}
	if curCP.Epoch != "" && curCP.Epoch != streamEpoch {
		return fmt.Errorf("stream epoch mismatch (%q vs %q)", streamEpoch, curCP.Epoch)
	}
	if frameSeq <= curCP.Cursor {
		return fmt.Errorf("non-increasing or duplicate SSE cursor %d <= %d", frameSeq, curCP.Cursor)
	}

	ev := contracts.Event{
		Seq:       frameSeq,
		Kind:      envelope.Kind,
		EntityID:  envelope.EntityID,
		SpecID:    envelope.SpecID,
		Revision:  envelope.Revision,
		Summary:   envelope.Summary,
		Payload:   envelope.Payload,
		CreatedAt: envelope.CreatedAt,
	}
	if err := d.ApplyEventEffectsDurably(ctx, ev); err != nil {
		return err
	}
	if d.notifier != nil && d.shouldDesktopNotify(ev) {
		baseURL := d.cfg.ControlPlaneURL
		switch ev.Kind {
		case contracts.EventActionPageCreated:
			go d.notifier.NotifyActionPage(context.Background(), ev.EntityID, ev.Summary, baseURL)
		case contracts.EventTaskMessagePosted:
			if pid, ok := ev.Payload["action_page_id"].(string); ok && strings.TrimSpace(pid) != "" {
				go d.notifier.NotifyActionPage(context.Background(), pid, ev.Summary, baseURL)
			}
		}
	}

	if d.beforeCheckpointFail != nil {
		if err := d.beforeCheckpointFail(ev); err != nil {
			return err
		}
	}

	nextCP := curCP
	nextCP.ControlPlaneURL = strings.TrimRight(d.cfg.ControlPlaneURL, "/")
	nextCP.Epoch = streamEpoch
	nextCP.Cursor = frameSeq
	if err := d.SaveCursorCheckpoint(nextCP); err != nil {
		return fmt.Errorf("checkpoint cursor %d: %w", frameSeq, err)
	}
	d.mu.Lock()
	d.cursor = nextCP
	d.lastSeq = frameSeq
	d.mu.Unlock()
	return nil
}

func (d *Daemon) shouldDesktopNotify(ev contracts.Event) bool {
	recipient, _ := ev.Payload["recipient_actor_id"].(string)
	recipient = strings.TrimSpace(recipient)
	if recipient == "" {
		return true
	}
	cur := strings.TrimSpace(d.currentActorID())
	if isPlaceholderActorID(cur) {
		return true
	}
	return recipient == cur
}

// RunRecoverySnapshot выполняет полное получение снимка recovery.v1, строгую проверку пагинации,
// атомарную установку полного замещающего состояния и контрольной точки recovery-pending, а также
// передачу воспроизведения с арендой (leased replay handoff). При истечении аренды или сбое проверки предыдущее состояние и курсор остаются неизменными.
func (d *Daemon) RunRecoverySnapshot(ctx context.Context) error {
	base := strings.TrimRight(d.cfg.ControlPlaneURL, "/")
	if base == "" {
		return errors.New("control-plane URL not configured")
	}

	// 1. Создать снимок и ограниченную аренду (lease).
	snapReqBody := []byte(`{"scope":"all"}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/recovery/snapshots", bytes.NewReader(snapReqBody))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Recovery-Version", RecoveryV1Version)
	if d.cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+d.cfg.Token)
	}
	resp, err := d.http.Do(req)
	if err != nil {
		return err
	}
	rawSnap, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	resp.Body.Close()
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusCreated {
		return parseRecoveryHTTPError(resp.StatusCode, rawSnap)
	}
	if resp.Header.Get("Recovery-Version") != RecoveryV1Version {
		return errors.New("snapshot response missing Recovery-Version recovery.v1")
	}

	var meta struct {
		Version      string `json:"version"`
		SnapshotID   string `json:"snapshot_id"`
		LeaseToken   string `json:"lease_token"`
		Epoch        string `json:"epoch"`
		Cursor       string `json:"cursor"`
		Boundary     string `json:"boundary"`
		ExpiresAt    string `json:"expires_at"`
		MaxExpiresAt string `json:"max_expires_at"`
		PageToken    string `json:"page_token"`
	}
	if err := json.Unmarshal(rawSnap, &meta); err != nil || meta.Version != RecoveryV1Version || meta.SnapshotID == "" || meta.LeaseToken == "" || meta.Epoch == "" || meta.PageToken == "" {
		return errors.New("malformed recovery.v1 snapshot metadata")
	}
	snapCursor, err := strconv.ParseInt(meta.Cursor, 10, 64)
	if err != nil || snapCursor < 0 {
		return errors.New("invalid recovery.v1 snapshot cursor")
	}

	// 2. Буферизовать и строго проверить каждую страницу до изменения установленного состояния.
	staged := make(map[string]map[string]any)
	seenKeys := make(map[string]bool)
	seenTokens := make(map[string]bool)
	curToken := meta.PageToken

	for {
		if seenTokens[curToken] {
			return errors.New("recovery.v1 pagination cycle detected")
		}
		seenTokens[curToken] = true

		pageReqRaw, _ := json.Marshal(map[string]any{
			"snapshot_id": meta.SnapshotID,
			"lease_token": meta.LeaseToken,
			"page_token":  curToken,
		})
		pReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/recovery/pages", bytes.NewReader(pageReqRaw))
		if err != nil {
			return err
		}
		pReq.Header.Set("Content-Type", "application/json")
		pReq.Header.Set("Recovery-Version", RecoveryV1Version)
		if d.cfg.Token != "" {
			pReq.Header.Set("Authorization", "Bearer "+d.cfg.Token)
		}
		pResp, err := d.http.Do(pReq)
		if err != nil {
			return err
		}
		pRaw, err := io.ReadAll(io.LimitReader(pResp.Body, 8<<20))
		pResp.Body.Close()
		if err != nil {
			return err
		}
		if pResp.StatusCode != http.StatusOK {
			return parseRecoveryHTTPError(pResp.StatusCode, pRaw)
		}
		if pResp.Header.Get("Recovery-Version") != RecoveryV1Version {
			return errors.New("page response missing Recovery-Version recovery.v1")
		}

		var page struct {
			Version       string  `json:"version"`
			SnapshotID    string  `json:"snapshot_id"`
			Epoch         string  `json:"epoch"`
			Cursor        string  `json:"cursor"`
			NextPageToken *string `json:"next_page_token"`
			Items         []struct {
				Kind  string         `json:"kind"`
				URI   string         `json:"uri"`
				State string         `json:"state"`
				Value map[string]any `json:"value"`
			} `json:"items"`
		}
		if err := json.Unmarshal(pRaw, &page); err != nil {
			return fmt.Errorf("malformed recovery page JSON: %w", err)
		}
		if page.Version != RecoveryV1Version || page.SnapshotID != meta.SnapshotID || page.Epoch != meta.Epoch || page.Cursor != meta.Cursor {
			return errors.New("recovery page metadata mismatch (mixed snapshot/epoch/cursor)")
		}
		for _, it := range page.Items {
			if (it.Kind != "context" && it.Kind != "spec") || it.URI == "" {
				return errors.New("invalid recovery item kind or uri")
			}
			key := it.Kind + "::" + it.URI
			if seenKeys[key] {
				return fmt.Errorf("duplicate recovery item key %s", key)
			}
			seenKeys[key] = true
			switch it.State {
			case "present":
				if it.Value == nil {
					return fmt.Errorf("present recovery item %s missing value", key)
				}
				staged[key] = it.Value
			case "deleted":
				// Маркер удаления (tombstone): гарантировать отсутствие в полном замещающем состоянии.
				delete(staged, key)
			default:
				return fmt.Errorf("invalid recovery item state %q", it.State)
			}
		}

		if page.NextPageToken == nil {
			break
		}
		if *page.NextPageToken == "" {
			return errors.New("empty non-null next_page_token")
		}
		curToken = *page.NextPageToken
	}

	// 3. Хук падения до атомарной установки (тесты проверяют отсутствие частичного состояния и изменения курсора).
	if d.beforeSnapshotInstallFail != nil {
		if err := d.beforeSnapshotInstallFail(); err != nil {
			return err
		}
	}

	// 4. Атомарно установить полный замещающий снимок и контрольную точку recovery_pending.
	if err := os.MkdirAll(d.cfg.StateDir, 0o700); err != nil {
		return err
	}
	installed := InstalledSnapshot{
		Version:     RecoveryV1Version,
		SnapshotID:  meta.SnapshotID,
		Epoch:       meta.Epoch,
		Cursor:      snapCursor,
		Items:       staged,
		InstalledAt: time.Now().UTC(),
	}
	snapBytes, err := json.MarshalIndent(installed, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileDurable(d.snapshotStatePath(), append(snapBytes, '\n'), 0o600); err != nil {
		return fmt.Errorf("install recovery snapshot: %w", err)
	}

	pendingCP := CursorCheckpoint{
		ControlPlaneURL:   base,
		Epoch:             meta.Epoch,
		Cursor:            snapCursor,
		RecoveryPending:   true,
		PendingSnapshotID: meta.SnapshotID,
		PendingLeaseToken: meta.LeaseToken,
		PendingWork:       make(map[string]string),
	}
	if err := d.SaveCursorCheckpoint(pendingCP); err != nil {
		return fmt.Errorf("persist recovery-pending checkpoint: %w", err)
	}
	d.mu.Lock()
	d.cursor = pendingCP
	d.lastSeq = snapCursor
	d.mu.Unlock()

	if d.afterSnapshotInstallHook != nil {
		if err := d.afterSnapshotInstallHook(); err != nil {
			return err
		}
	}

	// 5. Выполнить передачу воспроизведения с арендой (leased replay handoff) через GET /api/v1/events.
	return d.CompleteRecoveryHandoff(ctx, true)
}

// CompleteRecoveryHandoff проверяет и завершает ожидающую передачу восстановления с использованием сохраненных
// snapshot_id и lease_token. Если once=true, воспроизводит накопленные события и возвращается после принятия handoff.
func (d *Daemon) CompleteRecoveryHandoff(ctx context.Context, once bool) error {
	d.mu.Lock()
	cp := d.cursor
	d.mu.Unlock()
	if !cp.RecoveryPending || cp.PendingSnapshotID == "" || cp.PendingLeaseToken == "" {
		return errors.New("no pending recovery handoff")
	}

	endpoint := strings.TrimRight(d.cfg.ControlPlaneURL, "/") + "/api/v1/events"
	if once {
		endpoint += "?once=true"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Recovery-Version", RecoveryV1Version)
	req.Header.Set("Stream-Epoch", cp.Epoch)
	req.Header.Set("Last-Event-ID", strconv.FormatInt(cp.Cursor, 10))
	req.Header.Set("Recovery-Snapshot", cp.PendingSnapshotID)
	req.Header.Set("Recovery-Lease", cp.PendingLeaseToken)
	if d.cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+d.cfg.Token)
	}

	sseClient := &http.Client{Timeout: 0}
	resp, err := sseClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return parseRecoveryHTTPError(resp.StatusCode, raw)
	}
	if resp.Header.Get("Recovery-Version") != RecoveryV1Version || resp.Header.Get("Stream-Epoch") != cp.Epoch || resp.Header.Get("Replay-Boundary") == "" {
		return errors.New("handoff response missing required recovery.v1 headers")
	}

	// Handoff принят сервером: сбросить recovery_pending, чтобы возобновить инкрементальную обработку.
	cp.RecoveryPending = false
	cp.PendingSnapshotID = ""
	cp.PendingLeaseToken = ""
	if err := d.SaveCursorCheckpoint(cp); err != nil {
		return err
	}
	d.mu.Lock()
	d.cursor = cp
	d.mu.Unlock()

	readCfg := &sse.ReadConfig{MaxEventSize: 2 << 20}
	for ev, err := range sse.Read(resp.Body, readCfg) {
		if err != nil {
			return err
		}
		if strings.TrimSpace(ev.Data) == "" {
			continue
		}
		if err := d.ProcessSSEStreamFrame(ctx, cp.Epoch, ev); err != nil {
			return err
		}
	}
	return nil
}

func parseRecoveryHTTPError(status int, raw []byte) error {
	var body struct {
		Version  string `json:"version"`
		Error    string `json:"error"`
		Epoch    string `json:"epoch"`
		Boundary string `json:"boundary"`
	}
	_ = json.Unmarshal(raw, &body)
	return &RecoveryError{
		StatusCode: status,
		Code:       body.Error,
		Epoch:      body.Epoch,
		Boundary:   body.Boundary,
	}
}
