package api

import (
	"context"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	HeaderExecutorKind = "X-Executor-Kind"
	HeaderAgentKind    = "X-Agent-Kind"
	HeaderAgentSession = "X-Agent-Session"
)

type executorCtxKey struct{}

// SanitizeAgentKind проверяет и нормализует идентификатор агента (строгий allowlist).
func SanitizeAgentKind(raw string) string {
	return contracts.SanitizeAgentKind(raw)
}

// SanitizeAgentSession проверяет идентификатор сессии агента (строгий allowlist).
func SanitizeAgentSession(raw string) string {
	return contracts.SanitizeAgentSession(raw)
}

func collectIdentityHeadersFromHuma(ctx huma.Context) (execVals, agentVals, sessionVals []string) {
	ctx.EachHeader(func(name, value string) {
		switch {
		case strings.EqualFold(name, HeaderExecutorKind):
			execVals = append(execVals, value)
		case strings.EqualFold(name, HeaderAgentKind):
			agentVals = append(agentVals, value)
		case strings.EqualFold(name, HeaderAgentSession):
			sessionVals = append(sessionVals, value)
		}
	})
	return execVals, agentVals, sessionVals
}

// resolveExecutorFromRequest -- удобная обертка для одиночных значений заголовков.
func resolveExecutorFromRequest(
	authMode string,
	sess *contracts.WebSession,
	hdrExecutor string,
	hdrAgent string,
	hdrSession string,
	isMCP bool,
) contracts.ExecutorIdentity {
	var execVals, agentVals, sessionVals []string
	if hdrExecutor != "" {
		execVals = []string{hdrExecutor}
	}
	if hdrAgent != "" {
		agentVals = []string{hdrAgent}
	}
	if hdrSession != "" {
		sessionVals = []string{hdrSession}
	}
	return resolveExecutorFromHeaders(authMode, sess, execVals, agentVals, sessionVals, isMCP)
}

// resolveExecutorFromHeaders определяет фактического исполнителя запроса по всем значениям заголовков (защита от дубликатов).
func resolveExecutorFromHeaders(
	authMode string,
	sess *contracts.WebSession,
	execHeaders []string,
	agentHeaders []string,
	sessionHeaders []string,
	isMCP bool,
) contracts.ExecutorIdentity {
	if authMode == "cookie" && sess != nil {
		return contracts.ExecutorIdentity{
			Kind:      contracts.ExecutorHuman,
			AgentKind: "web",
			SessionID: sess.ID,
		}
	}
	firstValidAgent := ""
	hasNonEmptyAgent := false
	for _, raw := range agentHeaders {
		if strings.TrimSpace(raw) != "" {
			hasNonEmptyAgent = true
			if firstValidAgent == "" {
				firstValidAgent = SanitizeAgentKind(raw)
			}
		}
	}
	hasNonEmptySession := false
	firstValidSession := ""
	for _, raw := range sessionHeaders {
		if strings.TrimSpace(raw) != "" {
			hasNonEmptySession = true
		}
		if firstValidSession == "" {
			if clean := SanitizeAgentSession(raw); clean != "" {
				firstValidSession = clean
			}
		}
	}
	if isMCP {
		agent := firstValidAgent
		if agent == "" {
			agent = "mcp"
		}
		return contracts.ExecutorIdentity{
			Kind:      contracts.ExecutorAgent,
			AgentKind: agent,
			SessionID: firstValidSession,
		}
	}
	hasNonHumanExec := false
	hasExplicitHuman := false
	for _, raw := range execHeaders {
		v := strings.ToLower(strings.TrimSpace(raw))
		if v == "" {
			continue
		}
		if v == contracts.ExecutorHuman {
			hasExplicitHuman = true
		} else {
			// Fail-closed: любое непустое значение X-Executor-Kind != "human" (agent, system, bot, неизвестное) трактуется как agent.
			hasNonHumanExec = true
		}
	}
	if hasNonHumanExec || hasNonEmptyAgent || hasNonEmptySession {
		agent := firstValidAgent
		if agent == "" {
			agent = "agent"
		}
		return contracts.ExecutorIdentity{
			Kind:      contracts.ExecutorAgent,
			AgentKind: agent,
			SessionID: firstValidSession,
		}
	}
	return contracts.ExecutorIdentity{
		Kind:          contracts.ExecutorHuman,
		AgentKind:     "cli",
		ExplicitHuman: hasExplicitHuman && !hasNonEmptyAgent && !hasNonHumanExec && !hasNonEmptySession,
	}
}

func executorFromCtx(ctx context.Context) contracts.ExecutorIdentity {
	if ctx != nil {
		if id, ok := ctx.Value(executorCtxKey{}).(contracts.ExecutorIdentity); ok && id.Kind != "" {
			return id
		}
	}
	return contracts.ExecutorIdentity{
		Kind:      contracts.ExecutorHuman,
		AgentKind: "cli",
	}
}

func requireHumanExecutor(ctx context.Context) error {
	if executorFromCtx(ctx).Kind != contracts.ExecutorHuman {
		return huma.Error403Forbidden("human approval required: agent executor cannot sign governance decisions")
	}
	return nil
}

func auditAgentAndSession(ctx context.Context) (string, string) {
	exec := executorFromCtx(ctx)
	agentKind := exec.AgentKind
	if agentKind == "" {
		if exec.Kind == contracts.ExecutorAgent {
			agentKind = "agent"
		} else {
			agentKind = "cli"
		}
	}
	return agentKind, exec.SessionID
}

// formatExecutorBadge возвращает локализованную подпись исполнителя для HTML-шаблонов.
func formatExecutorBadge(kind, agentKind string) string {
	switch contracts.NormalizeExecutorKind(kind) {
	case contracts.ExecutorSystem:
		return "Система"
	case contracts.ExecutorAgent:
		clean := SanitizeAgentKind(agentKind)
		if clean != "" && clean != "agent" {
			return "Агент · " + clean
		}
		return "Агент"
	default:
		return "Участник"
	}
}

func loadActorNames(ctx context.Context, repo store.Repository) map[string]string {
	names := map[string]string{}
	actors, err := repo.ListActors(ctx)
	if err != nil {
		return names
	}
	for _, a := range actors {
		name := strings.TrimSpace(a.Name)
		if name == "" {
			name = a.ID
		}
		names[a.ID] = name
	}
	return names
}

func resolveActorName(names map[string]string, actorID string) string {
	id := strings.TrimSpace(actorID)
	if id == "" {
		return ""
	}
	if name, ok := names[id]; ok && strings.TrimSpace(name) != "" {
		return name
	}
	return id
}
