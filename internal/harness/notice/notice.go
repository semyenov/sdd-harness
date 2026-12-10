package notice

import (
	"fmt"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

// SanitizeToken очищает строку от переводов строк и ограничивает длину по рунам.
func SanitizeToken(s string, maxRunes int) string {
	s = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(strings.TrimSpace(s))
	if maxRunes > 0 {
		runes := []rune(s)
		if len(runes) > maxRunes {
			s = string(runes[:maxRunes])
		}
	}
	return s
}

// SanitizeSafeIdentifier оставляет только безопасные символы идентификаторов.
func SanitizeSafeIdentifier(s string, maxRunes int) string {
	s = SanitizeToken(s, maxRunes)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '/' || r == '-' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ExtractEventStringSlice извлекает дедуплицированный список непустых строк из payload события.
func ExtractEventStringSlice(ev contracts.Event, key string) []string {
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

// ExtractEventInt извлекает положительное целое из payload события или возвращает fallback.
func ExtractEventInt(ev contracts.Event, key string, fallback int) int {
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

// FormatActionPageNotice формирует короткое уведомление об ответе на action page.
func FormatActionPageNotice(ev contracts.Event) string {
	pageID := SanitizeToken(ev.EntityID, 64)
	if v, ok := ev.Payload["page_id"].(string); ok && strings.TrimSpace(v) != "" {
		pageID = SanitizeToken(v, 64)
	}
	actor := ""
	if v, ok := ev.Payload["actor_id"].(string); ok {
		actor = SanitizeToken(v, 64)
	}
	var selected []string
	appendSel := func(raw string) {
		clean := SanitizeToken(raw, 64)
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
		parts = append(parts, "gate="+SanitizeSafeIdentifier(gate, 8))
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

// FormatTaskMessageNotice формирует уведомление о новом сообщении в треде задачи.
func FormatTaskMessageNotice(ev contracts.Event) string {
	taskID := ""
	if v, ok := ev.Payload["task_id"].(string); ok {
		taskID = SanitizeSafeIdentifier(v, 64)
	}
	kind := "message"
	if v, ok := ev.Payload["kind"].(string); ok && strings.TrimSpace(v) != "" {
		kind = SanitizeSafeIdentifier(v, 32)
	}
	author := ""
	if v, ok := ev.Payload["from_address"].(string); ok {
		author = contracts.NormalizeMailAddress(v)
	}
	if author == "" {
		if v, ok := ev.Payload["author_actor_id"].(string); ok {
			author = SanitizeSafeIdentifier(v, 64)
		}
	}
	toAddr := ""
	if v, ok := ev.Payload["to_address"].(string); ok {
		toAddr = contracts.NormalizeMailAddress(v)
	}
	reqRef := ""
	if v, ok := ev.Payload["requirement_ref"].(string); ok {
		reqRef = SanitizeSafeIdentifier(v, 32)
	}
	verRef := ""
	if v, ok := ev.Payload["version_ref"].(string); ok {
		verRef = SanitizeSafeIdentifier(v, 32)
	}
	if taskID == "" {
		if kind == "consult" {
			return fmt.Sprintf("CONSULT (hop %d/2) received (run `ctx agent mail inbox`)", ExtractEventInt(ev, "hop_count", 1))
		}
		if kind == "draft_answer" {
			return "DRAFT ANSWER (L2 signoff) received (run `ctx agent mail inbox`)"
		}
		return "New task mail (" + kind + ") received (run `ctx agent mail inbox`)"
	}
	header := "Task mail (" + kind + ") for " + taskID
	switch kind {
	case "consult":
		header = fmt.Sprintf("CONSULT (hop %d/2) for %s", ExtractEventInt(ev, "hop_count", 1), taskID)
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

// FormatPeerConsultNotice формирует уведомление о peer-консультации.
func FormatPeerConsultNotice(ev contracts.Event) string {
	msgID := SanitizeSafeIdentifier(ev.EntityID, 64)
	if v, ok := ev.Payload["message_id"].(string); ok && strings.TrimSpace(v) != "" {
		msgID = SanitizeSafeIdentifier(v, 64)
	}
	taskID := ""
	if v, ok := ev.Payload["task_id"].(string); ok {
		taskID = SanitizeSafeIdentifier(v, 64)
	}
	source := ""
	if v, ok := ev.Payload["author_worktree_key"].(string); ok && strings.TrimSpace(v) != "" {
		source = SanitizeSafeIdentifier(v, 64)
	}
	if source == "" {
		if v, ok := ev.Payload["author_actor_id"].(string); ok && strings.TrimSpace(v) != "" {
			source = SanitizeSafeIdentifier(v, 64)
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

// FormatTaskHandoffNotice формирует уведомление об обновлении handoff.
func FormatTaskHandoffNotice(ev contracts.Event) string {
	handoffID := SanitizeSafeIdentifier(ev.EntityID, 64)
	if v, ok := ev.Payload["handoff_id"].(string); ok && strings.TrimSpace(v) != "" {
		handoffID = SanitizeSafeIdentifier(v, 64)
	}
	taskID := ""
	if v, ok := ev.Payload["task_id"].(string); ok {
		taskID = SanitizeSafeIdentifier(v, 64)
	}
	status := "updated"
	if v, ok := ev.Payload["status"].(string); ok && strings.TrimSpace(v) != "" {
		status = SanitizeSafeIdentifier(v, 24)
	}
	fromActor := ""
	if v, ok := ev.Payload["from_actor_id"].(string); ok {
		fromActor = SanitizeSafeIdentifier(v, 64)
	}
	toActor := ""
	if v, ok := ev.Payload["to_actor_id"].(string); ok {
		toActor = SanitizeSafeIdentifier(v, 64)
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

// FormatWorkflowDecisionNotice формирует уведомление о решении workflow по задаче.
func FormatWorkflowDecisionNotice(ev contracts.Event) string {
	taskID := SanitizeToken(ev.EntityID, 64)
	if v, ok := ev.Payload["task_id"].(string); ok && strings.TrimSpace(v) != "" {
		taskID = SanitizeToken(v, 64)
	}
	action := ""
	if v, ok := ev.Payload["action"].(string); ok {
		action = SanitizeToken(v, 32)
	}
	if taskID == "" {
		return "Workflow decision recorded."
	}
	if action != "" {
		return fmt.Sprintf("Workflow decision (%s) recorded for task %s (rev=%d; run `ctx agent team-task workflow --id %s`)", action, taskID, ev.Revision, taskID)
	}
	return fmt.Sprintf("Workflow decision recorded for task %s (rev=%d; run `ctx agent team-task workflow --id %s`)", taskID, ev.Revision, taskID)
}
