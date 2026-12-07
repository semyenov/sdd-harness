package ctxclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/store"
)

// notifySiblingsMainAdvanced после успешного слияния в main/master отправляет в режиме fail-open
// идемпотентные L0-сообщения (kind=status_note) в треды активных соседних worktree,
// указывая конфликтующие файлы по read-only `git merge-tree`.
func notifySiblingsMainAdvanced(ctx context.Context, client *Client, mainRoot, mergedWorktreeDir, mainBranch, mergedBranch string) {
	if client == nil || strings.TrimSpace(client.BaseURL) == "" || strings.TrimSpace(mainRoot) == "" {
		return
	}
	subCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	mergedSHA, err := GitHeadSHA(subCtx, mainRoot)
	if err != nil || strings.TrimSpace(mergedSHA) == "" {
		return
	}
	shortHead := mergedSHA
	if len(shortHead) > 12 {
		shortHead = shortHead[:12]
	}

	wts, err := ListWorktrees(subCtx, mainRoot, "")
	if err != nil || len(wts) == 0 {
		return
	}
	canonMain := canonicalPath(mainRoot)
	canonMerged := canonicalPath(mergedWorktreeDir)
	notified := 0
	const maxSiblingNotifications = 12

	for _, wt := range wts {
		if subCtx.Err() != nil || notified >= maxSiblingNotifications {
			break
		}
		if wt.Bare {
			continue
		}
		wtPath := canonicalPath(wt.Path)
		if wtPath == canonMain || wtPath == canonMerged {
			continue
		}
		if wt.Session == nil || strings.TrimSpace(wt.Session.TaskID) == "" {
			continue
		}
		branch := strings.TrimSpace(wt.Branch)
		if branch == "" || branch == "HEAD" || branch == "DETACHED" || branch == mainBranch || branch == mergedBranch {
			continue
		}

		body := fmt.Sprintf(
			"L0 статус: ветка `%s` обновлена после слияния `%s` (коммит `%s`).",
			mainBranch, mergedBranch, shortHead,
		)
		if mt, mErr := GitMergeTreeCheckRefs(subCtx, mainRoot, mainBranch, branch); mErr == nil && mt != nil && !mt.Clean {
			if len(mt.ConflictFiles) > 0 {
				body += fmt.Sprintf("\nОбнаружены потенциальные конфликты merge-tree для `%s`: `%s`.", branch, strings.Join(mt.ConflictFiles, "`, `"))
			} else {
				body += fmt.Sprintf("\nОбнаружены потенциальные конфликты merge-tree для `%s`.", branch)
			}
		}

		sum := sha256.Sum256([]byte(strings.TrimSpace(wt.Session.TaskID) + "\x00" + branch))
		idemKey := "main-advance/" + shortHead + "/" + hex.EncodeToString(sum[:8])
		payload := map[string]any{
			"idempotency_key": idemKey,
			"audience":        store.AudienceTeam,
			"kind":            store.TaskMessageKindStatusNote,
			"body_markdown":   body,
		}
		_, _ = client.DoJSON(subCtx, "POST", "/api/v1/tasks/"+url.PathEscape(strings.TrimSpace(wt.Session.TaskID))+"/messages", payload)
		notified++
	}
}
