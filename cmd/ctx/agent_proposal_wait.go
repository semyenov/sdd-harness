package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type AgentProposalWaitCmd struct {
	ID      string        `arg:"" help:"Идентификатор предложения"`
	Timeout time.Duration `default:"10m" help:"Максимальное время ожидания решения (0 -- ждать без ограничения)"`
	JSON    bool          `name:"json" help:"Вывести итоговое состояние предложения в формате JSON"`
}

func isProposalTerminalStatus(status contracts.ProposalStatus) bool {
	return status == contracts.ProposalApproved || status == contracts.ProposalRejected
}

func renderProposalWaitOutcome(cli *CLI, client *ctxclient.Client, rec *store.ProposalRecord, asJSON bool) error {
	propURL, _ := buildPageURL(client.BaseURL, "/proposals/"+url.PathEscape(rec.ID))
	if asJSON {
		raw, err := json.MarshalIndent(proposalCLIOutput{
			ProposalRecord: rec,
			URL:            propURL,
		}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
	}
	if rec.Status == contracts.ProposalRejected {
		reason := strings.TrimSpace(rec.Reason)
		if reason == "" {
			reason = "причина не указана"
		}
		return fmt.Errorf("предложение %s отклонено: %s", rec.ID, reason)
	}
	if !asJSON {
		fmt.Fprintf(cli.stdout(), "Предложение %s утверждено: %s\n", rec.ID, rec.Title)
		if propURL != "" {
			fmt.Fprintf(cli.stdout(), "Ссылка: %s\n", propURL)
		}
	}
	return nil
}

func (c *AgentProposalWaitCmd) Run(cli *CLI) error {
	id := strings.TrimSpace(c.ID)
	if id == "" {
		return errors.New("идентификатор предложения не должен быть пустым")
	}
	if c.Timeout < 0 {
		return errors.New("флаг --timeout не может быть отрицательным")
	}

	client := cli.client()
	sigCtx, stopSig := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSig()
	var waitCtx context.Context
	var cancel context.CancelFunc
	if c.Timeout == 0 {
		waitCtx, cancel = context.WithCancel(sigCtx)
	} else {
		waitCtx, cancel = context.WithTimeout(sigCtx, c.Timeout)
	}
	defer cancel()

	// 1. Быстрая проверка: предложение уже может быть в терминальном статусе.
	rec, err := client.GetProposal(waitCtx, id)
	if err != nil {
		return err
	}
	if isProposalTerminalStatus(rec.Status) {
		return renderProposalWaitOutcome(cli, client, rec, c.JSON)
	}

	var (
		mu          sync.Mutex
		resolved    *store.ProposalRecord
		terminalErr error
	)
	checkTerminal := func() {
		for range 3 {
			if waitCtx.Err() != nil {
				return
			}
			checkCtx, checkCancel := context.WithTimeout(waitCtx, 5*time.Second)
			curr, err := client.GetProposal(checkCtx, id)
			checkCancel()
			if err == nil {
				if isProposalTerminalStatus(curr.Status) {
					mu.Lock()
					if resolved == nil {
						cp := *curr
						resolved = &cp
					}
					mu.Unlock()
					cancel()
				}
				return
			}
			if ctxclient.IsStatus(err, 401) || ctxclient.IsStatus(err, 403) || ctxclient.IsStatus(err, 404) {
				mu.Lock()
				if terminalErr == nil {
					terminalErr = err
				}
				mu.Unlock()
				cancel()
				return
			}
			timer := time.NewTimer(200 * time.Millisecond)
			select {
			case <-waitCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}

	// Периодический fallback-опрос на случай пропущенного SSE-события.
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-waitCtx.Done():
				return
			case <-ticker.C:
				checkTerminal()
			}
		}
	}()

	// 2. Слушаем SSE-события Control Plane.
	client.StreamEvents(waitCtx, ctxclient.SSEOptions{
		InitialBackoff: 150 * time.Millisecond,
		MaxBackoff:     2 * time.Second,
		OnState: func(st ctxclient.SSEState, stErr error) {
			if st == ctxclient.SSEConnected {
				checkTerminal()
			} else if st == ctxclient.SSEDisconnected && stErr != nil {
				mu.Lock()
				if terminalErr == nil {
					terminalErr = stErr
				}
				mu.Unlock()
				cancel()
			}
		},
		OnEvent: func(ev contracts.Event) {
			if (ev.Kind == contracts.EventProposalApproved || ev.Kind == contracts.EventProposalRejected) &&
				strings.EqualFold(strings.TrimSpace(ev.EntityID), id) {
				checkTerminal()
			}
		},
	})
	<-pollDone

	mu.Lock()
	res := resolved
	tErr := terminalErr
	mu.Unlock()
	if res != nil {
		return renderProposalWaitOutcome(cli, client, res, c.JSON)
	}
	if tErr != nil {
		return tErr
	}

	// Финальная проверка на границе таймаута.
	finalCtx, finalCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer finalCancel()
	if curr, err := client.GetProposal(finalCtx, id); err == nil && isProposalTerminalStatus(curr.Status) {
		return renderProposalWaitOutcome(cli, client, curr, c.JSON)
	}
	if c.Timeout == 0 {
		return fmt.Errorf("ожидание решения по предложению %s прервано", id)
	}
	return fmt.Errorf("таймаут ожидания решения по предложению %s (%s)", id, c.Timeout)
}
