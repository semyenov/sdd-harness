package harness

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// resolveInsideWorktree гарантирует, что target остается внутри root даже через симлинки и для еще не созданных файлов.
func resolveInsideWorktree(root, target string) (string, error) {
	if root == "" {
		return "", errors.New("worktree root is empty")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("resolve worktree root: %w", err)
	}

	candidate := target
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(realRoot, candidate)
	}
	candidate = filepath.Clean(candidate)

	// Подниматься вверх по дереву, пока не найдется существующий предок для разрешения симлинков.
	resolved, err := resolvePathWithMissingLeaf(candidate)
	if err != nil {
		return "", err
	}

	rel, err := filepath.Rel(realRoot, resolved)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("target %q resolves outside worktree root", target)
	}
	return rel, nil
}

func resolvePathWithMissingLeaf(p string) (string, error) {
	cur := p
	var suffix []string
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			for _, s := range slices.Backward(suffix) {
				resolved = filepath.Join(resolved, s)
			}
			return resolved, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", fmt.Errorf("cannot resolve path %q: %w", p, err)
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
	}
}

func isWriteTool(tool string) bool {
	switch tool {
	case "write", "edit", "write_file", "edit_file", "replace_file_content",
		"multi_replace_file_content", "write_to_file", "apply_patch", "patch", "delete_file":
		return true
	default:
		return strings.Contains(tool, "write") || strings.Contains(tool, "edit") || strings.Contains(tool, "patch")
	}
}

// isMutatingToolCall сообщает, может ли вызов инструмента изменить состояние worktree (исключая чистый `ctx agent ...`).
func isMutatingToolCall(toolName string, toolArgs map[string]any) bool {
	tool := strings.ToLower(strings.TrimSpace(toolName))
	if isWriteTool(tool) {
		return true
	}
	if isShellTool(tool) {
		cmd := extractCommand(toolArgs)
		if cmd != "" && !isPureCtxAgentCommand(cmd) {
			cleaned := stripSafeShellRedirects(cmd)
			if reMutatingCmd.MatchString(cleaned) {
				return true
			}
			// Проверяем компактные перенаправления (>file, >>file) без ложных срабатываний на безопасные 2>&1, >/dev/null, 2>/dev/null.
			if reLeaseMutatingExtra.MatchString(cleaned) {
				return true
			}
		}
	}
	return false
}

func isShellTool(tool string) bool {
	switch tool {
	case "bash", "shell", "run_command", "exec", "command", "terminal":
		return true
	default:
		return strings.Contains(tool, "bash") || strings.Contains(tool, "shell") || strings.Contains(tool, "command")
	}
}

func isOrchestrationTool(tool string) bool {
	switch strings.ToLower(strings.TrimSpace(tool)) {
	case "subagent", "invoke_subagent", "send_message", "manage_subagents", "define_subagent",
		"ask_question", "update_steps", "manage_task", "schedule", "run_workflow":
		return true
	default:
		return false
	}
}

// isReadOnlyTool возвращает true только для явного allowlist строго read-only не-shell инструментов.
func isReadOnlyTool(tool string) bool {
	t := strings.ToLower(strings.TrimSpace(tool))
	if t == "" || isWriteTool(t) || isShellTool(t) {
		return false
	}
	switch t {
	case "read_file", "view_file", "view_file_outline", "view_code_item",
		"list_dir", "find_by_name", "grep_search", "grep", "glob",
		"search_web", "read_url_content", "list_resources", "read_resource",
		"read", "list", "tree", "find", "search", "rule_search",
		"session_history", "health",
		"sdd_get_context_pack", "sdd_get_spec", "sdd_list_decisions", "sdd_list_adrs", "sdd_get_adr", "sdd_search_context":
		return true
	default:
		return false
	}
}

// isReadOnlyAuditExemptCall определяет read-only вызовы, которые не должны создавать
// crash-блокирующий PendingActionMarker (при сохранении PolicyEngine и записи AuditEvent).
func isReadOnlyAuditExemptCall(toolName string, toolArgs map[string]any) bool {
	tool := strings.ToLower(strings.TrimSpace(toolName))
	if isReadOnlyTool(tool) {
		return true
	}
	if isShellTool(tool) {
		return isReadOnlyShellCommand(extractCommand(toolArgs))
	}
	return false
}

// isReadOnlyShellCommand выполняет консервативную fail-closed классификацию shell-команд.
// Любые подстановки команд, опасные перенаправления, неизвестные команды или мутирующие флаги возвращают false.
func extractCommand(args map[string]any) string {
	for _, key := range []string{"command", "CommandLine", "cmd", "script"} {
		if v, ok := args[key].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func extractPath(args map[string]any) string {
	for _, key := range []string{"path", "Path", "file_path", "TargetFile", "filename", "file"} {
		if v, ok := args[key].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// isAllowedAgentMetadataRead разрешает инструментам чтения файлов просматривать локальные дескрипторы
// схем MCP-инструментов CLI, отклоняя запись, выход за границы и доступ к чувствительным файлам.
func isAllowedAgentMetadataRead(target string) bool {
	if !filepath.IsAbs(target) {
		return false
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return false
	}
	mcpRoot := filepath.Join(home, ".gemini", "antigravity-cli", "mcp")
	rel, err := resolveInsideWorktree(mcpRoot, target)
	if err != nil {
		return false
	}
	return !isSensitiveFile(filepath.ToSlash(rel))
}

func isSensitiveFile(relSlash string) bool {
	base := strings.ToLower(filepath.Base(relSlash))
	if base == ".env" || strings.HasPrefix(base, ".env.") && base != ".env.example" {
		return true
	}
	if strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") || base == "id_rsa" || base == "id_ed25519" {
		return true
	}
	return false
}
