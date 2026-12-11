package ctxclient

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/gitops"
)

// LeaseSyncOptions задает параметры best-effort синхронизации lease worktree из команд ctx agent.
type LeaseSyncOptions struct {
	Change          string
	TaskID          string
	State           string // working | waiting_human | idle
	WaitingPageID   string
	ActivitySummary string
}

type leaseHeartbeatPayload struct {
	WorktreeKey     string             `json:"worktree_key"`
	TaskID          string             `json:"task_id,omitempty"`
	RepoName        string             `json:"repo_name,omitempty"`
	Branch          string             `json:"branch,omitempty"`
	AgentKind       string             `json:"agent_kind,omitempty"`
	SessionID       string             `json:"session_id,omitempty"`
	Phase           contracts.SDDPhase `json:"phase,omitempty"`
	State           string             `json:"state,omitempty"`
	WaitingPageID   string             `json:"waiting_page_id,omitempty"`
	ActivitySummary string             `json:"activity_summary,omitempty"`
	TaskProgress    string             `json:"task_progress,omitempty"`
}

// SyncWorktreeLeaseState собирает актуальные phase, task_progress, state и waiting_page_id
// для целевого worktreeDir и отправляет heartbeat в control-plane (/api/v1/leases/heartbeat).
func SyncWorktreeLeaseState(ctx context.Context, cl *Client, worktreeDir string, opts LeaseSyncOptions) error {
	if cl == nil || strings.TrimSpace(cl.BaseURL) == "" {
		return nil
	}
	absDir, err := filepath.Abs(strings.TrimSpace(worktreeDir))
	if err != nil {
		return err
	}
	root := absDir
	if r, _, rErr := gitops.RunReadOnly(ctx, absDir, "rev-parse", "--show-toplevel"); rErr == nil && strings.TrimSpace(r) != "" {
		root = strings.TrimSpace(r)
	}
	branch := ""
	if b, _, bErr := gitops.RunReadOnly(ctx, root, "rev-parse", "--abbrev-ref", "HEAD"); bErr == nil {
		branch = strings.TrimSpace(b)
	}
	repoName := detectMainRepoName(ctx, root)

	binding, _ := LoadSessionBinding(root)
	if branch == "" && binding != nil {
		branch = strings.TrimSpace(binding.Branch)
	}
	if branch == "HEAD" || branch == "DETACHED" {
		branch = ""
	}
	suffix := branch
	if suffix == "" {
		suffix = filepath.Base(filepath.Clean(root))
	}
	rawKey := suffix
	if repoName != "" && suffix != "" && repoName != suffix {
		rawKey = repoName + "/" + suffix
	} else if repoName != "" {
		rawKey = repoName
	}
	worktreeKey := contracts.NormalizeWorktreeKey(rawKey)
	if worktreeKey == "" {
		return nil
	}

	phase := contracts.PhaseSpec
	specSlug := strings.TrimSpace(opts.Change)
	taskID := strings.TrimSpace(opts.TaskID)
	if binding != nil {
		if binding.Phase != "" {
			phase = binding.Phase
		}
		if specSlug == "" {
			specSlug = strings.TrimSpace(binding.SpecSlug)
		}
		if taskID == "" {
			taskID = strings.TrimSpace(binding.TaskID)
		}
	}

	taskProgress := ""
	if changeName, items, tErr := ListChangeTasks(root, specSlug); tErr == nil && len(items) > 0 {
		done := 0
		for _, it := range items {
			if it.Checked {
				done++
			}
		}
		taskProgress = fmt.Sprintf("%d/%d", done, len(items))
		if taskID == "" {
			taskID = readChangeTaskID(root, changeName)
		}
	} else if specSlug != "" && taskID == "" {
		taskID = readChangeTaskID(root, specSlug)
	}

	sessionCandidates := []string{
		os.Getenv("SDD_SESSION_ID"),
		os.Getenv("AGY_CONVERSATION_ID"),
		os.Getenv("CODEX_SESSION_ID"),
		os.Getenv("PI_SESSION_ID"),
	}
	if binding != nil {
		sessionCandidates = append(sessionCandidates, binding.AgentConversationID)
	}
	sessionID := ""
	for _, cand := range sessionCandidates {
		if sanitized := contracts.SanitizeAgentSession(cand); sanitized != "" {
			sessionID = sanitized
			break
		}
	}
	agentKind := contracts.SanitizeAgentKind(os.Getenv("SDD_AGENT_KIND"))

	// Если у целевого worktree уже есть активный lease, переиспользуем его session_id и agent_kind,
	// чтобы не получать 409 при обновлении состояния из другой сессии/CLI.
	syncCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if rawLeases, lErr := cl.DoJSON(syncCtx, "GET", "/api/v1/leases?active_only=true", nil); lErr == nil {
		var env struct {
			Leases []struct {
				WorktreeKey string `json:"worktree_key"`
				SessionID   string `json:"session_id"`
				AgentKind   string `json:"agent_kind"`
				TaskID      string `json:"task_id"`
			} `json:"leases"`
		}
		if json.Unmarshal(rawLeases, &env) == nil {
			for _, l := range env.Leases {
				if contracts.NormalizeWorktreeKey(l.WorktreeKey) == worktreeKey {
					if strings.TrimSpace(l.SessionID) != "" {
						sessionID = strings.TrimSpace(l.SessionID)
					}
					if strings.TrimSpace(l.AgentKind) != "" {
						agentKind = strings.TrimSpace(l.AgentKind)
					}
					if taskID == "" && strings.TrimSpace(l.TaskID) != "" {
						taskID = strings.TrimSpace(l.TaskID)
					}
					break
				}
			}
		}
	}
	if sessionID == "" {
		sessionID = contracts.SanitizeAgentSession("ctx-cli-" + strings.ReplaceAll(worktreeKey, "/", "-"))
	}
	if agentKind == "" {
		agentKind = "agent"
	}

	state := strings.TrimSpace(opts.State)
	waitingPageID := strings.TrimSpace(opts.WaitingPageID)
	if waitingPageID != "" && state == "" {
		state = "waiting_human"
	}
	if state == "" {
		state = "working"
	}

	payload := leaseHeartbeatPayload{
		WorktreeKey:     worktreeKey,
		TaskID:          taskID,
		RepoName:        repoName,
		Branch:          branch,
		AgentKind:       agentKind,
		SessionID:       sessionID,
		Phase:           phase,
		State:           state,
		WaitingPageID:   waitingPageID,
		ActivitySummary: strings.TrimSpace(opts.ActivitySummary),
		TaskProgress:    taskProgress,
	}
	_, err = cl.DoJSON(syncCtx, "POST", "/api/v1/leases/heartbeat", payload)
	return err
}

func detectMainRepoName(ctx context.Context, root string) string {
	if common, _, err := gitops.RunReadOnly(ctx, root, "rev-parse", "--git-common-dir"); err == nil && strings.TrimSpace(common) != "" {
		commonPath := strings.TrimSpace(common)
		if !filepath.IsAbs(commonPath) {
			commonPath = filepath.Join(root, commonPath)
		}
		commonPath = filepath.Clean(commonPath)
		if filepath.Base(commonPath) == ".git" {
			return filepath.Base(filepath.Dir(commonPath))
		}
	}
	return filepath.Base(filepath.Clean(root))
}

func readChangeTaskID(root, changeName string) string {
	changeName = strings.TrimSpace(changeName)
	if changeName == "" {
		return ""
	}
	p := filepath.Join(root, "openspec", "changes", changeName, ".task-id")
	raw, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}
