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
