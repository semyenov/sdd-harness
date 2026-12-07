package harness

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"cel.dev/cel-go/cel"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

// PolicyRule определяет одно декларативное правило запрета CEL, вычисляемое на PreToolUse.
type PolicyRule struct {
	Name   string `yaml:"name" json:"name"`
	Expr   string `yaml:"expr" json:"expr"`
	Reason string `yaml:"reason" json:"reason"`
}

type compiledRule struct {
	name   string
	reason string
	prg    cel.Program
}

// PolicyEngine контролирует фазы SDD, границы worktree и пользовательские правила запрета CEL.
type PolicyEngine struct {
	env   *cel.Env
	rules []compiledRule
}

// ToolCheckInput описывает один вызов PreToolUse в контексте привязанной SDD-сессии.
type ToolCheckInput struct {
	Phase          contracts.SDDPhase
	WorktreeRoot   string
	PinnedSpecPath string // путь относительно корня worktree, например openspec/specs/auth/spec.md
	ToolName       string
	ToolArgs       map[string]any
}

var (
	reDestructiveCmd      = regexp.MustCompile(`(?i)(\brm\s+-[a-z]*r[a-z]*f|\bgit\s+push\s+.*--force|\bgit\s+push\s+-f\b|\bgit\s+reset\s+--hard\b|\bdrop\s+(table|database)\b|\bterraform\s+destroy\b|\bmkfs\b|\bdd\s+if=)`)
	reCredReadCmd         = regexp.MustCompile(`(?i)(\bcat\b|\bless\b|\bhead\b|\btail\b|\bgrep\b|\bsed\b).*(\.env\b|id_rsa|id_ed25519|\.pem\b|credentials\.json)`)
	reMutatingCmd         = regexp.MustCompile(`(?i)(\brm\b|\bmv\b|\bcp\b|\bmkdir\b|\btouch\b|\bchmod\b|\bchown\b|\btee\b|\bsed\s+-i|\bgit\s+(add|commit|push|checkout|switch|reset|clean|apply|merge|rebase|cherry-pick|revert)|\s>\s|\s>>\s)`)
	reLeaseMutatingExtra  = regexp.MustCompile(`(?i)((?:^|[^0-9&])(?:[0-9]*)>>?\s*[^\s&]|(?:^|[;&|\s])(?:gofmt\s+-w|perl\s+-i|ruby\s+-i|python3?\s+-c|dd\s+of=))`)
	reGovernanceBypassCmd = regexp.MustCompile(`(?i)(?:^|[;&|(\s])(?:[^\s;&|]*\/)?ctx\s+(?:approve|reject|unlock|apply|spec\s+approve|proposal\s+(?:approve|reject)|audit\s+reconcile)\b`)
	reInteractiveTTYCmd   = regexp.MustCompile(`(?i)(?:^|[;&|(\s])(?:[^\s;&|]*\/)?ctx\s+(?:tui|helper|go|chat|web|start\s+[^;&|]*(?:--open|\s-o(?:\s|$)))\b`)
	rePureCtxAgentCmd     = regexp.MustCompile(`^\s*(?:"[^"]+\/ctx"|'[^']+\/ctx'|(?:[^\s;&|` + "`" + `$<>()]*\/)?ctx)\s+agent(?:\s|$)`)
)

// isPureCtxAgentCommand возвращает true только для одиночного вызова `ctx agent ...`
// без склейки команд, перенаправлений и подстановок оболочки (&&, ||, ;, |, >, <, $(...), `...`).
func isPureCtxAgentCommand(cmd string) bool {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" || strings.ContainsAny(trimmed, "\n\r") {
		return false
	}
	if !rePureCtxAgentCmd.MatchString(trimmed) {
		return false
	}
	var inSingle, inDouble, escaped bool
	for i := 0; i < len(trimmed); i++ {
		ch := trimmed[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && !inSingle {
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if inSingle {
			continue
		}
		// Вне одинарных кавычек запрещаем подстановку команд `...` и $(...).
		if ch == '`' || (ch == '$' && i+1 < len(trimmed) && trimmed[i+1] == '(') {
			return false
		}
		if inDouble {
			continue
		}
		// Вне любых кавычек запрещаем склейку команд и перенаправления.
		switch ch {
		case ';', '&', '|', '>', '<', '(', ')':
			return false
		}
	}
	return !inSingle && !inDouble
}

// DefaultCELRules задает базовые защитные правила CEL, компилируемые в каждый PolicyEngine.
func DefaultCELRules() []PolicyRule {
	return []PolicyRule{
		{
			Name:   "review-no-write",
			Expr:   `phase == "review" && is_write_tool`,
			Reason: "SDD review phase is strictly read-only; switch phase via `ctx agent phase implement --dir .` or `ctx agent phase spec --dir .` before editing",
		},
		{
			Name:   "spec-only-spec-paths",
			Expr:   `phase == "spec" && is_write_tool && rel_path != "" && !(rel_path.startsWith("openspec/") || rel_path.startsWith("specs/") || rel_path.startsWith("docs/"))`,
			Reason: "SDD spec phase allows writes only under openspec/, specs/, or docs/; validate via `ctx agent spec validate --dir .`, obtain approval, and switch via `ctx agent phase implement --dir . --spec <change>` before editing production code",
		},
		{
			Name:   "implement-freeze-approved-specs",
			Expr:   `phase == "implement" && is_write_tool && rel_path != "" && (rel_path.startsWith("openspec/specs/") || (pinned_spec_path != "" && rel_path == pinned_spec_path))`,
			Reason: "SDD implement phase forbids mutating frozen approved specs; file a spec-delta proposal under openspec/changes/ or run `ctx agent finish <change> --dir .` after verification",
		},
	}
}

// NewPolicyEngine компилирует базовые и дополнительные правила CEL.
func NewPolicyEngine(extraRules ...PolicyRule) (*PolicyEngine, error) {
	env, err := cel.NewEnv(
		cel.Variable("phase", cel.StringType),
		cel.Variable("tool", cel.StringType),
		cel.Variable("is_write_tool", cel.BoolType),
		cel.Variable("is_shell_tool", cel.BoolType),
		cel.Variable("rel_path", cel.StringType),
		cel.Variable("pinned_spec_path", cel.StringType),
		cel.Variable("command", cel.StringType),
	)
	if err != nil {
		return nil, fmt.Errorf("create cel env: %w", err)
	}

	all := append(DefaultCELRules(), extraRules...)
	compiled := make([]compiledRule, 0, len(all))
	for _, r := range all {
		ast, iss := env.Compile(r.Expr)
		if iss != nil && iss.Err() != nil {
			return nil, fmt.Errorf("compile policy rule %q: %w", r.Name, iss.Err())
		}
		prg, err := env.Program(ast)
		if err != nil {
			return nil, fmt.Errorf("build policy program %q: %w", r.Name, err)
		}
		compiled = append(compiled, compiledRule{name: r.Name, reason: r.Reason, prg: prg})
	}
	return &PolicyEngine{env: env, rules: compiled}, nil
}

// Evaluate проверяет границы путей worktree, опасные шаблоны shell-команд и CEL-правила SDD.
func (p *PolicyEngine) Evaluate(in ToolCheckInput) hookwire.Response {
	toolLower := strings.ToLower(strings.TrimSpace(in.ToolName))
	isWrite := isWriteTool(toolLower)
	isShell := isShellTool(toolLower)
	cmdText := extractCommand(in.ToolArgs)
	rawPath := extractPath(in.ToolArgs)

	var relPath string
	if rawPath != "" {
		resolvedRel, err := resolveInsideWorktree(in.WorktreeRoot, rawPath)
		if err != nil {
			if !isWrite && !isShell && isAllowedAgentMetadataRead(rawPath) {
				relPath = ""
			} else {
				return hookwire.Response{
					Decision: hookwire.DecisionDeny,
					Reason:   fmt.Sprintf("path boundary violation: %v", err),
				}
			}
		} else {
			relPath = filepath.ToSlash(resolvedRel)
			if isSensitiveFile(relPath) {
				return hookwire.Response{
					Decision: hookwire.DecisionDeny,
					Reason:   fmt.Sprintf("access to sensitive file %q is blocked by policy", relPath),
				}
			}
		}
	}

	if isShell && cmdText != "" {
		if reDestructiveCmd.MatchString(cmdText) {
			return hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Reason:   "destructive shell command blocked by policy",
			}
		}
		if reCredReadCmd.MatchString(cmdText) {
			return hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Reason:   "credential/secret file read blocked by policy",
			}
		}
		if reGovernanceBypassCmd.MatchString(cmdText) {
			return hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Reason:   "governance approval and audit reconciliation commands require manual operator execution outside agent hooks",
			}
		}
		if reInteractiveTTYCmd.MatchString(cmdText) {
			return hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Reason:   "interactive TTY ctx commands (tui, go, chat, start --open) are for human operators only; use non-interactive `ctx agent ...` commands",
			}
		}
		pureCtxAgent := isPureCtxAgentCommand(cmdText)
		if !pureCtxAgent && in.Phase == contracts.PhaseReview && reMutatingCmd.MatchString(cmdText) {
			return hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Reason:   "mutating shell command blocked in SDD review phase",
			}
		}
		if !pureCtxAgent && in.Phase == contracts.PhaseSpec && reMutatingCmd.MatchString(cmdText) {
			return hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Reason:   "mutating shell command blocked in SDD spec phase; use file tools under openspec/, specs/, or docs/",
			}
		}
	}

	vars := map[string]any{
		"phase":            string(in.Phase),
		"tool":             toolLower,
		"is_write_tool":    isWrite,
		"is_shell_tool":    isShell,
		"rel_path":         relPath,
		"pinned_spec_path": filepath.ToSlash(strings.TrimPrefix(in.PinnedSpecPath, "./")),
		"command":          cmdText,
	}
	for _, r := range p.rules {
		out, _, err := r.prg.Eval(vars)
		if err != nil {
			return hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Reason:   fmt.Sprintf("policy rule %q failed closed: %v", r.name, err),
			}
		}
		if matched, ok := out.Value().(bool); ok && matched {
			return hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Reason:   r.reason,
			}
		}
	}
	return hookwire.Response{Decision: hookwire.DecisionAllow}
}

// resolveInsideWorktree гарантирует, что target остается внутри root даже через симлинки и для еще не созданных файлов.
func resolveInsideWorktree(root, target string) (string, error) {
	if root == "" {
		return "", fmt.Errorf("worktree root is empty")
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
		real, err := filepath.EvalSymlinks(cur)
		if err == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				real = filepath.Join(real, suffix[i])
			}
			return real, nil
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
			if reMutatingCmd.MatchString(cmd) {
				return true
			}
			// Проверяем компактные перенаправления (>file, >>file) без ложных срабатываний на >/dev/null.
			cleaned := strings.ReplaceAll(cmd, "/dev/null", "")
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
