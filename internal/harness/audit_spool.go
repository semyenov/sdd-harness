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
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

// SpooledAuditRecord is one durable redacted record awaiting exact audit.v1 acknowledgement.
type SpooledAuditRecord struct {
	EventID     string         `json:"event_id"`
	PayloadHash string         `json:"payload_hash"`
	Payload     map[string]any `json:"payload"`
	EnqueuedAt  time.Time      `json:"enqueued_at"`
}

// PendingActionMarker records a durable pre-action intent before a post-action-audited operation executes.
type PendingActionMarker struct {
	ActionID     string             `json:"action_id"`
	SessionID    string             `json:"session_id"`
	WorktreeRoot string             `json:"worktree_root"`
	ActorID      string             `json:"actor_id"`
	AgentKind    string             `json:"agent_kind"`
	Phase        contracts.SDDPhase `json:"phase"`
	ToolName     string             `json:"tool_name,omitempty"`
	HookEvent    string             `json:"hook_event"`
	CreatedAt    time.Time          `json:"created_at"`
}

// AuditSpool manages the access-restricted durable audit spool, producer identity,
// pending-action markers, and fail-closed session/global gap state on disk.
type AuditSpool struct {
	mu              sync.Mutex
	rootDir         string
	eventsDir       string
	markersDir      string
	producerPath    string
	producerID      string
	blockedSessions map[string]string // sessionID -> sanitized reason
	globalBlocked   bool
	globalReason    string
}

// OpenAuditSpool initializes or reloads a durable audit spool on stateDir (0700).
// If producerID is provided it is persisted/verified; otherwise a stable UUIDv4 is loaded or generated.
// It scans unresolved pending-action markers immediately so startup is fail-closed.
func OpenAuditSpool(stateDir, configuredProducerID string) (*AuditSpool, error) {
	if strings.TrimSpace(stateDir) == "" {
		return nil, errors.New("audit spool stateDir is required")
	}
	root := filepath.Join(stateDir, "audit_spool")
	eventsDir := filepath.Join(root, "events")
	markersDir := filepath.Join(root, "markers")
	for _, dir := range []string{root, eventsDir, markersDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create audit spool dir: %w", err)
		}
		_ = os.Chmod(dir, 0o700)
	}

	sp := &AuditSpool{
		rootDir:         root,
		eventsDir:       eventsDir,
		markersDir:      markersDir,
		producerPath:    filepath.Join(root, "producer_id"),
		blockedSessions: make(map[string]string),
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

// ProducerID returns the stable UUIDv4 producer identity for this spool.
func (s *AuditSpool) ProducerID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.producerID
}

// ScanUnresolvedMarkers inspects marker storage before accepting gated actions or admissions.
// Any unresolved marker blocks its session; unreadable/corrupt marker storage blocks all sessions.
func (s *AuditSpool) ScanUnresolvedMarkers() {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.markersDir)
	if err != nil {
		s.globalBlocked = true
		s.globalReason = "audit marker storage unreadable at startup; fail-closed until storage is restored and reconciled"
		return
	}
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.markersDir, ent.Name()))
		if err != nil {
			s.globalBlocked = true
			s.globalReason = "unresolved audit marker unreadable; all sessions blocked until reconciled"
			return
		}
		var m PendingActionMarker
		if err := json.Unmarshal(raw, &m); err != nil || strings.TrimSpace(m.SessionID) == "" {
			s.globalBlocked = true
			s.globalReason = "corrupt unresolved audit marker; all sessions blocked until reconciled"
			return
		}
		s.blockedSessions[m.SessionID] = fmt.Sprintf("unresolved pre-action audit marker %s requires operator reconciliation", m.ActionID)
	}
}

// CheckGateBlocked reports whether gated actions or admissions must be denied due to audit gaps.
func (s *AuditSpool) CheckGateBlocked(sessionID string) (bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.globalBlocked {
		return true, s.globalReason
	}
	if reason, ok := s.blockedSessions[sessionID]; ok {
		return true, reason
	}
	return false, ""
}

// MarkSessionBlocked records an in-memory and durable audit gap when post-action spooling fails.
func (s *AuditSpool) MarkSessionBlocked(sessionID, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(sessionID) == "" {
		s.globalBlocked = true
		s.globalReason = reason
		return
	}
	s.blockedSessions[sessionID] = reason
}

// WritePendingMarker durably persists and fsyncs a pre-action marker before a gated action executes.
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
	path := filepath.Join(s.markersDir, m.ActionID+".json")
	if err := writeFileDurable(path, append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("persist pre-action audit marker: %w", err)
	}
	return nil
}

// EnqueueEvent durably appends one redacted audit event with a stable UUIDv4 event_id
// and verified canonical RFC 8785 payload hash.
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
	if err := writeFileDurable(filepath.Join(s.eventsDir, filename), append(raw, '\n'), 0o600); err != nil {
		return nil, fmt.Errorf("persist audit spool record: %w", err)
	}
	return rec, nil
}

// ResolvePendingMarker durably spools the final audit event FIRST and removes the marker ONLY
// after the audit event is durable on disk.
func (s *AuditSpool) ResolvePendingMarker(actionID string, finalEvent contracts.AuditEvent) (*SpooledAuditRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, err := s.enqueueLocked(finalEvent)
	if err != nil {
		// Leave marker unresolved and block session fail-closed.
		if finalEvent.SessionID != "" {
			s.blockedSessions[finalEvent.SessionID] = "post-action audit failed; action completed without durable audit; operator reconciliation required"
		}
		return nil, err
	}
	if actionID != "" {
		markerPath := filepath.Join(s.markersDir, actionID+".json")
		if rmErr := os.Remove(markerPath); rmErr != nil && !os.IsNotExist(rmErr) {
			return rec, rmErr
		}
		syncDir(s.markersDir)
	}
	return rec, nil
}

// ReconcileAuditGap records an explicit operator audit-gap reconciliation event, clears any
// resolved markers for the session, and lifts the session's fail-closed block.
func (s *AuditSpool) ReconcileAuditGap(sessionID, operatorID, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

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
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		p := filepath.Join(s.markersDir, ent.Name())
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var m PendingActionMarker
		if json.Unmarshal(raw, &m) == nil && (sessionID == "" || m.SessionID == sessionID) {
			_ = os.Remove(p)
		}
	}
	syncDir(s.markersDir)
	if sessionID == "" {
		s.blockedSessions = make(map[string]string)
		s.globalBlocked = false
		s.globalReason = ""
	} else {
		delete(s.blockedSessions, sessionID)
		if len(s.blockedSessions) == 0 {
			s.globalBlocked = false
			s.globalReason = ""
		}
	}
	return nil
}

// PendingCount returns the number of spooled audit events awaiting exact acknowledgement.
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

// UnresolvedMarkers returns all currently unresolved pre-action markers on disk.
func (s *AuditSpool) UnresolvedMarkers() ([]PendingActionMarker, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.markersDir)
	if err != nil {
		return nil, err
	}
	var out []PendingActionMarker
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.markersDir, ent.Name()))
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

// FlushOnce reads up to maxBatch spooled records, submits them as an audit.v1 batch,
// validates the exact committed acknowledgement, and deletes spooled files ONLY on complete match.
func (s *AuditSpool) FlushOnce(ctx context.Context, httpClient *http.Client, controlPlaneURL, token string, maxBatch int) (int, error) {
	if strings.TrimSpace(controlPlaneURL) == "" {
		return 0, nil
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	if maxBatch <= 0 {
		maxBatch = 20
	}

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

	var records []SpooledAuditRecord
	var selectedFiles []string
	for _, name := range files {
		raw, err := os.ReadFile(filepath.Join(s.eventsDir, name))
		if err != nil {
			s.mu.Unlock()
			return 0, err
		}
		var rec SpooledAuditRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			s.mu.Unlock()
			return 0, fmt.Errorf("corrupt spool record %s: %w", name, err)
		}
		records = append(records, rec)
		selectedFiles = append(selectedFiles, name)
	}
	producerID := s.producerID
	s.mu.Unlock()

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

	endpoint := strings.TrimRight(controlPlaneURL, "/") + "/api/v1/audit/batch"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("audit.v1 upload failed: %w", err)
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return 0, fmt.Errorf("read audit.v1 acknowledgement: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("audit.v1 batch rejected with HTTP %d", resp.StatusCode)
	}
	if err := contracts.ValidateAuditV1Ack(respBytes, producerID, batchID, expectedAck); err != nil {
		return 0, fmt.Errorf("invalid audit.v1 acknowledgement (retaining batch): %w", err)
	}

	// Only after exact complete match, remove acknowledged files from spool.
	s.mu.Lock()
	for _, name := range selectedFiles {
		_ = os.Remove(filepath.Join(s.eventsDir, name))
	}
	syncDir(s.eventsDir)
	s.mu.Unlock()
	return len(selectedFiles), nil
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
