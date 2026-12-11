package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type AgentMailCmd struct {
	Send        AgentMailSendCmd        `cmd:"" aliases:"post" help:"Отправить вопрос, handoff, consult, draft_answer или L0 status_note в тред задачи"`
	DraftAnswer AgentMailDraftAnswerCmd `cmd:"" name:"draft-answer" help:"Подготовить черновик ответа (draft_answer) и создать L2 ActionPage для подписи мейнтейнером"`
	Reply       AgentMailReplyCmd       `cmd:"" help:"Ответить в тред задачи со ссылкой на родительскую реплику"`
	Inbox       AgentMailInboxCmd       `cmd:"" help:"Показать единый список входящих (вопросы, ревью, треды)"`
	Thread      AgentMailThreadCmd      `cmd:"" aliases:"list" help:"Прочитать тред переписки задачи с метками версий и untrusted_content"`
	Wait        AgentMailWaitCmd        `cmd:"" help:"Дождаться нового ответа в треде задачи (устойчиво к обрыву SSE)"`
	Subscribe   AgentMailSubscribeCmd   `cmd:"" help:"Подписаться на тред задачи"`
	Unsubscribe AgentMailUnsubscribeCmd `cmd:"" help:"Отписаться от треда задачи"`
}

type AgentMailSendCmd struct {
	TaskID     string `name:"task-id" aliases:"task" help:"UUID командной задачи (если пусто, берется из .ctx/session.json)"`
	Dir        string `default:"." help:"Каталог worktree для авто-подхвата task_id"`
	To         string `help:"ID адресата (если пусто и задан --capability, резолвится через MAINTAINERS)"`
	ToWorktree string `name:"to-worktree" help:"Ветка или логический ключ worktree целевого агента (резолвится через активные leases)"`
	ToSession  string `name:"to-session" help:"ID целевой агентской сессии (резолвится через активные leases)"`
	Capability string `help:"Имя capability OpenSpec для маршрутизации адресата"`
	Kind       string `default:"question" enum:"question,handoff,reply,status_note,consult,draft_answer" help:"Тип сообщения: question, handoff, reply, status_note, consult или draft_answer"`
	Ref        string `help:"Идентификатор требования (например R3)"`
	Version    string `help:"Версия спецификации/задачи (например v1)"`
	Parent     string `help:"UUID родительского сообщения"`
	Audience   string `default:"team" enum:"team,restricted" help:"Аудитория: team (видно команде) или restricted"`
	Key        string `help:"Ключ идемпотентности"`
	Body       string `required:"" help:"Markdown-текст сообщения"`
}

func (c *AgentMailSendCmd) Run(cli *CLI) error {
	rawTaskID := resolveWorktreeTaskID(c.TaskID, c.Dir)
	recipientActor, recipientSession, recipientWorktree, resolvedTaskID, err := resolvePeerLeaseTarget(cli, c.Dir, c.To, c.ToWorktree, c.ToSession, rawTaskID)
	if err != nil {
		return err
	}
	rawTaskID = resolvedTaskID
	if rawTaskID == "" {
		return errors.New("не указан --task-id и не найден task_id в .ctx/session.json")
	}
	taskID, err := uuid.Parse(rawTaskID)
	if err != nil {
		return fmt.Errorf("некорректный --task-id: %w", err)
	}
	payload := map[string]any{
		"parent_id":              strings.TrimSpace(c.Parent),
		"idempotency_key":        strings.TrimSpace(c.Key),
		"recipient_actor_id":     recipientActor,
		"recipient_session_id":   recipientSession,
		"recipient_worktree_key": recipientWorktree,
		"audience":               strings.TrimSpace(c.Audience),
		"kind":                   strings.TrimSpace(c.Kind),
		"requirement_ref":        strings.TrimSpace(c.Ref),
		"version_ref":            strings.TrimSpace(c.Version),
		"capability":             strings.TrimSpace(c.Capability),
		"body_markdown":          c.Body,
	}
	return postTaskMailAndPrint(cli, c.Dir, taskID.String(), payload)
}

type AgentMailReplyCmd struct {
	TaskID     string `name:"task-id" aliases:"task" help:"UUID командной задачи (если пусто, берется из .ctx/session.json)"`
	Dir        string `default:"." help:"Каталог worktree для авто-подхвата task_id"`
	Parent     string `help:"UUID родительского сообщения"`
	To         string `help:"Необязательный ID адресата"`
	ToWorktree string `name:"to-worktree" help:"Ветка или логический ключ worktree целевого агента (резолвится через активные leases)"`
	ToSession  string `name:"to-session" help:"ID целевой агентской сессии (резолвится через активные leases)"`
	Ref        string `help:"Идентификатор требования"`
	Version    string `help:"Версия спецификации/задачи"`
	Key        string `help:"Ключ идемпотентности"`
	Body       string `required:"" help:"Markdown-текст ответа"`
}

func (c *AgentMailReplyCmd) Run(cli *CLI) error {
	rawTaskID := resolveWorktreeTaskID(c.TaskID, c.Dir)
	recipientActor, recipientSession, recipientWorktree, resolvedTaskID, err := resolvePeerLeaseTarget(cli, c.Dir, c.To, c.ToWorktree, c.ToSession, rawTaskID)
	if err != nil {
		return err
	}
	rawTaskID = resolvedTaskID
	if rawTaskID == "" {
		return errors.New("не указан --task-id и не найден task_id в .ctx/session.json")
	}
	taskID, err := uuid.Parse(rawTaskID)
	if err != nil {
		return fmt.Errorf("некорректный --task-id: %w", err)
	}
	payload := map[string]any{
		"parent_id":              strings.TrimSpace(c.Parent),
		"idempotency_key":        strings.TrimSpace(c.Key),
		"recipient_actor_id":     recipientActor,
		"recipient_session_id":   recipientSession,
		"recipient_worktree_key": recipientWorktree,
		"kind":                   store.TaskMessageKindReply,
		"requirement_ref":        strings.TrimSpace(c.Ref),
		"version_ref":            strings.TrimSpace(c.Version),
		"body_markdown":          c.Body,
	}
	return postTaskMailAndPrint(cli, c.Dir, taskID.String(), payload)
}

func resolvePeerLeaseTarget(cli *CLI, dir, toActor, toWorktree, toSession, rawTaskID string) (string, string, string, string, error) {
	actorID := strings.TrimSpace(toActor)
	wantWT := strings.TrimSpace(toWorktree)
	wantSess := strings.TrimSpace(toSession)
	taskID := strings.TrimSpace(rawTaskID)
	if wantWT == "" && wantSess == "" {
		return actorID, "", "", taskID, nil
	}
	client := cli.clientForDir(dir)
	raw, err := client.DoJSON(context.Background(), "GET", "/api/v1/leases?active_only=true", nil)
	if err != nil {
		return "", "", "", "", fmt.Errorf("не удалось получить активные leases: %w", err)
	}
	var resp struct {
		Leases []store.AgentLease `json:"leases"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", "", "", "", fmt.Errorf("некорректный ответ /api/v1/leases: %w", err)
	}

	normWantWT := contracts.NormalizeWorktreeKey(wantWT)
	matchesWorktree := func(l store.AgentLease) bool {
		if wantWT == "" {
			return true
		}
		wk := contracts.SanitizeWorktreeKey(l.WorktreeKey)
		br := strings.TrimSpace(l.Branch)
		if strings.EqualFold(wk, wantWT) || (normWantWT != "" && strings.EqualFold(wk, normWantWT)) {
			return true
		}
		if br != "" && strings.EqualFold(br, wantWT) {
			return true
		}
		if normWantWT != "" && strings.HasSuffix(strings.ToLower(wk), "/"+strings.ToLower(normWantWT)) {
			return true
		}
		return false
	}

	var matched []store.AgentLease
	for _, l := range resp.Leases {
		if actorID != "" && strings.TrimSpace(l.ActorID) != actorID {
			continue
		}
		if wantSess != "" {
			if strings.TrimSpace(l.SessionID) != wantSess {
				continue
			}
			if !matchesWorktree(l) {
				continue
			}
			matched = append(matched, l)
			continue
		}
		if matchesWorktree(l) {
			matched = append(matched, l)
		}
	}
	if len(matched) == 0 {
		return "", "", "", "", fmt.Errorf("не найден активный lease для целевого агента (to=%q, to-worktree=%q, to-session=%q)", actorID, wantWT, wantSess)
	}
	if len(matched) > 1 {
		if wantSess != "" && wantWT == "" {
			return "", "", "", "", fmt.Errorf("найдено несколько активных leases (%d) для --to-session=%q; уточните --to-worktree", len(matched), wantSess)
		}
		return "", "", "", "", fmt.Errorf("найдено несколько активных leases (%d) для --to-worktree=%q; уточните --to-session", len(matched), wantWT)
	}
	target := matched[0]
	if actorID == "" {
		actorID = strings.TrimSpace(target.ActorID)
	}
	resolvedSess := contracts.SanitizeAgentSession(target.SessionID)
	resolvedWT := contracts.SanitizeWorktreeKey(target.WorktreeKey)
	if taskID == "" {
		taskID = strings.TrimSpace(target.TaskID)
	}
	return actorID, resolvedSess, resolvedWT, taskID, nil
}

type AgentMailDraftAnswerCmd struct {
	TaskID     string `name:"task" aliases:"task-id" help:"UUID командной задачи (если пусто, берется из .ctx/session.json)"`
	Dir        string `default:"." help:"Каталог worktree для авто-подхвата task_id"`
	To         string `help:"ID подписанта-человека (если пусто, резолвится через MAINTAINERS по --capability)"`
	Capability string `help:"Имя capability OpenSpec для подбора мейнтейнера-подписанта"`
	Parent     string `help:"UUID исходного вопроса в треде"`
	Ref        string `help:"Идентификатор требования (например R3)"`
	Version    string `help:"Версия спецификации/задачи"`
	Audience   string `default:"team" enum:"team,restricted" help:"Аудитория: team или restricted"`
	Key        string `help:"Ключ идемпотентности"`
	Body       string `required:"" help:"Markdown-текст черновика ответа для подписи мейнтейнером"`
}

func (c *AgentMailDraftAnswerCmd) Run(cli *CLI) error {
	rawTaskID := resolveWorktreeTaskID(c.TaskID, c.Dir)
	if rawTaskID == "" {
		return errors.New("не указан --task и не найден task_id в .ctx/session.json")
	}
	taskID, err := uuid.Parse(rawTaskID)
	if err != nil {
		return fmt.Errorf("некорректный --task: %w", err)
	}
	payload := map[string]any{
		"parent_id":          strings.TrimSpace(c.Parent),
		"idempotency_key":    strings.TrimSpace(c.Key),
		"recipient_actor_id": strings.TrimSpace(c.To),
		"audience":           strings.TrimSpace(c.Audience),
		"kind":               store.TaskMessageKindDraftAnswer,
		"requirement_ref":    strings.TrimSpace(c.Ref),
		"version_ref":        strings.TrimSpace(c.Version),
		"capability":         strings.TrimSpace(c.Capability),
		"body_markdown":      c.Body,
	}
	return postTaskMailAndPrint(cli, c.Dir, taskID.String(), payload)
}

func postTaskMailAndPrint(cli *CLI, dir, taskID string, payload map[string]any) error {
	client := cli.clientForDir(dir)
	raw, err := client.DoJSON(context.Background(), "POST", "/api/v1/tasks/"+url.PathEscape(taskID)+"/messages", payload)
	if err != nil {
		return err
	}
	var resp struct {
		Message       json.RawMessage `json:"message"`
		ThreadPath    string          `json:"thread_path"`
		MessagePath   string          `json:"message_path"`
		ActionPageID  string          `json:"action_page_id"`
		ActionPageURL string          `json:"action_page_url"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	threadURL, _ := buildPageURL(client.BaseURL, resp.ThreadPath)
	msgURL, _ := buildPageURL(client.BaseURL, resp.MessagePath)
	out := map[string]any{
		"message":      resp.Message,
		"thread_path":  resp.ThreadPath,
		"thread_url":   threadURL,
		"message_path": resp.MessagePath,
		"message_url":  msgURL,
	}
	if resp.ActionPageID != "" {
		out["action_page_id"] = resp.ActionPageID
	}
	if resp.ActionPageURL != "" {
		fullPageURL, _ := buildPageURL(client.BaseURL, resp.ActionPageURL)
		out["action_page_path"] = resp.ActionPageURL
		out["action_page_url"] = fullPageURL
	}
	return json.NewEncoder(cli.stdout()).Encode(out)
}

type AgentMailSubscribeCmd struct {
	TaskID  string `name:"task-id" aliases:"task" help:"UUID командной задачи (если пусто, берется из .ctx/session.json)"`
	Dir     string `default:"." help:"Каталог worktree для авто-подхвата task_id"`
	Address string `help:"Необязательный канонический почтовый адрес подписчика"`
}

func (c *AgentMailSubscribeCmd) Run(cli *CLI) error {
	rawTaskID := resolveWorktreeTaskID(c.TaskID, c.Dir)
	if rawTaskID == "" {
		return errors.New("не указан --task-id и не найден task_id в .ctx/session.json")
	}
	taskID, err := uuid.Parse(rawTaskID)
	if err != nil {
		return fmt.Errorf("некорректный --task-id: %w", err)
	}
	client := cli.clientForDir(c.Dir)
	sub, err := client.SubscribeTask(context.Background(), taskID.String(), c.Address, "")
	if err != nil {
		return err
	}
	return json.NewEncoder(cli.stdout()).Encode(map[string]any{
		"ok":           true,
		"subscription": sub,
	})
}

type AgentMailUnsubscribeCmd struct {
	TaskID  string `name:"task-id" aliases:"task" help:"UUID командной задачи (если пусто, берется из .ctx/session.json)"`
	Dir     string `default:"." help:"Каталог worktree для авто-подхвата task_id"`
	Address string `help:"Необязательный канонический почтовый адрес подписчика"`
}

func (c *AgentMailUnsubscribeCmd) Run(cli *CLI) error {
	rawTaskID := resolveWorktreeTaskID(c.TaskID, c.Dir)
	if rawTaskID == "" {
		return errors.New("не указан --task-id и не найден task_id в .ctx/session.json")
	}
	taskID, err := uuid.Parse(rawTaskID)
	if err != nil {
		return fmt.Errorf("некорректный --task-id: %w", err)
	}
	client := cli.clientForDir(c.Dir)
	if err := client.UnsubscribeTask(context.Background(), taskID.String(), c.Address); err != nil {
		return err
	}
	return json.NewEncoder(cli.stdout()).Encode(map[string]any{
		"ok":      true,
		"task_id": taskID.String(),
	})
}

type AgentMailInboxCmd struct {
	Scope  string `default:"mine" enum:"mine,waiting,all" help:"Раздел: mine, waiting или all"`
	Gate   string `help:"Фильтр по уровню гейта: L3, L2, L1 или L0"`
	TaskID string `name:"task-id" aliases:"task" help:"Фильтр по UUID задачи"`
	Limit  int    `default:"50" help:"Максимальное число записей"`
}

func (c *AgentMailInboxCmd) Run(cli *CLI) error {
	client := cli.client()
	q := url.Values{}
	q.Set("scope", strings.TrimSpace(c.Scope))
	if gate := strings.ToUpper(strings.TrimSpace(c.Gate)); gate != "" {
		if gate != store.GateLevelL0 && gate != store.GateLevelL1 && gate != store.GateLevelL2 && gate != store.GateLevelL3 {
			return fmt.Errorf("некорректный --gate %q: допустимы L0, L1, L2 или L3", c.Gate)
		}
		q.Set("gate", gate)
	}
	if tid := strings.TrimSpace(c.TaskID); tid != "" {
		parsed, err := uuid.Parse(tid)
		if err != nil {
			return fmt.Errorf("некорректный --task-id: %w", err)
		}
		q.Set("task_id", parsed.String())
	}
	if c.Limit > 0 {
		q.Set("limit", strconv.Itoa(c.Limit))
	}
	raw, err := client.DoJSON(context.Background(), "GET", "/api/v1/inbox?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	var resp struct {
		ActorID string `json:"actor_id"`
		Scope   string `json:"scope"`
		Items   []struct {
			ItemType         string    `json:"item_type"`
			ID               string    `json:"id"`
			TaskID           string    `json:"task_id,omitempty"`
			TaskLabel        string    `json:"task_label,omitempty"`
			Title            string    `json:"title"`
			Subtitle         string    `json:"subtitle,omitempty"`
			URLPath          string    `json:"url_path"`
			AuthorActorID    string    `json:"author_actor_id,omitempty"`
			RecipientActorID string    `json:"recipient_actor_id,omitempty"`
			Audience         string    `json:"audience"`
			Kind             string    `json:"kind,omitempty"`
			GateLevel        string    `json:"gate_level,omitempty"`
			RequirementRef   string    `json:"requirement_ref,omitempty"`
			VersionRef       string    `json:"version_ref,omitempty"`
			LatestVersion    string    `json:"latest_version,omitempty"`
			StaleVersion     bool      `json:"stale_version,omitempty"`
			MessageCount     int       `json:"message_count,omitempty"`
			Status           string    `json:"status"`
			UpdatedAt        time.Time `json:"updated_at"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	inboxURL, _ := buildPageURL(client.BaseURL, "/inbox?scope="+url.QueryEscape(resp.Scope))
	enriched := make([]map[string]any, 0, len(resp.Items))
	for _, it := range resp.Items {
		fullURL, _ := buildPageURL(client.BaseURL, it.URLPath)
		enriched = append(enriched, map[string]any{
			"item_type":          it.ItemType,
			"id":                 it.ID,
			"task_id":            it.TaskID,
			"task_label":         it.TaskLabel,
			"title":              it.Title,
			"subtitle":           it.Subtitle,
			"url_path":           it.URLPath,
			"url":                fullURL,
			"author_actor_id":    it.AuthorActorID,
			"recipient_actor_id": it.RecipientActorID,
			"audience":           it.Audience,
			"kind":               it.Kind,
			"gate_level":         it.GateLevel,
			"requirement_ref":    it.RequirementRef,
			"version_ref":        it.VersionRef,
			"latest_version":     it.LatestVersion,
			"stale_version":      it.StaleVersion,
			"message_count":      it.MessageCount,
			"status":             it.Status,
			"updated_at":         it.UpdatedAt,
		})
	}
	return json.NewEncoder(cli.stdout()).Encode(map[string]any{
		"actor_id":  resp.ActorID,
		"scope":     resp.Scope,
		"inbox_url": inboxURL,
		"items":     enriched,
	})
}

type AgentMailThreadCmd struct {
	TaskID string `name:"task-id" aliases:"task" help:"UUID командной задачи (если пусто, берется из .ctx/session.json)"`
	Dir    string `default:"." help:"Каталог worktree для авто-подхвата task_id"`
	Limit  int    `default:"100" help:"Максимальное число сообщений"`
}

type taskThreadEnvelope struct {
	TaskID        string              `json:"task_id"`
	TaskLabel     string              `json:"task_label,omitempty"`
	LatestVersion string              `json:"latest_version,omitempty"`
	ThreadPath    string              `json:"thread_path,omitempty"`
	ReviewPath    string              `json:"review_path,omitempty"`
	ReviewURL     string              `json:"review_url,omitempty"`
	ThreadURL     string              `json:"thread_url,omitempty"`
	Messages      []taskThreadMsgItem `json:"messages"`
}

type taskThreadMsgItem struct {
	store.TaskMessage
	LatestVersion    string `json:"latest_version,omitempty"`
	StaleVersion     bool   `json:"stale_version,omitempty"`
	UntrustedContent bool   `json:"untrusted_content"`
	MessagePath      string `json:"message_path"`
}

func fetchTaskThreadEnvelope(ctx context.Context, client *ctxclient.Client, taskID string, limit int) (taskThreadEnvelope, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	endpoint := "/api/v1/tasks/" + url.PathEscape(taskID) + "/messages"
	if encoded := q.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	raw, err := client.DoJSON(ctx, "GET", endpoint, nil)
	if err != nil {
		return taskThreadEnvelope{}, err
	}
	var env taskThreadEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return taskThreadEnvelope{}, err
	}
	threadPath := strings.TrimSpace(env.ThreadPath)
	if threadPath == "" {
		threadPath = "/tasks/" + taskID
	}
	env.ThreadURL, _ = buildPageURL(client.BaseURL, threadPath)
	if env.ReviewPath != "" {
		env.ReviewURL, _ = buildPageURL(client.BaseURL, env.ReviewPath)
	}
	return env, nil
}

func (c *AgentMailThreadCmd) Run(cli *CLI) error {
	rawTaskID := resolveWorktreeTaskID(c.TaskID, c.Dir)
	if rawTaskID == "" {
		return errors.New("не указан --task-id и не найден task_id в .ctx/session.json")
	}
	taskID, err := uuid.Parse(rawTaskID)
	if err != nil {
		return fmt.Errorf("некорректный --task-id: %w", err)
	}
	env, err := fetchTaskThreadEnvelope(context.Background(), cli.clientForDir(c.Dir), taskID.String(), c.Limit)
	if err != nil {
		return err
	}
	return json.NewEncoder(cli.stdout()).Encode(env)
}

type AgentMailWaitCmd struct {
	TaskID    string        `name:"task-id" aliases:"task" help:"UUID командной задачи (если пусто, берется из .ctx/session.json)"`
	Dir       string        `default:"." help:"Каталог worktree для авто-подхвата task_id"`
	MessageID string        `name:"message-id" help:"UUID исходного сообщения (ожидание ответа на него)"`
	Timeout   time.Duration `default:"2h" help:"Максимальное время ожидания ответа (0 -- ждать без ограничения)"`
}

func (c *AgentMailWaitCmd) Run(cli *CLI) error {
	rawTaskID := resolveWorktreeTaskID(c.TaskID, c.Dir)
	if rawTaskID == "" {
		return errors.New("не указан --task-id и не найден task_id в .ctx/session.json")
	}
	taskID, err := uuid.Parse(rawTaskID)
	if err != nil {
		return fmt.Errorf("некорректный --task-id: %w", err)
	}
	var parentID string
	if rawParent := strings.TrimSpace(c.MessageID); rawParent != "" {
		parsedParent, err := uuid.Parse(rawParent)
		if err != nil {
			return fmt.Errorf("некорректный --message-id: %w", err)
		}
		parentID = parsedParent.String()
	}
	if c.Timeout < 0 {
		return errors.New("флаг --timeout не может быть отрицательным")
	}

	client := cli.clientForDir(c.Dir)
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

	findReply := func(env taskThreadEnvelope, seen map[string]bool) *taskThreadMsgItem {
		for i := range env.Messages {
			m := env.Messages[i]
			if m.Kind == store.TaskMessageKindStatusNote {
				continue
			}
			if parentID != "" {
				if m.ParentID == parentID {
					return &env.Messages[i]
				}
				continue
			}
			if seen != nil && !seen[m.ID] {
				return &env.Messages[i]
			}
		}
		return nil
	}

	findExistingTrailingReply := func(msgs []taskThreadMsgItem) *taskThreadMsgItem {
		lastPromptIdx := -1
		for i, m := range msgs {
			if m.Kind == store.TaskMessageKindQuestion || m.Kind == store.TaskMessageKindHandoff {
				lastPromptIdx = i
			}
		}
		if lastPromptIdx < 0 {
			return nil
		}
		var trailing *taskThreadMsgItem
		for i := lastPromptIdx + 1; i < len(msgs); i++ {
			if msgs[i].Kind == store.TaskMessageKindReply || msgs[i].Kind == store.TaskMessageKindDecisionNote {
				trailing = &msgs[i]
			}
		}
		return trailing
	}

	// 1. Первичная проверка БД: ответ мог прийти до старта ожидания или пока SSE был отключен.
	initial, err := fetchTaskThreadEnvelope(waitCtx, client, taskID.String(), 200)
	if err != nil {
		return err
	}
	if parentID != "" {
		if found := findReply(initial, nil); found != nil {
			return json.NewEncoder(cli.stdout()).Encode(map[string]any{
				"task_id":        initial.TaskID,
				"latest_version": initial.LatestVersion,
				"reply":          found,
				"thread_url":     initial.ThreadURL,
			})
		}
	} else if found := findExistingTrailingReply(initial.Messages); found != nil {
		return json.NewEncoder(cli.stdout()).Encode(map[string]any{
			"task_id":        initial.TaskID,
			"latest_version": initial.LatestVersion,
			"reply":          found,
			"thread_url":     initial.ThreadURL,
		})
	}
	seenIDs := make(map[string]bool, len(initial.Messages))
	for _, m := range initial.Messages {
		seenIDs[m.ID] = true
	}

	var (
		mu          sync.Mutex
		matchedEnv  *taskThreadEnvelope
		matchedMsg  *taskThreadMsgItem
		terminalErr error
	)
	checkThread := func() {
		checkCtx, checkCancel := context.WithTimeout(waitCtx, 5*time.Second)
		curr, fetchErr := fetchTaskThreadEnvelope(checkCtx, client, taskID.String(), 200)
		checkCancel()
		if fetchErr != nil {
			if ctxclient.IsStatus(fetchErr, 401) || ctxclient.IsStatus(fetchErr, 403) || ctxclient.IsStatus(fetchErr, 404) {
				mu.Lock()
				if terminalErr == nil {
					terminalErr = fetchErr
				}
				mu.Unlock()
				cancel()
			}
			return
		}
		if found := findReply(curr, seenIDs); found != nil {
			mu.Lock()
			if matchedMsg == nil {
				cpEnv := curr
				cpMsg := *found
				matchedEnv = &cpEnv
				matchedMsg = &cpMsg
			}
			mu.Unlock()
			cancel()
		}
	}

	// 2. Слушаем SSE + периодически сверяем БД (обычная reply не шлет SSE-пробуждение, поэтому короткий poll гарантирует доставку!).
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-waitCtx.Done():
				return
			case <-ticker.C:
				checkThread()
			}
		}
	}()

	client.StreamEvents(waitCtx, ctxclient.SSEOptions{
		InitialBackoff: 150 * time.Millisecond,
		MaxBackoff:     2 * time.Second,
		OnState: func(st ctxclient.SSEState, stErr error) {
			if st == ctxclient.SSEConnected {
				checkThread()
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
			if ev.Kind == contracts.EventActionPageResponded || ev.Kind == contracts.EventTaskMessagePosted || ev.Kind == contracts.EventWorkflowDecisionRecorded {
				if tid, _ := ev.Payload["task_id"].(string); tid == "" || strings.EqualFold(tid, taskID.String()) {
					checkThread()
				}
			}
		},
	})
	<-pollDone

	mu.Lock()
	resEnv := matchedEnv
	resMsg := matchedMsg
	tErr := terminalErr
	mu.Unlock()
	if resMsg != nil && resEnv != nil {
		return json.NewEncoder(cli.stdout()).Encode(map[string]any{
			"task_id":        resEnv.TaskID,
			"latest_version": resEnv.LatestVersion,
			"reply":          resMsg,
			"thread_url":     resEnv.ThreadURL,
		})
	}
	if tErr != nil {
		return tErr
	}
	if c.Timeout == 0 {
		return fmt.Errorf("ожидание ответа в треде задачи %s прервано", taskID.String())
	}
	return fmt.Errorf("таймаут ожидания ответа в треде задачи %s (%s)", taskID.String(), c.Timeout)
}

// InboxCmd — человеческая команда `ctx inbox` для просмотра единого почтового ящика задач и согласований.
type InboxCmd struct {
	Scope  string `default:"mine" enum:"mine,waiting,all" help:"Раздел: mine (мне), waiting (жду ответа) или all (все)"`
	TaskID string `name:"task-id" help:"Фильтр по UUID задачи"`
	JSON   bool   `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *InboxCmd) Run(cli *CLI) error {
	if c.JSON {
		cmd := AgentMailInboxCmd{Scope: c.Scope, TaskID: c.TaskID, Limit: 50}
		return cmd.Run(cli)
	}
	client := cli.client()
	q := url.Values{}
	q.Set("scope", strings.TrimSpace(c.Scope))
	if tid := strings.TrimSpace(c.TaskID); tid != "" {
		parsed, err := uuid.Parse(tid)
		if err != nil {
			return fmt.Errorf("некорректный --task-id: %w", err)
		}
		q.Set("task_id", parsed.String())
	}
	raw, err := client.DoJSON(context.Background(), "GET", "/api/v1/inbox?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	var resp struct {
		ActorID string `json:"actor_id"`
		Scope   string `json:"scope"`
		Items   []struct {
			ItemType         string `json:"item_type"`
			TaskLabel        string `json:"task_label,omitempty"`
			Title            string `json:"title"`
			URLPath          string `json:"url_path"`
			RecipientActorID string `json:"recipient_actor_id,omitempty"`
			Audience         string `json:"audience"`
			RequirementRef   string `json:"requirement_ref,omitempty"`
			VersionRef       string `json:"version_ref,omitempty"`
			LatestVersion    string `json:"latest_version,omitempty"`
			StaleVersion     bool   `json:"stale_version,omitempty"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	inboxURL, _ := buildPageURL(client.BaseURL, "/inbox?scope="+url.QueryEscape(resp.Scope))
	fmt.Fprintf(cli.stdout(), "Входящие [%s] (%d) — %s\n", resp.Scope, len(resp.Items), inboxURL)
	if len(resp.Items) == 0 {
		fmt.Fprintln(cli.stdout(), "  Открытых вопросов, согласований и тредов нет.")
		return nil
	}
	for _, it := range resp.Items {
		fullURL, _ := buildPageURL(client.BaseURL, it.URLPath)
		meta := []string{it.ItemType}
		if it.TaskLabel != "" {
			meta = append(meta, it.TaskLabel)
		}
		if it.RequirementRef != "" || it.VersionRef != "" {
			ref := strings.Trim(it.RequirementRef+"/"+it.VersionRef, "/")
			if it.StaleVersion {
				ref += " -> " + it.LatestVersion
			}
			meta = append(meta, ref)
		}
		if it.Audience == store.AudienceRestricted {
			meta = append(meta, "restricted")
		}
		fmt.Fprintf(cli.stdout(), "  - [%s] %s\n    %s\n", strings.Join(meta, ", "), it.Title, fullURL)
	}
	return nil
}
