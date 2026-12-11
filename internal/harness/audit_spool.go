package harness

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hubclient"
)

// SpooledAuditRecord представляет одну надежно сохраненную отредактированную запись, ожидающую точного подтверждения audit.v1.
type SpooledAuditRecord struct {
	EventID     string         `json:"event_id"`
	PayloadHash string         `json:"payload_hash"`
	Payload     map[string]any `json:"payload"`
	EnqueuedAt  time.Time      `json:"enqueued_at"`
}

// PendingActionMarker фиксирует надежное намерение перед выполнением операции с последующим пост-аудитом.
type PendingActionMarker struct {
	ActionID     string             `json:"action_id"`
	SessionID    string             `json:"session_id"`
	WorktreeRoot string             `json:"worktree_root"`
	ActorID      string             `json:"actor_id"`
	AgentKind    string             `json:"agent_kind"`
	Phase        contracts.SDDPhase `json:"phase"`
	ToolName     string             `json:"tool_name,omitempty"`
	ToolCallID   string             `json:"tool_call_id,omitempty"`
	HookEvent    string             `json:"hook_event"`
	CreatedAt    time.Time          `json:"created_at"`
}

// AuditSpool управляет защищенным от несанкционированного доступа надежным буфером аудита, идентификатором producer,
// маркерами ожидающих действий и fail-closed состоянием пробелов аудита для сессий и глобально на диске.
type AuditSpool struct {
	mu                   sync.Mutex
	rootDir              string
	eventsDir            string
	markersDir           string
	reconciledDir        string
	quarantineDir        string
	producerPath         string
	producerID           string
	blockedSessions      map[string]string    // sessionID -> очищенная причина блокировки
	blockedSince         map[string]time.Time // sessionID -> время постановки блокировки
	startupMarkerBlocked map[string]bool      // sessionID -> блокировка выставлена только стартовым сканом маркеров
	globalBlocked        bool
	globalBlockedAt      time.Time
	globalReason         string
}

type reconciliationStamp struct {
	SessionID    string    `json:"session_id"`
	OperatorID   string    `json:"operator_id"`
	Reason       string    `json:"reason"`
	ReconciledAt time.Time `json:"reconciled_at"`
}

// OpenAuditSpool инициализирует или загружает надежный буфер аудита в stateDir (0700).
// Если передан producerID, он сохраняется и проверяется; иначе загружается или генерируется стабильный UUIDv4.
// Сразу сканирует неразрешенные маркеры ожидающих действий, обеспечивая fail-closed запуск.
func OpenAuditSpool(stateDir, configuredProducerID string) (*AuditSpool, error) {
	if strings.TrimSpace(stateDir) == "" {
		return nil, errors.New("audit spool stateDir is required")
	}
	root := filepath.Join(stateDir, "audit_spool")
	eventsDir := filepath.Join(root, "events")
	markersDir := filepath.Join(root, "markers")
	reconciledDir := filepath.Join(root, "reconciled")
	quarantineDir := filepath.Join(root, "quarantine")
	for _, dir := range []string{root, eventsDir, markersDir, reconciledDir, quarantineDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create audit spool dir: %w", err)
		}
		_ = os.Chmod(dir, 0o700)
	}

	sp := &AuditSpool{
		rootDir:              root,
		eventsDir:            eventsDir,
		markersDir:           markersDir,
		reconciledDir:        reconciledDir,
		quarantineDir:        quarantineDir,
		producerPath:         filepath.Join(root, "producer_id"),
		blockedSessions:      make(map[string]string),
		blockedSince:         make(map[string]time.Time),
		startupMarkerBlocked: make(map[string]bool),
	}

	if err := sp.loadOrPersistProducerID(strings.TrimSpace(configuredProducerID)); err != nil {
		return nil, err
	}
	sp.ScanUnresolvedMarkers()
	return sp, nil
}

func (s *AuditSpool) loadOrPersistProducerID(configured string) error {
	raw, err := os.ReadFile(s.producerPath)
	if err == nil {
		existing := strings.TrimSpace(string(raw))
		if !contracts.IsLowerUUIDv4(existing) {
			return errors.New("persisted audit producer_id is invalid")
		}
		if configured != "" && configured != existing {
			return errors.New("configured producer_id conflicts with persisted spool producer_id; reconcile old spool instead of relabeling")
		}
		s.producerID = existing
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	id := configured
	if id == "" {
		id = strings.ToLower(uuid.NewString())
	}
	if !contracts.IsLowerUUIDv4(id) {
		return errors.New("configured producer_id must be lowercase UUIDv4")
	}
	if err := writeFileDurable(s.producerPath, []byte(id+"\n"), 0o600); err != nil {
		return err
	}
	s.producerID = id
	return nil
}

// ProducerID возвращает стабильный идентификатор UUIDv4 producer для этого буфера.
func (s *AuditSpool) ProducerID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.producerID
}

// ScanUnresolvedMarkers проверяет хранилище маркеров до приема контролируемых действий или admissions.
// Любой неразрешенный маркер блокирует свою сессию; нечитаемое или поврежденное хранилище маркеров блокирует все сессии.
func (s *AuditSpool) ScanUnresolvedMarkers() {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	entries, err := os.ReadDir(s.markersDir)
	if err != nil {
		s.globalBlocked = true
		s.globalBlockedAt = now
		s.globalReason = "audit marker storage unreadable at startup; fail-closed until storage is restored and reconciled"
		return
	}
	markersRoot, err := os.OpenRoot(s.markersDir)
	if err != nil {
		s.globalBlocked = true
		s.globalBlockedAt = now
		s.globalReason = "audit marker storage unreadable at startup; fail-closed until storage is restored and reconciled"
		return
	}
	defer markersRoot.Close()
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		raw, err := markersRoot.ReadFile(ent.Name())
		if err != nil {
			s.globalBlocked = true
			s.globalBlockedAt = now
			s.globalReason = "unresolved audit marker unreadable; all sessions blocked until reconciled"
			return
		}
		var m PendingActionMarker
		if err := json.Unmarshal(raw, &m); err != nil || strings.TrimSpace(m.SessionID) == "" {
			s.globalBlocked = true
			s.globalBlockedAt = now
			s.globalReason = "corrupt unresolved audit marker; all sessions blocked until reconciled"
			return
		}
		s.blockedSessions[m.SessionID] = fmt.Sprintf("unresolved pre-action audit marker %s requires operator unlock (run `ctx unlock`)", m.ActionID)
		s.blockedSince[m.SessionID] = now
		s.startupMarkerBlocked[m.SessionID] = true
	}
}

// CheckGateBlocked сообщает, должны ли контролируемые действия или admissions отклоняться из-за пробелов аудита.
func (s *AuditSpool) CheckGateBlocked(sessionID string) (bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.globalBlocked {
		if s.hasValidReconcileStampLocked("", s.globalBlockedAt) && !s.hasUnresolvedMarkersLocked("") {
			s.globalBlocked = false
			s.globalReason = ""
			s.blockedSessions = make(map[string]string)
			s.blockedSince = make(map[string]time.Time)
			s.startupMarkerBlocked = make(map[string]bool)
		} else {
			return true, s.globalReason
		}
	}
	if reason, ok := s.blockedSessions[sessionID]; ok {
		since := s.blockedSince[sessionID]
		if (s.hasValidReconcileStampLocked(sessionID, since) || s.hasValidReconcileStampLocked("", since)) && !s.hasUnresolvedMarkersLocked(sessionID) {
			delete(s.blockedSessions, sessionID)
			delete(s.blockedSince, sessionID)
			delete(s.startupMarkerBlocked, sessionID)
			return false, ""
		}
		return true, reason
	}
	return false, ""
}

// MarkSessionBlocked фиксирует пробел аудита в памяти и в хранилище при сбое записи пост-аудита в буфер.
func (s *AuditSpool) MarkSessionBlocked(sessionID, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	if strings.TrimSpace(sessionID) == "" {
		s.globalBlocked = true
		s.globalBlockedAt = now
		s.globalReason = reason
		return
	}
	s.blockedSessions[sessionID] = reason
	s.blockedSince[sessionID] = now
	delete(s.startupMarkerBlocked, sessionID)
}

// MatchPendingMarker ищет на диске самый старый неразрешенный маркер указанной сессии,
// совпадающий по toolCallID или по toolName (FIFO), чтобы PostToolUse мог закрыть маркер после рестарта harnessd.
func (s *AuditSpool) MatchPendingMarker(sessionID, toolCallID, toolName string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(sessionID) == "" || (strings.TrimSpace(toolCallID) == "" && strings.TrimSpace(toolName) == "") {
		return ""
	}
	entries, err := os.ReadDir(s.markersDir)
	if err != nil {
		return ""
	}
	markersRoot, err := os.OpenRoot(s.markersDir)
	if err != nil {
		return ""
	}
	defer markersRoot.Close()
	var candidates []PendingActionMarker
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		raw, err := markersRoot.ReadFile(ent.Name())
		if err != nil {
			continue
		}
		var m PendingActionMarker
		if err := json.Unmarshal(raw, &m); err != nil {
			continue
		}
		if m.SessionID != sessionID || m.ActionID == "" {
			continue
		}
		candidates = append(candidates, m)
	}
	if len(candidates) == 0 {
		return ""
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].CreatedAt.Equal(candidates[j].CreatedAt) {
			return candidates[i].ActionID < candidates[j].ActionID
		}
		return candidates[i].CreatedAt.Before(candidates[j].CreatedAt)
	})
	if toolCallID != "" {
		for _, m := range candidates {
			if m.ToolCallID == toolCallID {
				return m.ActionID
			}
		}
	}
	if toolName != "" {
		for _, m := range candidates {
			if m.ToolName == toolName && (toolCallID == "" || m.ToolCallID == "") {
				return m.ActionID
			}
		}
	}
	return ""
}

// MatchPendingMarkerInSubtree ищет на диске самый старый неразрешенный маркер вложенного worktree
// под worktreeRoot, совпадающий по toolCallID или toolName.
func (s *AuditSpool) MatchPendingMarkerInSubtree(worktreeRoot, toolCallID, toolName string) (string, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(worktreeRoot) == "" || (strings.TrimSpace(toolCallID) == "" && strings.TrimSpace(toolName) == "") {
		return "", ""
	}
	prefix := canonicalDir(worktreeRoot) + string(filepath.Separator)
	entries, err := os.ReadDir(s.markersDir)
	if err != nil {
		return "", ""
	}
	markersRoot, err := os.OpenRoot(s.markersDir)
	if err != nil {
		return "", ""
	}
	defer markersRoot.Close()
	var candidates []PendingActionMarker
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		raw, err := markersRoot.ReadFile(ent.Name())
		if err != nil {
			continue
		}
		var m PendingActionMarker
		if err := json.Unmarshal(raw, &m); err != nil || m.ActionID == "" || m.SessionID == "" {
			continue
		}
		if strings.HasPrefix(canonicalDir(m.WorktreeRoot), prefix) {
			candidates = append(candidates, m)
		}
	}
	if len(candidates) == 0 {
		return "", ""
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].CreatedAt.Equal(candidates[j].CreatedAt) {
			return candidates[i].ActionID < candidates[j].ActionID
		}
		return candidates[i].CreatedAt.Before(candidates[j].CreatedAt)
	})
	if toolCallID != "" {
		for _, m := range candidates {
			if m.ToolCallID == toolCallID {
				return m.ActionID, m.SessionID
			}
		}
	}
	if toolName != "" {
		for _, m := range candidates {
			if m.ToolName == toolName && (toolCallID == "" || m.ToolCallID == "") {
				return m.ActionID, m.SessionID
			}
		}
	}
	return "", ""
}

// WritePendingMarker надежно сохраняет и вызывает fsync для pre-action маркера до выполнения контролируемого действия.
func (s *AuditSpool) WritePendingMarker(m PendingActionMarker) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m.ActionID == "" {
		m.ActionID = strings.ToLower(uuid.NewString())
	}
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now().UTC()
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := writeFileDurableInDir(s.markersDir, m.ActionID+".json", append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("persist pre-action audit marker: %w", err)
	}
	return nil
}

// RemovePendingMarker removes a single pre-action marker under lock and syncs markersDir.
func (s *AuditSpool) RemovePendingMarker(actionID string) error {
	id := strings.TrimSpace(actionID)
	if id == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := removeFileInDir(s.markersDir, id+".json"); err != nil && !os.IsNotExist(err) {
		return err
	}
	syncDir(s.markersDir)
	return nil
}

// EnqueueEvent надежно добавляет одно отредактированное событие аудита со стабильным UUIDv4 event_id
// и проверенным каноническим хешем payload по RFC 8785.
func (s *AuditSpool) EnqueueEvent(ev contracts.AuditEvent) (*SpooledAuditRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enqueueLocked(ev)
}

func (s *AuditSpool) enqueueLocked(ev contracts.AuditEvent) (*SpooledAuditRecord, error) {
	if ev.OccurredAt.IsZero() {
		ev.OccurredAt = time.Now().UTC()
	}
	if ev.ActorID == "" {
		ev.ActorID = "unknown"
	}
	if ev.AgentKind == "" {
		ev.AgentKind = "unknown"
	}
	if ev.SessionID == "" {
		ev.SessionID = "unknown"
	}
	if ev.Phase == "" {
		ev.Phase = contracts.PhaseSpec
	}
	if ev.HookEvent == "" {
		ev.HookEvent = "unknown"
	}
	if ev.Decision == "" {
		ev.Decision = "allow"
	}
	if ev.DurationMS < 0 {
		ev.DurationMS = 0
	}

	payloadMap, err := contracts.CanonicalAuditPayloadMap(ev)
	if err != nil {
		return nil, fmt.Errorf("invalid audit event payload: %w", err)
	}
	_, hashHex, err := contracts.CanonicalAuditPayloadBytes(ev)
	if err != nil {
		return nil, err
	}

	rec := &SpooledAuditRecord{
		EventID:     strings.ToLower(uuid.NewString()),
		PayloadHash: hashHex,
		Payload:     payloadMap,
		EnqueuedAt:  time.Now().UTC(),
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return nil, err
	}
	filename := fmt.Sprintf("%020d_%s.json", rec.EnqueuedAt.UnixNano(), rec.EventID)
	if err := writeFileDurableInDir(s.eventsDir, filename, append(raw, '\n'), 0o600); err != nil {
		return nil, fmt.Errorf("persist audit spool record: %w", err)
	}
	return rec, nil
}

// ResolvePendingMarker СНАЧАЛА надежно записывает итоговое событие аудита в буфер и удаляет маркер ТОЛЬКО
// после того, как событие аудита надежно сохранено на диске.
func (s *AuditSpool) ResolvePendingMarker(actionID string, finalEvent contracts.AuditEvent) (*SpooledAuditRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, err := s.enqueueLocked(finalEvent)
	if err != nil {
		// Оставить маркер неразрешенным и заблокировать сессию в режиме fail-closed.
		if finalEvent.SessionID != "" {
			s.blockedSessions[finalEvent.SessionID] = "post-action audit failed; action completed without durable audit; operator reconciliation required"
			s.blockedSince[finalEvent.SessionID] = time.Now().UTC()
			delete(s.startupMarkerBlocked, finalEvent.SessionID)
		}
		return nil, err
	}
	if actionID != "" {
		if rmErr := removeFileInDir(s.markersDir, actionID+".json"); rmErr != nil && !os.IsNotExist(rmErr) {
			return rec, rmErr
		}
		syncDir(s.markersDir)
		if finalEvent.SessionID != "" && s.startupMarkerBlocked[finalEvent.SessionID] && !s.hasUnresolvedMarkersLocked(finalEvent.SessionID) {
			delete(s.blockedSessions, finalEvent.SessionID)
			delete(s.blockedSince, finalEvent.SessionID)
			delete(s.startupMarkerBlocked, finalEvent.SessionID)
		}
	}
	return rec, nil
}

// ReconcileAuditGap записывает явное операторское событие согласования пробела аудита, очищает
// разрешенные маркеры сессии и снимает fail-closed блокировку сессии.
func (s *AuditSpool) ReconcileAuditGap(sessionID, operatorID, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	sessionID = strings.TrimSpace(sessionID)
	if strings.TrimSpace(reason) == "" {
		reason = "operator reconciled audit gap"
	}
	if _, err := s.enqueueLocked(contracts.AuditEvent{
		OccurredAt: time.Now().UTC(),
		ActorID:    operatorID,
		AgentKind:  "operator",
		SessionID:  sessionID,
		Phase:      contracts.PhaseReview,
		HookEvent:  "audit.reconcile",
		Decision:   "reconciled",
		Reason:     reason,
		DurationMS: 0,
	}); err != nil {
		return err
	}

	entries, err := os.ReadDir(s.markersDir)
	if err != nil {
		return err
	}
	markersRoot, err := os.OpenRoot(s.markersDir)
	if err != nil {
		return err
	}
	defer markersRoot.Close()

	// Persist reconciliation stamp BEFORE removing markers on disk so a stamp-write failure
	// never leaves markers deleted across restarts.
	stamp := reconciliationStamp{
		SessionID:    sessionID,
		OperatorID:   operatorID,
		Reason:       reason,
		ReconciledAt: time.Now().UTC(),
	}
	stampRaw, err := json.Marshal(stamp)
	if err != nil {
		return fmt.Errorf("marshal audit reconcile stamp: %w", err)
	}
	if err := os.MkdirAll(s.reconciledDir, 0o700); err != nil {
		return fmt.Errorf("create audit reconcile dir: %w", err)
	}
	if err := writeFileDurable(s.reconcileStampPath(sessionID), append(stampRaw, '\n'), 0o600); err != nil {
		return fmt.Errorf("persist audit reconcile stamp: %w", err)
	}

	hadUnreadable := false
	removedSessionMarker := false
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		if sessionID == "" {
			if rmErr := markersRoot.Remove(ent.Name()); rmErr != nil && !os.IsNotExist(rmErr) {
				return fmt.Errorf("remove unresolved audit marker %s: %w", ent.Name(), rmErr)
			}
			continue
		}
		raw, err := markersRoot.ReadFile(ent.Name())
		if err != nil {
			hadUnreadable = true
			continue
		}
		var m PendingActionMarker
		if json.Unmarshal(raw, &m) == nil && m.SessionID == sessionID {
			if rmErr := markersRoot.Remove(ent.Name()); rmErr != nil && !os.IsNotExist(rmErr) {
				return fmt.Errorf("remove session audit marker %s: %w", ent.Name(), rmErr)
			}
			removedSessionMarker = true
		}
	}
	syncDir(s.markersDir)

	if sessionID == "" {
		s.blockedSessions = make(map[string]string)
		s.blockedSince = make(map[string]time.Time)
		s.startupMarkerBlocked = make(map[string]bool)
		s.globalBlocked = false
		s.globalReason = ""
		_ = os.Remove(s.unlockNotePath())
	} else {
		_, hadSessionBlock := s.blockedSessions[sessionID]
		delete(s.blockedSessions, sessionID)
		delete(s.blockedSince, sessionID)
		delete(s.startupMarkerBlocked, sessionID)
		if !hadUnreadable && (hadSessionBlock || removedSessionMarker) && len(s.blockedSessions) == 0 && !s.hasUnresolvedMarkersLocked("") {
			s.globalBlocked = false
			s.globalReason = ""
			_ = os.Remove(s.unlockNotePath())
		}
	}
	return nil
}

// UnlockNote хранит черновик пояснения, подготовленный локальным агентом для оператора
// перед выполнением `ctx unlock`. Сохранение заметки не снимает fail-closed блокировку.
type UnlockNote struct {
	Explanation string    `json:"explanation"`
	Author      string    `json:"author,omitempty"`
	MarkerIDs   []string  `json:"marker_ids,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

func (s *AuditSpool) unlockNotePath() string {
	return filepath.Join(s.rootDir, "unlock_note.json")
}

// SaveUnlockNote сохраняет черновик пояснения для текущих неразрешенных маркеров аудита.
// Метод никогда не удаляет маркеры и не снимает блокировку сессий.
func (s *AuditSpool) SaveUnlockNote(explanation, author string) (*UnlockNote, error) {
	text := strings.TrimSpace(explanation)
	if text == "" {
		return nil, errors.New("пояснение не может быть пустым")
	}
	if r := []rune(text); len(r) > 400 {
		text = string(r[:397]) + "..."
	}
	markers, err := s.UnresolvedMarkers()
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(markers))
	for _, m := range markers {
		ids = append(ids, m.ActionID)
	}
	sort.Strings(ids)
	if strings.TrimSpace(author) == "" {
		author = "agent"
	}
	note := &UnlockNote{
		Explanation: text,
		Author:      strings.TrimSpace(author),
		MarkerIDs:   ids,
		CreatedAt:   time.Now().UTC(),
	}
	raw, err := json.MarshalIndent(note, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeFileDurable(s.unlockNotePath(), append(raw, '\n'), 0o600); err != nil {
		return nil, err
	}
	return note, nil
}

// LoadUnlockNote возвращает сохраненный черновик пояснения, если он актуален для текущих маркеров.
func (s *AuditSpool) LoadUnlockNote() *UnlockNote {
	raw, err := os.ReadFile(s.unlockNotePath())
	if err != nil {
		return nil
	}
	var note UnlockNote
	if err := json.Unmarshal(raw, &note); err != nil || strings.TrimSpace(note.Explanation) == "" {
		return nil
	}
	markers, err := s.UnresolvedMarkers()
	if err != nil || len(markers) == 0 {
		return nil
	}
	if len(note.MarkerIDs) > 0 {
		active := make(map[string]bool, len(markers))
		for _, m := range markers {
			active[m.ActionID] = true
		}
		matched := false
		for _, id := range note.MarkerIDs {
			if active[id] {
				matched = true
				break
			}
		}
		if !matched {
			return nil
		}
	}
	return &note
}

// BuildDefaultUnlockReason формирует понятное русскоязычное пояснение по текущим маркерам аудита.
func BuildDefaultUnlockReason(markers []PendingActionMarker) string {
	if len(markers) == 0 {
		return "разблокировка оператором (ctx unlock)"
	}
	if len(markers) == 1 {
		m := markers[0]
		wt := filepath.Base(strings.TrimSpace(m.WorktreeRoot))
		if wt == "" || wt == "." {
			return fmt.Sprintf("Незавершенный вызов %s агента %s в фазе %s; проверено оператором", m.ToolName, m.AgentKind, m.Phase)
		}
		return fmt.Sprintf("Незавершенный вызов %s агента %s в фазе %s (worktree %s); проверено оператором", m.ToolName, m.AgentKind, m.Phase, wt)
	}
	m := markers[0]
	return fmt.Sprintf("Незавершенные вызовы инструментов (%d, включая %s агента %s); проверено оператором", len(markers), m.ToolName, m.AgentKind)
}

func (s *AuditSpool) reconcileStampPath(sessionID string) string {
	if strings.TrimSpace(sessionID) == "" {
		return filepath.Join(s.reconciledDir, "global.json")
	}
	sum := sha256.Sum256([]byte(sessionID))
	return filepath.Join(s.reconciledDir, "session_"+hex.EncodeToString(sum[:8])+".json")
}

func (s *AuditSpool) hasValidReconcileStampLocked(sessionID string, since time.Time) bool {
	raw, err := os.ReadFile(s.reconcileStampPath(sessionID))
	if err != nil {
		return false
	}
	var stamp reconciliationStamp
	if err := json.Unmarshal(raw, &stamp); err != nil || stamp.ReconciledAt.IsZero() {
		return false
	}
	if sessionID != "" && stamp.SessionID != sessionID {
		return false
	}
	return !stamp.ReconciledAt.Before(since)
}

func (s *AuditSpool) hasUnresolvedMarkersLocked(sessionID string) bool {
	entries, err := os.ReadDir(s.markersDir)
	if err != nil {
		return true
	}
	markersRoot, err := os.OpenRoot(s.markersDir)
	if err != nil {
		return true
	}
	defer markersRoot.Close()
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		if sessionID == "" {
			return true
		}
		raw, err := markersRoot.ReadFile(ent.Name())
		if err != nil {
			return true
		}
		var m PendingActionMarker
		if err := json.Unmarshal(raw, &m); err != nil {
			return true
		}
		if m.SessionID == sessionID {
			return true
		}
	}
	return false
}

// PendingCount возвращает количество записей аудита в буфере, ожидающих точного подтверждения.
func (s *AuditSpool) PendingCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.eventsDir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			n++
		}
	}
	return n
}

// UnresolvedMarkers возвращает все текущие неразрешенные pre-action маркеры на диске.
func (s *AuditSpool) UnresolvedMarkers() ([]PendingActionMarker, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.markersDir)
	if err != nil {
		return nil, err
	}
	markersRoot, err := os.OpenRoot(s.markersDir)
	if err != nil {
		return nil, err
	}
	defer markersRoot.Close()
	var out []PendingActionMarker
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		raw, err := markersRoot.ReadFile(ent.Name())
		if err != nil {
			return nil, err
		}
		var m PendingActionMarker
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// QuarantinedCount возвращает количество поврежденных или чужих записей, изолированных в audit_spool/quarantine/.
func (s *AuditSpool) QuarantinedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.quarantineDir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			n++
		}
	}
	return n
}

// FlushOnce читает до maxBatch записей из буфера, отправляет их пакетом audit.v1,
// проверяет точное подтверждение фиксации и удаляет файлы буфера ТОЛЬКО при полном совпадении.
func (s *AuditSpool) FlushOnce(ctx context.Context, httpClient *http.Client, controlPlaneURL, token string, maxBatch int) (int, error) {
	return s.FlushOnceForActor(ctx, httpClient, controlPlaneURL, token, "", maxBatch)
}

// FlushOnceForActor отправляет до maxBatch записей буфера от имени подтвержденного authActorID:
//   - локальные записи с placeholder actor_id ("", "unknown", "dev", "agent-host") перепривязываются на authActorID
//     с пересчетом канонического RFC 8785 payload_hash (без потери событий);
//   - битые JSON-файлы и записи другого не-placeholder пользователя изолируются в audit_spool/quarantine/;
//   - при HTTP 403 на чистой пачке authActorID (отзыв producer_id) файлы удерживаются fail-closed.
func (s *AuditSpool) FlushOnceForActor(ctx context.Context, httpClient *http.Client, controlPlaneURL, token, authActorID string, maxBatch int) (int, error) {
	if strings.TrimSpace(controlPlaneURL) == "" {
		return 0, nil
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	if maxBatch <= 0 {
		maxBatch = 20
	}
	authActor := strings.TrimSpace(authActorID)
	hasVerifiedActor := authActor != "" && !isPlaceholderActorID(authActor)

	s.mu.Lock()
	entries, err := os.ReadDir(s.eventsDir)
	if err != nil {
		s.mu.Unlock()
		return 0, err
	}
	var files []string
	for _, ent := range entries {
		if !ent.IsDir() && strings.HasSuffix(ent.Name(), ".json") {
			files = append(files, ent.Name())
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		s.mu.Unlock()
		return 0, nil
	}
	if len(files) > maxBatch {
		files = files[:maxBatch]
	}

	eventsRoot, err := os.OpenRoot(s.eventsDir)
	if err != nil {
		s.mu.Unlock()
		return 0, err
	}
	var records []SpooledAuditRecord
	var selectedFiles []string
	var quarantineFiles []string
	for _, name := range files {
		raw, err := eventsRoot.ReadFile(name)
		if err != nil {
			_ = eventsRoot.Close()
			s.mu.Unlock()
			return 0, err
		}
		var rec SpooledAuditRecord
		if err := json.Unmarshal(raw, &rec); err != nil || len(rec.Payload) == 0 || !contracts.IsLowerUUIDv4(rec.EventID) {
			quarantineFiles = append(quarantineFiles, name)
			continue
		}
		if hasVerifiedActor {
			recActor, _ := rec.Payload["actor_id"].(string)
			if isPlaceholderActorID(recActor) {
				if err := rebindPlaceholderActorRecord(&rec, authActor); err != nil {
					quarantineFiles = append(quarantineFiles, name)
					continue
				}
			} else if strings.TrimSpace(recActor) != authActor {
				quarantineFiles = append(quarantineFiles, name)
				continue
			}
		}
		records = append(records, rec)
		selectedFiles = append(selectedFiles, name)
	}
	_ = eventsRoot.Close()
	for _, name := range quarantineFiles {
		_ = s.quarantineEventFileLocked(name)
	}
	producerID := s.producerID
	s.mu.Unlock()

	if len(records) == 0 {
		return 0, nil
	}

	batchID := strings.ToLower(uuid.NewString())
	wireEvents := make([]contracts.AuditV1WireEvent, 0, len(records))
	expectedAck := make([]contracts.AuditV1AckEvent, 0, len(records))
	for _, rec := range records {
		wireEvents = append(wireEvents, contracts.AuditV1WireEvent{
			EventID:     rec.EventID,
			PayloadHash: rec.PayloadHash,
			Payload:     rec.Payload,
		})
		expectedAck = append(expectedAck, contracts.AuditV1AckEvent{
			EventID:     rec.EventID,
			PayloadHash: rec.PayloadHash,
		})
	}

	reqBody, err := json.Marshal(map[string]any{
		"version":     contracts.AuditV1Version,
		"producer_id": producerID,
		"batch_id":    batchID,
		"events":      wireEvents,
	})
	if err != nil {
		return 0, err
	}

	hc, err := hubclient.New(controlPlaneURL, token, httpClient)
	if err != nil {
		return 0, fmt.Errorf("audit.v1 upload failed: %w", err)
	}
	statusCode, respBytes, err := hc.PostAuditV1BatchRaw(ctx, reqBody)
	if err != nil {
		return 0, fmt.Errorf("audit.v1 upload failed: %w", err)
	}
	if statusCode != http.StatusOK {
		detail := extractSanitizedAuditErrorDetail(respBytes)
		if detail != "" {
			return 0, fmt.Errorf("audit.v1 batch rejected with HTTP %d (producer_id=%s, detail=%q)", statusCode, producerID, detail)
		}
		return 0, fmt.Errorf("audit.v1 batch rejected with HTTP %d (producer_id=%s)", statusCode, producerID)
	}
	if err := contracts.ValidateAuditV1Ack(respBytes, producerID, batchID, expectedAck); err != nil {
		return 0, fmt.Errorf("invalid audit.v1 acknowledgement (retaining batch): %w", err)
	}

	// Удалять подтвержденные файлы из буфера только после точного полного совпадения.
	s.mu.Lock()
	if rmRoot, err := os.OpenRoot(s.eventsDir); err == nil {
		for _, name := range selectedFiles {
			_ = rmRoot.Remove(name)
		}
		_ = rmRoot.Close()
	}
	syncDir(s.eventsDir)
	s.mu.Unlock()
	return len(selectedFiles), nil
}

func writeFileDurableInDir(dir, name string, data []byte, perm os.FileMode) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	tmpName := ".tmp-" + uuid.NewString()
	tmp, err := root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	cleanup := func() {
		_ = tmp.Close()
		_ = root.Remove(tmpName)
	}
	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if n, err := tmp.Write(data); err != nil || n != len(data) {
		cleanup()
		if err != nil {
			return err
		}
		return io.ErrShortWrite
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = root.Remove(tmpName)
		return err
	}
	if err := root.Rename(tmpName, name); err != nil {
		_ = root.Remove(tmpName)
		return err
	}
	syncDir(dir)
	return nil
}

func removeFileInDir(dir, name string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.Remove(name)
}

func writeFileDurable(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if n, err := tmp.Write(data); err != nil || n != len(data) {
		cleanup()
		if err != nil {
			return err
		}
		return io.ErrShortWrite
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	syncDir(dir)
	return nil
}

func syncDir(dir string) {
	if f, err := os.Open(dir); err == nil {
		_ = f.Sync()
		_ = f.Close()
	}
}

func (s *AuditSpool) quarantineEventFileLocked(name string) error {
	if strings.TrimSpace(s.quarantineDir) == "" {
		return nil
	}
	if err := os.MkdirAll(s.quarantineDir, 0o700); err != nil {
		return err
	}
	_ = os.Chmod(s.quarantineDir, 0o700)
	src := filepath.Join(s.eventsDir, name)
	dst := filepath.Join(s.quarantineDir, name)
	if err := os.Rename(src, dst); err != nil {
		raw, rErr := os.ReadFile(src)
		if rErr != nil {
			return rErr
		}
		if wErr := writeFileDurableInDir(s.quarantineDir, name, raw, 0o600); wErr != nil {
			return wErr
		}
		_ = removeFileInDir(s.eventsDir, name)
	} else {
		_ = os.Chmod(dst, 0o600)
	}
	syncDir(s.quarantineDir)
	syncDir(s.eventsDir)
	return nil
}

func rebindPlaceholderActorRecord(rec *SpooledAuditRecord, authActorID string) error {
	if rec == nil || len(rec.Payload) == 0 {
		return errors.New("empty audit spool record")
	}
	occRaw, _ := rec.Payload["occurred_at"].(string)
	occAt, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(occRaw))
	if err != nil {
		return fmt.Errorf("parse occurred_at: %w", err)
	}
	var durMS int64
	switch v := rec.Payload["duration_ms"].(type) {
	case float64:
		durMS = int64(v)
	case int64:
		durMS = v
	case json.Number:
		if n, nErr := v.Int64(); nErr == nil {
			durMS = n
		}
	}
	if durMS < 0 {
		durMS = 0
	}
	strField := func(key string) string {
		v, _ := rec.Payload[key].(string)
		return v
	}
	ev := contracts.AuditEvent{
		OccurredAt:    occAt.UTC(),
		ActorID:       authActorID,
		AgentKind:     strField("agent_kind"),
		SessionID:     strField("session_id"),
		Phase:         contracts.SDDPhase(strField("phase")),
		HookEvent:     strField("hook_event"),
		ToolName:      strField("tool_name"),
		Decision:      strField("decision"),
		Reason:        strField("reason"),
		FilePath:      strField("file_path"),
		FileSHA256:    strField("file_sha256"),
		CommandSHA256: strField("command_sha256"),
		DurationMS:    durMS,
	}
	payloadMap, err := contracts.CanonicalAuditPayloadMap(ev)
	if err != nil {
		return err
	}
	_, hashHex, err := contracts.CanonicalAuditPayloadBytes(ev)
	if err != nil {
		return err
	}
	rec.Payload = payloadMap
	rec.PayloadHash = hashHex
	return nil
}

func extractSanitizedAuditErrorDetail(respBytes []byte) string {
	if len(respBytes) == 0 {
		return ""
	}
	var payload struct {
		Detail string `json:"detail"`
		Title  string `json:"title"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(respBytes, &payload); err != nil {
		return ""
	}
	msg := strings.TrimSpace(payload.Detail)
	if msg == "" {
		msg = strings.TrimSpace(payload.Error)
	}
	if msg == "" {
		msg = strings.TrimSpace(payload.Title)
	}
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return msg
}
