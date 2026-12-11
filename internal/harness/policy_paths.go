package harness

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const maxWorktreeSymlinkHops = 40

// resolveInsideWorktree гарантирует, что target остается внутри root даже через симлинки,
// висячие симлинки (dangling symlinks), symlink/.. и еще не созданные файлы.
// Обход выполняется покомпонентно через os.Lstat/os.Readlink без предварительного лексического
// filepath.Clean через "..".
func resolveInsideWorktree(root, target string) (string, error) {
	if root == "" {
		return "", errors.New("worktree root is empty")
	}
	if strings.ContainsRune(target, 0) {
		return "", errors.New("target path contains NUL byte")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("resolve worktree root: %w", err)
	}

	var cur string
	var queue []string
	if filepath.IsAbs(target) {
		vol := filepath.VolumeName(target)
		cur = vol + string(filepath.Separator)
		queue = splitPathComponents(target[len(vol):])
	} else {
		cur = realRoot
		queue = splitPathComponents(target)
	}

	hops := 0
	for len(queue) > 0 {
		comp := queue[0]
		queue = queue[1:]
		if comp == "" || comp == "." {
			continue
		}
		if comp == ".." {
			cur = filepath.Dir(cur)
			continue
		}
		next := filepath.Join(cur, comp)
		fi, lstatErr := os.Lstat(next)
		if lstatErr == nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				hops++
				if hops > maxWorktreeSymlinkHops {
					return "", fmt.Errorf("too many symbolic links resolving %q", target)
				}
				linkTarget, readErr := os.Readlink(next)
				if readErr != nil {
					return "", fmt.Errorf("readlink %q: %w", next, readErr)
				}
				if strings.ContainsRune(linkTarget, 0) {
					return "", errors.New("symlink target contains NUL byte")
				}
				var linkComps []string
				if filepath.IsAbs(linkTarget) {
					vol := filepath.VolumeName(linkTarget)
					cur = vol + string(filepath.Separator)
					linkComps = splitPathComponents(linkTarget[len(vol):])
				} else {
					// cur already equals filepath.Dir(next).
					linkComps = splitPathComponents(linkTarget)
				}
				nextQueue := make([]string, 0, len(linkComps)+len(queue))
				nextQueue = append(nextQueue, linkComps...)
				nextQueue = append(nextQueue, queue...)
				queue = nextQueue
				continue
			}
			cur = next
			continue
		}
		if errors.Is(lstatErr, os.ErrNotExist) {
			// Component does not exist yet (e.g. a new file or new directory).
			// Continue walking remaining components so any subsequent ".." or
			// target from an already-dereferenced dangling symlink is checked.
			cur = next
			continue
		}
		return "", fmt.Errorf("cannot resolve path %q: %w", target, lstatErr)
	}

	resolved := filepath.Clean(cur)
	rel, err := filepath.Rel(realRoot, resolved)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("target %q resolves outside worktree root", target)
	}
	return rel, nil
}

// splitPathComponents splits p on path separators without collapsing ".." segments.
func splitPathComponents(p string) []string {
	var out []string
	start := 0
	for i := 0; i < len(p); i++ {
		if p[i] == '/' || p[i] == filepath.Separator {
			if part := p[start:i]; part != "" && part != "." {
				out = append(out, part)
			}
			start = i + 1
		}
	}
	if part := p[start:]; part != "" && part != "." {
		out = append(out, part)
	}
	return out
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
			if isShellCommandMutatingFast(cmd) {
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

// extractWritePaths extracts all candidate target paths from write/patch tool arguments
// in deterministic deduplicated order: single-path keys, slice args (paths/files),
// apply_patch headers, and unified diff headers.
func extractWritePaths(toolName string, args map[string]any) []string {
	if len(args) == 0 {
		return nil
	}
	var out []string
	seen := make(map[string]struct{})
	add := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || trimmed == "/dev/null" {
			return
		}
		if _, dup := seen[trimmed]; dup {
			return
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}

	for _, key := range []string{"path", "Path", "file_path", "TargetFile", "filename", "file"} {
		if v, ok := args[key].(string); ok {
			add(v)
		}
	}
	for _, key := range []string{"paths", "files"} {
		extractStringSliceArg(args[key], add)
	}

	toolLower := strings.ToLower(strings.TrimSpace(toolName))
	patchKeys := []string{"patch", "diff", "patch_text"}
	if strings.Contains(toolLower, "patch") {
		patchKeys = []string{"patch", "input", "diff", "content", "patch_text", "raw_input"}
	}
	for _, key := range patchKeys {
		if payload, ok := args[key].(string); ok && strings.TrimSpace(payload) != "" {
			extractPatchPayloadPaths(payload, add)
		}
	}
	return out
}

func extractStringSliceArg(raw any, add func(string)) {
	switch vals := raw.(type) {
	case []string:
		for _, v := range vals {
			add(v)
		}
	case []any:
		for _, item := range vals {
			if s, ok := item.(string); ok {
				add(s)
			}
		}
	}
}

func extractPatchPayloadPaths(payload string, add func(string)) {
	normalized := strings.ReplaceAll(payload, "\r\n", "\n")
	applyPrefixes := []string{
		"*** Add File:",
		"*** Update File:",
		"*** Delete File:",
		"*** Move to:",
	}
	for line := range strings.SplitSeq(normalized, "\n") {
		for _, pref := range applyPrefixes {
			if rest, ok := strings.CutPrefix(line, pref); ok {
				add(rest)
				goto nextLine
			}
		}
		if rest, ok := strings.CutPrefix(line, "+++ "); ok {
			if p := parseUnifiedDiffHeaderPath(rest, "b/"); p != "" {
				add(p)
			}
			continue
		}
		if rest, ok := strings.CutPrefix(line, "--- "); ok {
			if p := parseUnifiedDiffHeaderPath(rest, "a/"); p != "" {
				add(p)
			}
		}
	nextLine:
	}
}

func parseUnifiedDiffHeaderPath(rest, stripPrefix string) string {
	if tab := strings.IndexByte(rest, '\t'); tab >= 0 {
		rest = rest[:tab]
	}
	rest = strings.TrimSpace(rest)
	rest = strings.Trim(rest, `"`)
	if rest == "" || rest == "/dev/null" || strings.HasPrefix(rest, "---") || strings.HasPrefix(rest, "+++") {
		return ""
	}
	return strings.TrimPrefix(rest, stripPrefix)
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
	if base == ".env" || (strings.HasPrefix(base, ".env.") && base != ".env.example") {
		return true
	}
	if base == "credentials.json" || strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") || base == "id_rsa" || base == "id_ed25519" {
		return true
	}
	return false
}
