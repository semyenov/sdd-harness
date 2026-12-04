package ctxclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/tmaxmax/go-sse"
)

// SSEState отслеживает жизненный цикл подключения потока событий реального времени.
type SSEState string

const (
	SSEDisconnected SSEState = "disconnected"
	SSEConnecting   SSEState = "connecting"
	SSEConnected    SSEState = "connected"
	SSEReconnecting SSEState = "reconnecting"
)

// SSEOptions настраивает переподключение и обработчики StreamEvents.
type SSEOptions struct {
	Since          int64
	InitialBackoff time.Duration
	MaxBackoff     time.Duration
	OnEvent        func(contracts.Event)
	OnState        func(SSEState, error)
}

// ListEventsOnce загружает накопленные события из GET /api/v1/events?since=<n>&once=true.
func (c *Client) ListEventsOnce(ctx context.Context, since int64) ([]contracts.Event, error) {
	url := fmt.Sprintf("%s/api/v1/events?since=%d&once=true", strings.TrimRight(c.BaseURL, "/"), since)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Recovery-Version", "recovery.v1")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if since > 0 {
		req.Header.Set("Last-Event-ID", strconv.FormatInt(since, 10))
		req.Header.Set("Stream-Epoch", "e1")
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, &APIError{StatusCode: resp.StatusCode, Body: resp.Status}
	}

	var events []contracts.Event
	readCfg := &sse.ReadConfig{MaxEventSize: 2 << 20}
	for ev, err := range sse.Read(resp.Body, readCfg) {
		if err != nil {
			return events, err
		}
		var ce contracts.Event
		if err := json.Unmarshal([]byte(ev.Data), &ce); err != nil {
			continue
		}
		events = append(events, ce)
	}
	return events, nil
}

// StreamEvents поддерживает постоянное SSE-соединение с GET /api/v1/events с
// воспроизведением по Last-Event-ID и экспоненциальным backoff до отмены ctx.
func (c *Client) StreamEvents(ctx context.Context, opts SSEOptions) {
	backoff := opts.InitialBackoff
	if backoff <= 0 {
		backoff = time.Second
	}
	maxBackoff := opts.MaxBackoff
	if maxBackoff <= 0 {
		maxBackoff = 15 * time.Second
	}
	lastSeq := opts.Since
	firstAttempt := true

	notifyState := func(st SSEState, err error) {
		if opts.OnState != nil {
			opts.OnState(st, err)
		}
	}

	for {
		if ctx.Err() != nil {
			notifyState(SSEDisconnected, nil)
			return
		}
		if firstAttempt {
			notifyState(SSEConnecting, nil)
			firstAttempt = false
		} else {
			notifyState(SSEReconnecting, nil)
		}

		err := c.streamOnce(ctx, &lastSeq, func() {
			backoff = opts.InitialBackoff
			if backoff <= 0 {
				backoff = time.Second
			}
			notifyState(SSEConnected, nil)
		}, func(ev contracts.Event) {
			if opts.OnEvent != nil {
				opts.OnEvent(ev)
			}
		})

		if ctx.Err() != nil {
			notifyState(SSEDisconnected, nil)
			return
		}
		notifyState(SSEReconnecting, err)

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			notifyState(SSEDisconnected, nil)
			return
		case <-timer.C:
		}
		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func (c *Client) streamOnce(ctx context.Context, lastSeq *int64, onConnected func(), onEvent func(contracts.Event)) error {
	endpoint := strings.TrimRight(c.BaseURL, "/") + "/api/v1/events"
	if *lastSeq == 0 {
		endpoint += "?since=0"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Recovery-Version", "recovery.v1")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if *lastSeq > 0 {
		req.Header.Set("Last-Event-ID", strconv.FormatInt(*lastSeq, 10))
		req.Header.Set("Stream-Epoch", "e1")
	}

	sseClient := &http.Client{Timeout: 0}
	if c.HTTP != nil && c.HTTP.Transport != nil {
		sseClient.Transport = c.HTTP.Transport
	}
	resp, err := sseClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &APIError{StatusCode: resp.StatusCode, Body: resp.Status}
	}
	if onConnected != nil {
		onConnected()
	}

	readCfg := &sse.ReadConfig{MaxEventSize: 2 << 20}
	for ev, err := range sse.Read(resp.Body, readCfg) {
		if err != nil {
			return err
		}
		var ce contracts.Event
		if err := json.Unmarshal([]byte(ev.Data), &ce); err != nil {
			continue
		}
		if ce.Seq <= *lastSeq {
			continue
		}
		*lastSeq = ce.Seq
		if onEvent != nil {
			onEvent(ce)
		}
	}
	return nil
}
