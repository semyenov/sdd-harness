package ctxclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	lifecycleNoteTimeout   = 3 * time.Second
	maxIdempotencyKeyBytes = 128
	maxChecksListedInNote  = 12
)

// LiveStatusNoteOptions задает параметры публикации неблокирующей L0-заметки (status_note) в тред задачи.
type LiveStatusNoteOptions struct {
	TaskID         string
	Audience       string
	Body           string
	RequirementRef string
	VersionRef     string
	IdempotencyKey string
}

// ResolveWorktreeTaskID возвращает явный explicitTaskID либо автоматически ищет валидный UUID задачи
// в .ctx/session.json, .ctx/.task-id или openspec/changes/<slug>/.task-id, поднимаясь до корня git.
func ResolveWorktreeTaskID(worktreeDir, explicitTaskID string) string {
	if id := strings.TrimSpace(explicitTaskID); id != "" {
		return id
	}
	target := strings.TrimSpace(worktreeDir)
	if target == "" {
		target = "."
	}
	absDir, err := filepath.Abs(target)
	if err != nil {
		absDir = target
	}
	parseValidUUID := func(raw string) string {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return ""
		}
		parsed, pErr := uuid.Parse(trimmed)
		if pErr != nil {
			return ""
		}
		return parsed.String()
	}
	readTaskIDFile := func(path string) string {
		raw, rErr := os.ReadFile(path)
		if rErr != nil {
			return ""
		}
		return parseValidUUID(string(raw))
	}

	cur := absDir
	for {
		if b, loadErr := LoadSessionBinding(cur); loadErr == nil && b != nil {
			if valid := parseValidUUID(b.TaskID); valid != "" {
				return valid
			}
			root := strings.TrimSpace(b.WorktreeRoot)
			if root == "" {
				root = cur
			}
			if valid := readTaskIDFile(harness.StateFilePath(root, ".task-id")); valid != "" {
				return valid
			}
			if slug := strings.TrimSpace(b.SpecSlug); slug != "" {
				if valid := readTaskIDFile(filepath.Join(root, "openspec", "changes", slug, ".task-id")); valid != "" {
					return valid
				}
			}
		}
		if valid := readTaskIDFile(harness.StateFilePath(cur, ".task-id")); valid != "" {
			return valid
		}
		if entries, rErr := os.ReadDir(filepath.Join(cur, "openspec", "changes")); rErr == nil {
			var found string
			multiple := false
			for _, e := range entries {
				if !e.IsDir() || e.Name() == "archive" || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				if valid := readTaskIDFile(filepath.Join(cur, "openspec", "changes", e.Name(), ".task-id")); valid != "" {
					if found != "" && found != valid {
						multiple = true
						break
					}
					found = valid
				}
			}
			if found != "" && !multiple {
				return found
			}
		}
		if _, gErr := os.Stat(filepath.Join(cur, ".git")); gErr == nil {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}

// PostLiveStatusNote отправляет неблокирующую L0-заметку (kind=status_note) в POST /api/v1/tasks/{task_id}/messages.
func PostLiveStatusNote(ctx context.Context, client *Client, opts LiveStatusNoteOptions) (*store.TaskMessage, error) {
	if client == nil || strings.TrimSpace(client.BaseURL) == "" {
		return nil, errors.New("control-plane client is not configured")
	}
	rawTaskID := strings.TrimSpace(opts.TaskID)
	if rawTaskID == "" {
		return nil, errors.New("task_id is required")
	}
	parsedTaskID, err := uuid.Parse(rawTaskID)
	if err != nil {
		return nil, fmt.Errorf("invalid task_id %q: %w", rawTaskID, err)
	}
	body := strings.TrimSpace(opts.Body)
	if body == "" {
		return nil, errors.New("status_note body is required")
	}
	audience := strings.ToLower(strings.TrimSpace(opts.Audience))
	if audience == "" {
		audience = store.AudienceTeam
	}
	if audience != store.AudienceTeam && audience != store.AudienceRestricted {
		return nil, fmt.Errorf("invalid audience %q: expected team or restricted", opts.Audience)
	}

	payload := map[string]any{
		"audience":      audience,
		"kind":          store.TaskMessageKindStatusNote,
		"body_markdown": body,
	}
	if idemKey := normalizeLifecycleIdempotencyKey(opts.IdempotencyKey); idemKey != "" {
		payload["idempotency_key"] = idemKey
	}
	if reqRef := strings.TrimSpace(opts.RequirementRef); reqRef != "" {
		payload["requirement_ref"] = reqRef
	}
	if verRef := strings.TrimSpace(opts.VersionRef); verRef != "" {
		payload["version_ref"] = verRef
	}

	if ctx == nil {
		ctx = context.Background()
	}
	endpoint := "/api/v1/tasks/" + url.PathEscape(parsedTaskID.String()) + "/messages"
	raw, err := client.DoJSON(ctx, http.MethodPost, endpoint, payload)
	if err != nil {
		return nil, err
	}

	var envelope struct {
		Message store.TaskMessage `json:"message"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil && (envelope.Message.ID != "" || envelope.Message.Kind != "" || envelope.Message.BodyMarkdown != "") {
		if envelope.Message.TaskID == "" {
			envelope.Message.TaskID = parsedTaskID.String()
		}
		return &envelope.Message, nil
	}
	var direct store.TaskMessage
	if err := json.Unmarshal(raw, &direct); err != nil {
		return nil, err
	}
	if direct.TaskID == "" {
		direct.TaskID = parsedTaskID.String()
	}
	return &direct, nil
}

// EmitLifecycleStatusNoteBestEffort публикует автоматическую L0-веху жизненного цикла в режиме fail-open
// с коротким таймаутом (3s). Возвращает true при успешной отправке и false при отсутствии клиента/task_id или сбое.
func EmitLifecycleStatusNoteBestEffort(ctx context.Context, client *Client, worktreeDir, taskID, eventKey, body string) bool {
	if client == nil || strings.TrimSpace(client.BaseURL) == "" {
		return false
	}
	resolvedTaskID := ResolveWorktreeTaskID(worktreeDir, taskID)
	if resolvedTaskID == "" {
		return false
	}
	trimmedBody := strings.TrimSpace(body)
	if trimmedBody == "" {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	subCtx, cancel := context.WithTimeout(ctx, lifecycleNoteTimeout)
	defer cancel()

	_, err := PostLiveStatusNote(subCtx, client, LiveStatusNoteOptions{
		TaskID:         resolvedTaskID,
		Audience:       store.AudienceTeam,
		Body:           trimmedBody,
		IdempotencyKey: eventKey,
	})
	return err == nil
}

// FormatChecksStatusNote формирует метаданно-чистую L0-сводку итогов проверок верификации
// (только статус PASS/FAIL, имена шагов, коды выхода и длительности; без сырого stdout/stderr).
func FormatChecksStatusNote(results []contracts.CheckResult, passed bool) string {
	overall := "PASS"
	if !passed {
		overall = "FAIL"
	}
	if len(results) == 0 {
		return fmt.Sprintf("Проверки верификации: %s (0 шагов, 0 мс).", overall)
	}
	var totalMS int64
	passedCount := 0
	var failedIdx []int
	var passedIdx []int
	for i, r := range results {
		if r.DurationMS > 0 {
			totalMS += r.DurationMS
		}
		if r.Passed {
			passedCount++
			passedIdx = append(passedIdx, i)
		} else {
			failedIdx = append(failedIdx, i)
		}
	}
	formatStep := func(idx int) string {
		r := results[idx]
		name := sanitizeInlineLabel(r.Name)
		if name == "" {
			name = fmt.Sprintf("step-%d", idx+1)
		}
		if r.Passed {
			return fmt.Sprintf("`%s`=PASS (%d мс)", name, r.DurationMS)
		}
		return fmt.Sprintf("`%s`=FAIL (exit=%d, %d мс)", name, r.ExitCode, r.DurationMS)
	}

	var selected []int
	if len(results) <= maxChecksListedInNote {
		selected = make([]int, len(results))
		for i := range results {
			selected[i] = i
		}
	} else {
		// При усечении списка всегда включаем ВСЕ упавшие проверки, чтобы сбой на шаге >12 не терялся за "+N".
		selected = make([]int, 0, max(maxChecksListedInNote, len(failedIdx)))
		selected = append(selected, failedIdx...)
		rem := maxChecksListedInNote - len(selected)
		if rem > 0 {
			if rem > len(passedIdx) {
				rem = len(passedIdx)
			}
			selected = append(selected, passedIdx[:rem]...)
		}
	}

	parts := make([]string, 0, len(selected)+1)
	for _, idx := range selected {
		parts = append(parts, formatStep(idx))
	}
	if omitted := len(results) - len(selected); omitted > 0 {
		parts = append(parts, fmt.Sprintf("+%d", omitted))
	}
	return fmt.Sprintf("Проверки верификации: %s (%d/%d, %d мс): %s.", overall, passedCount, len(results), totalMS, strings.Join(parts, ", "))
}

// LifecycleKeyHash возвращает короткий детерминированный hex-хэш для формирования idempotency_key вех.
func LifecycleKeyHash(parts ...string) string {
	h := sha256.New()
	for i, p := range parts {
		if i > 0 {
			_, _ = h.Write([]byte{0})
		}
		_, _ = h.Write([]byte(strings.TrimSpace(p)))
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// NewLifecycleEventKey генерирует уникальный для конкретного вызова idempotency_key
// повторяемой вехи жизненного цикла (phase, check, finish), привязанный к taskID.
func NewLifecycleEventKey(kind, taskID string) string {
	k := strings.ToLower(strings.TrimSpace(kind))
	if k == "" {
		k = "event"
	}
	nonce := strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	tid := strings.TrimSpace(taskID)
	if tid == "" {
		return fmt.Sprintf("lifecycle:%s:%s", k, nonce)
	}
	shortTaskID := LifecycleKeyHash(tid)[:8]
	if parsed, err := uuid.Parse(tid); err == nil {
		shortTaskID = parsed.String()[:8]
	}
	return fmt.Sprintf("lifecycle:%s:%s:%s", k, shortTaskID, nonce)
}

func normalizeLifecycleIdempotencyKey(raw string) string {
	key := strings.TrimSpace(raw)
	if key == "" {
		return ""
	}
	if len(key) <= maxIdempotencyKeyBytes && utf8.RuneCountInString(key) <= maxIdempotencyKeyBytes {
		return key
	}
	hash := LifecycleKeyHash(key)
	prefixLen := maxIdempotencyKeyBytes - len(hash) - 1
	if prefixLen <= 0 {
		return hash
	}
	if prefixLen > len(key) {
		prefixLen = len(key)
	}
	for prefixLen > 0 && !utf8.RuneStart(key[prefixLen]) {
		prefixLen--
	}
	if prefixLen == 0 {
		return hash
	}
	return key[:prefixLen] + ":" + hash
}

func sanitizeInlineLabel(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "`", "'")
	return strings.Join(strings.Fields(s), " ")
}
