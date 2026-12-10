package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// AgentCheckpointCmd объединяет команды автоматической сборки и публикации страниц чекпоинтов (/pages/{id}).
type AgentCheckpointCmd struct {
	Create AgentCheckpointCreateCmd `cmd:"" help:"Собрать все документы OpenSpec без обрезки и опубликовать страницу чекпоинта (/pages/{id})"`
}

// AgentCheckpointCreateCmd публикует CHECKPOINT 1 (plan) или CHECKPOINT 2 (review) и опционально ждет ответа по SSE.
type AgentCheckpointCreateCmd struct {
	Stage         string        `required:"" help:"Этап чекпоинта: plan (CHECKPOINT 1) или review (CHECKPOINT 2)"`
	Change        string        `help:"Имя изменения OpenSpec (по умолчанию определяется автоматически)"`
	Dir           string        `default:"." help:"Каталог worktree"`
	Title         string        `help:"Переопределить заголовок страницы"`
	Subtitle      string        `help:"Переопределить подзаголовок страницы"`
	To            string        `help:"Необязательный ID адресата"`
	Gate          string        `default:"L2" help:"Уровень гейта: L1, L2 или L3"`
	Audience      string        `default:"team" help:"Аудитория: team или restricted"`
	TaskID        string        `name:"task-id" help:"Необязательный UUID командной задачи (если пусто, берется из .ctx/session.json)"`
	ChecksSummary string        `name:"checks-summary" help:"Краткая сводка результатов верификации (для --stage review)"`
	Key           string        `help:"Необязательный явный ключ идемпотентности"`
	Wait          bool          `help:"Сразу дождаться ответа человека по SSE (recovery.v1)"`
	Timeout       time.Duration `default:"2h" aliases:"wait-timeout" help:"Максимальное время ожидания при --wait (0 -- без ограничения; алиас --wait-timeout)"`
	JSON          bool          `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *AgentCheckpointCreateCmd) Run(cli *CLI) error {
	stage := strings.ToLower(strings.TrimSpace(c.Stage))
	if stage != ctxclient.CheckpointStagePlan && stage != ctxclient.CheckpointStageReview {
		return fmt.Errorf("некорректный --stage %q: допустимы plan или review", c.Stage)
	}
	gate := strings.ToUpper(strings.TrimSpace(c.Gate))
	if gate == "" {
		gate = store.GateLevelL2
	}
	if gate != store.GateLevelL1 && gate != store.GateLevelL2 && gate != store.GateLevelL3 {
		return fmt.Errorf("некорректный --gate %q: допустимы L1, L2 или L3", c.Gate)
	}
	audience := strings.ToLower(strings.TrimSpace(c.Audience))
	if audience == "" {
		audience = "team"
	}
	if audience != "team" && audience != "restricted" {
		return fmt.Errorf("некорректный --audience %q: допустимы team или restricted", c.Audience)
	}
	if c.Timeout < 0 {
		return errors.New("флаг --timeout не может быть отрицательным")
	}

	taskID := ""
	if c.TaskID != "" {
		parsed, pErr := uuid.Parse(strings.TrimSpace(c.TaskID))
		if pErr != nil {
			return fmt.Errorf("некорректный --task-id %q: %w", c.TaskID, pErr)
		}
		taskID = parsed.String()
	}

	client := cli.clientForDir(c.Dir)
	res, err := ctxclient.PublishCheckpoint(context.Background(), client, ctxclient.CheckpointBuildOptions{
		WorktreeDir:      c.Dir,
		Change:           c.Change,
		Stage:            stage,
		Title:            c.Title,
		Subtitle:         c.Subtitle,
		RecipientActorID: c.To,
		GateLevel:        gate,
		Audience:         audience,
		TaskID:           taskID,
		ChecksSummary:    c.ChecksSummary,
		IdempotencyKey:   c.Key,
	})
	if err != nil {
		return err
	}
	_ = ctxclient.SyncWorktreeLeaseState(context.Background(), client, c.Dir, ctxclient.LeaseSyncOptions{
		Change:          res.Change,
		TaskID:          taskID,
		State:           "waiting_human",
		WaitingPageID:   res.ID,
		ActivitySummary: "waiting on checkpoint " + res.Stage,
	})

	if !c.Wait {
		if c.JSON {
			raw, err := json.MarshalIndent(res, "", "  ")
			if err != nil {
				return err
			}
			fmt.Fprintln(cli.stdout(), string(raw))
			return nil
		}
		fmt.Fprintf(cli.stdout(), "Чекпоинт опубликован (%s / %s): %s\n", res.Stage, res.Change, res.ID)
		fmt.Fprintf(cli.stdout(), "URL:        %s\n", res.PageURL)
		fmt.Fprintf(cli.stdout(), "Gate/Key:   %s | %s\n", res.GateLevel, res.IdempotencyKey)
		if res.SnapshotSHA256 != "" {
			fmt.Fprintf(cli.stdout(), "Snapshot:   %s\n", res.SnapshotSHA256)
		}
		fmt.Fprintf(cli.stdout(), "Документы (%d): %s\n", len(res.IncludedFiles), strings.Join(res.IncludedFiles, ", "))
		if strings.TrimSpace(res.ID) != "" {
			fmt.Fprintf(cli.stdout(), "Next:       ctx agent page wait --id %s --timeout 2h\n", res.ID)
		}
		return nil
	}

	if !c.JSON {
		fmt.Fprintf(cli.stderr(), "Чекпоинт опубликован: %s (ожидание ответа...)\n", res.PageURL)
	}

	env, waitErr := waitActionPageWithClient(client, res.ID, c.Timeout)
	if waitErr != nil {
		if c.JSON {
			out := struct {
				*ctxclient.CheckpointPublishResult
				Error string `json:"error"`
			}{
				CheckpointPublishResult: res,
				Error:                   waitErr.Error(),
			}
			if raw, mErr := json.MarshalIndent(out, "", "  "); mErr == nil {
				fmt.Fprintln(cli.stdout(), string(raw))
			}
		}
		return waitErr
	}
	res.Status = env.Page.Status
	res.Page = env.Page

	if c.JSON {
		out := struct {
			*ctxclient.CheckpointPublishResult
			Response *store.ActionPageResponse `json:"response,omitempty"`
		}{
			CheckpointPublishResult: res,
			Response:                env.Page.Response,
		}
		raw, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}

	fmt.Fprintf(cli.stdout(), "Чекпоинт завершен (%s / %s): %s\n", res.Stage, res.Change, res.PageURL)
	fmt.Fprintf(cli.stdout(), "Статус: %s\n", env.Page.Status)
	if env.Page.Response != nil {
		fmt.Fprintf(cli.stdout(), "Выбор:  %s\n", strings.Join(env.Page.Response.SelectedIDs, ", "))
		if strings.TrimSpace(env.Page.Response.Comment) != "" {
			fmt.Fprintf(cli.stdout(), "Комментарий: %s\n", strings.TrimSpace(env.Page.Response.Comment))
		}
		if strings.TrimSpace(env.Page.Response.ActorID) != "" {
			fmt.Fprintf(cli.stdout(), "Ответил: %s\n", env.Page.Response.ActorID)
		}
	}
	return nil
}

func waitActionPageWithClient(client *ctxclient.Client, pageID string, timeout time.Duration) (actionPageEnvelope, error) {
	id, err := uuid.Parse(strings.TrimSpace(pageID))
	if err != nil {
		return actionPageEnvelope{}, fmt.Errorf("некорректный UUID страницы: %w", err)
	}
	if timeout < 0 {
		return actionPageEnvelope{}, errors.New("флаг --timeout не может быть отрицательным")
	}

	sigCtx, stopSig := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSig()
	var waitCtx context.Context
	var cancel context.CancelFunc
	if timeout == 0 {
		waitCtx, cancel = context.WithCancel(sigCtx)
	} else {
		waitCtx, cancel = context.WithTimeout(sigCtx, timeout)
	}
	defer cancel()

	// 1. Быстрая проверка: страница могла быть уже отвечена или закрыта до старта ожидания.
	env, err := fetchActionPageEnvelope(waitCtx, client, id.String())
	if err != nil {
		return actionPageEnvelope{}, err
	}
	if isActionPageTerminalStatus(env.Page.Status) {
		return env, nil
	}

	var (
		mu          sync.Mutex
		answered    *actionPageEnvelope
		terminalErr error
	)
	checkAnswered := func() {
		for range 3 {
			if waitCtx.Err() != nil {
				return
			}
			checkCtx, checkCancel := context.WithTimeout(waitCtx, 5*time.Second)
			curr, err := fetchActionPageEnvelope(checkCtx, client, id.String())
			checkCancel()
			if err == nil {
				if isActionPageTerminalStatus(curr.Page.Status) {
					mu.Lock()
					if answered == nil {
						cp := curr
						answered = &cp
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
				checkAnswered()
			}
		}
	}()

	client.StreamEvents(waitCtx, ctxclient.SSEOptions{
		InitialBackoff: 150 * time.Millisecond,
		MaxBackoff:     2 * time.Second,
		OnState: func(st ctxclient.SSEState, stErr error) {
			if st == ctxclient.SSEConnected {
				checkAnswered()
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
			if ev.Kind == contracts.EventActionPageResponded && strings.EqualFold(strings.TrimSpace(ev.EntityID), id.String()) {
				checkAnswered()
			}
		},
	})
	<-pollDone

	mu.Lock()
	res := answered
	tErr := terminalErr
	mu.Unlock()
	if res != nil {
		return *res, nil
	}
	if tErr != nil {
		return actionPageEnvelope{}, tErr
	}

	finalCtx, finalCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer finalCancel()
	if curr, err := fetchActionPageEnvelope(finalCtx, client, id.String()); err == nil && isActionPageTerminalStatus(curr.Page.Status) {
		return curr, nil
	}
	if timeout == 0 {
		return actionPageEnvelope{}, fmt.Errorf("ожидание ответа по странице %s прервано", id.String())
	}
	return actionPageEnvelope{}, fmt.Errorf("таймаут ожидания ответа по странице %s (%s)", id.String(), timeout)
}

func runAgentDiff(cli *CLI, c *AgentDiffCmd) error {
	modeCount := 0
	if c.Stat {
		modeCount++
	}
	if c.SHAOnly {
		modeCount++
	}
	if c.JSON {
		modeCount++
	}
	if modeCount > 1 {
		return errors.New("флаги --stat, --sha-only и --json взаимоисключающие; укажите не более одного")
	}

	if modeCount == 0 {
		if c.Base != "" {
			if _, err := ctxclient.ValidateGitBaseRef(context.Background(), c.Dir, c.Base); err != nil {
				return err
			}
		}
		out, err := ctxclient.CleanReviewDiff(context.Background(), c.Dir, c.Base)
		if err != nil {
			return err
		}
		if strings.TrimSpace(out) == "" {
			fmt.Fprintln(cli.stdout(), "Изменений в diff нет.")
			return nil
		}
		fmt.Fprint(cli.stdout(), out)
		return nil
	}

	report, err := ctxclient.BuildReviewDiffReport(context.Background(), c.Dir, c.Base)
	if err != nil {
		return err
	}

	if c.JSON {
		raw, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}

	if c.SHAOnly {
		if report.SnapshotSHA256 != "" {
			fmt.Fprintln(cli.stdout(), report.SnapshotSHA256)
		}
		return nil
	}

	// --stat
	if !report.HasChanges {
		fmt.Fprintln(cli.stdout(), "Изменений в diff нет.")
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Измененные файлы (%d, branch=%s, base=%s):\n", report.ChangedCount, report.Branch, ctxclient.FormatRefDisplay(report.BaseRef))
	for _, f := range report.Files {
		fmt.Fprintf(cli.stdout(), "  %-2s %s\n", f.Status, f.Path)
	}
	if report.ShortSnapshotSHA != "" {
		fmt.Fprintf(cli.stdout(), "\n# Review snapshot: %s\n", report.ShortSnapshotSHA)
	}
	return nil
}
