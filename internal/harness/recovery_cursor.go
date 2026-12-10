package harness

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness/cursor"
	"github.com/sdd-harness/sdd-harness/internal/harness/notice"
)

const RecoveryV1Version = "recovery.v1"

// CursorCheckpoint -- надежный курсор SSE и состояние восстановления, сохраняемые на томе состояния демона.
type CursorCheckpoint = cursor.Checkpoint

// InstalledSnapshot представляет полное локально установленное состояние recovery.v1.
type InstalledSnapshot = cursor.InstalledSnapshot

// RecoveryError отражает явные ошибки протокола (426, 409 replay_gap, stream_reset, recovery_expired).
type RecoveryError = cursor.RecoveryError

func (d *Daemon) cursorPath() string {
	return filepath.Join(d.cfg.StateDir, "sse_cursor.json")
}

func (d *Daemon) snapshotStatePath() string {
	return filepath.Join(d.cfg.StateDir, "recovery_snapshot.json")
}

// LoadCursorCheckpoint загружает надежную контрольную точку курсора, привязанную к control-plane.
func (d *Daemon) LoadCursorCheckpoint() (CursorCheckpoint, error) {
	return cursor.LoadCheckpoint(d.cursorPath(), d.cfg.ControlPlaneURL)
}

// SaveCursorCheckpoint атомарно записывает и вызывает fsync для контрольной точки курсора с правами 0600.
func (d *Daemon) SaveCursorCheckpoint(cp CursorCheckpoint) error {
	return cursor.SaveCheckpoint(d.cursorPath(), cp)
}

// LoadInstalledSnapshot возвращает последнее атомарно установленное состояние снимка recovery.v1.
func (d *Daemon) LoadInstalledSnapshot() (*InstalledSnapshot, error) {
	return cursor.LoadInstalledSnapshot(d.snapshotStatePath())
}

func sanitizeNoticeToken(s string, maxRunes int) string {
	return notice.SanitizeToken(s, maxRunes)
}

func extractEventStringSlice(ev contracts.Event, key string) []string {
	return notice.ExtractEventStringSlice(ev, key)
}

func formatActionPageNotice(ev contracts.Event) string {
	return notice.FormatActionPageNotice(ev)
}

func formatTaskMessageNotice(ev contracts.Event) string {
	return notice.FormatTaskMessageNotice(ev)
}

func formatPeerConsultNotice(ev contracts.Event) string {
	return notice.FormatPeerConsultNotice(ev)
}

func formatTaskHandoffNotice(ev contracts.Event) string {
	return notice.FormatTaskHandoffNotice(ev)
}

func formatWorkflowDecisionNotice(ev contracts.Event) string {
	return notice.FormatWorkflowDecisionNotice(ev)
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
		pageDec := pageDecisionFromEvent(ev)
		createdBy, _ := ev.Payload["created_by"].(string)
		createdBy = strings.TrimSpace(createdBy)
		createdBySession, _ := ev.Payload["created_by_session"].(string)
		createdBySession = strings.TrimSpace(createdBySession)
		recipient, _ := ev.Payload["recipient_actor_id"].(string)
		recipient = strings.TrimSpace(recipient)
		if createdBy == "" && recipient == "" {
			d.engine.BroadcastNotice(ev.Seq, formatActionPageNotice(ev))
			d.engine.RecordPageDecision("", pageDec)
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
			d.engine.RecordPageDecisionForSession(pageDec, taskID, createdBySession, createdBy)
			d.dispatchWake([]string{createdBy}, "", createdBySession, ev)
		}
		// Адресата уведомляем только если ответил кто-то другой (например admin) и он еще не уведомлен.
		if recipient != "" && recipient != responder && recipient != createdBy {
			d.engine.BroadcastNoticeForSession(ev.Seq, notice, taskID, "", recipient)
			d.engine.RecordPageDecisionForSession(pageDec, taskID, "", recipient)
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
