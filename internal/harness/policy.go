package harness

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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
	Phase                 contracts.SDDPhase
	WorktreeRoot          string
	PinnedSpecPath        string // путь относительно корня worktree, например openspec/specs/auth/spec.md
	ToolName              string
	ToolArgs              map[string]any
	InMergeConflict       bool
	MergeConflictPaths    map[string]struct{}
	AllowArchitectureEdit bool
	AllowedWritePaths     []string
	FreezeContracts       bool
	Taint                 *SessionTaintState
	RequireSessionLease   bool
	HasSessionLease       bool
	SpecSHA256            string
	Mode                  string
	EnforceSDDGate        bool
}

const (
	StatusSDDGateRequired       = "sdd_gate_required"
	ProductionWriteDeniedReason = "production write under cmd/ or internal/ denied by fail-closed SDD gate: start a tracked session via `ctx agent start` and obtain CHECKPOINT 1 approval (phase=implement with valid SpecSHA256), or use oneshot mode"
)

// EvaluateProductionWriteGuard блокирует запись в production-код (cmd/, internal/, кроме *_test.go)
// в SDD-репозиториях (при EnforceSDDGate или наличии openspec/config.yaml в WorktreeRoot),
// если сессия не находится в режиме oneshot и не привязана к phase=implement с валидным SpecSHA256.
func EvaluateProductionWriteGuard(in ToolCheckInput, relPath string, isWrite bool) (hookwire.Response, bool) {
	if !isWrite || relPath == "" {
		return hookwire.Response{}, false
	}
	if !in.EnforceSDDGate && !hasOpenSpecConfig(in.WorktreeRoot) {
		return hookwire.Response{}, false
	}
	norm := strings.TrimPrefix(filepath.ToSlash(relPath), "./")
	if !isProductionCodePath(norm) {
		return hookwire.Response{}, false
	}
	if strings.EqualFold(strings.TrimSpace(in.Mode), "oneshot") {
		return hookwire.Response{}, false
	}
	if in.Phase == contracts.PhaseImplement && strings.TrimSpace(in.SpecSHA256) != "" {
		return hookwire.Response{}, false
	}
	return hookwire.Response{
		Decision: hookwire.DecisionDeny,
		Status:   StatusSDDGateRequired,
		Reason:   ProductionWriteDeniedReason,
	}, true
}

func hasOpenSpecConfig(worktreeRoot string) bool {
	if strings.TrimSpace(worktreeRoot) == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(worktreeRoot, "openspec", "config.yaml"))
	return err == nil && !info.IsDir()
}

func isProductionCodePath(relPath string) bool {
	if !(strings.HasPrefix(relPath, "cmd/") || strings.HasPrefix(relPath, "internal/")) {
		return false
	}
	return !strings.HasSuffix(relPath, "_test.go")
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
	if trimmed == "" || strings.ContainsAny(trimmed, "\n\r") || strings.Contains(trimmed, "$'") {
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
	if resp, blocked := EvaluateIFCCapabilityGate(in); blocked {
		return resp
	}

	toolLower := strings.ToLower(strings.TrimSpace(in.ToolName))
	isWrite := isWriteTool(toolLower)
	if resp, blocked := EvaluateSessionLeaseGuard(in, isWrite); blocked {
		return resp
	}
	isShell := isShellTool(toolLower)
	cmdText := extractCommand(in.ToolArgs)
	rawPath := extractPath(in.ToolArgs)

	var relPath string
	if rawPath != "" {
		if isWrite {
			if resp, blocked := checkProtectedPathWrite(rawPath, "", in.AllowArchitectureEdit); blocked {
				return resp
			}
		}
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
			if isWrite {
				if resp, blocked := checkProtectedPathWrite("", relPath, in.AllowArchitectureEdit); blocked {
					return resp
				}
				if resp, blocked := EvaluateProductionWriteGuard(in, relPath, isWrite); blocked {
					return resp
				}
				allowedWritePaths := in.AllowedWritePaths
				if len(allowedWritePaths) == 0 && in.Phase == contracts.PhaseImplement && in.WorktreeRoot != "" && in.PinnedSpecPath != "" {
					if resolved, err := ResolveC3WriteScope(in.WorktreeRoot, in.PinnedSpecPath, nil); err == nil && len(resolved) > 0 {
						allowedWritePaths = resolved
					}
				}
				if resp, blocked := checkC3WriteScope(relPath, allowedWritePaths, in.FreezeContracts); blocked {
					return resp
				}
			}
			if isSensitiveFile(relPath) {
				return hookwire.Response{
					Decision: hookwire.DecisionDeny,
					Reason:   fmt.Sprintf("access to sensitive file %q is blocked by policy", relPath),
				}
			}
		}
	}

	if isShell && cmdText != "" {
		if resp, blocked := detectShellObfuscation(cmdText); blocked {
			return resp
		}
		if resp, blocked := checkProtectedPathShellMutation(cmdText, in.AllowArchitectureEdit); blocked {
			return resp
		}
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

	allowMergeConflictEdit := false
	if in.InMergeConflict && isWrite && relPath != "" && in.Phase != contracts.PhaseReview && len(in.MergeConflictPaths) > 0 {
		_, allowMergeConflictEdit = in.MergeConflictPaths[strings.TrimPrefix(relPath, "./")]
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
		if allowMergeConflictEdit && (r.name == "spec-only-spec-paths" || r.name == "implement-freeze-approved-specs") {
			continue
		}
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
func isReadOnlyShellCommand(cmd string) bool {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" || strings.Contains(trimmed, "$'") {
		return false
	}
	if reDestructiveCmd.MatchString(trimmed) || reCredReadCmd.MatchString(trimmed) {
		return false
	}
	// Нормализуем безопасные перенаправления для проверки регулярками мутаций.
	cleanedForRegex := stripSafeShellRedirects(trimmed)
	if reMutatingCmd.MatchString(cleanedForRegex) || reLeaseMutatingExtra.MatchString(cleanedForRegex) {
		return false
	}

	segments, ok := splitReadOnlyShellSegments(trimmed)
	if !ok || len(segments) == 0 {
		return false
	}
	for _, seg := range segments {
		tokens, ok := tokenizeReadOnlySegment(seg)
		if !ok || len(tokens) == 0 {
			return false
		}
		if !isReadOnlySegmentTokens(tokens) {
			return false
		}
	}
	return true
}

func stripSafeShellRedirects(s string) string {
	s = strings.ReplaceAll(s, "2>&1", " ")
	s = strings.ReplaceAll(s, "2>/dev/null", " ")
	s = strings.ReplaceAll(s, ">/dev/null", " ")
	return s
}

// splitReadOnlyShellSegments делит команду на сегменты верхнего уровня по |, &&, ||, ; и переводам строк.
// Отклоняет подстановки команд (`...`, $(...)), subshell (...), входные перенаправления (<),
// произвольные выходные перенаправления (кроме 2>&1, >/dev/null, 2>/dev/null), фоновый запуск (&) и незакрытые кавычки.
func splitReadOnlyShellSegments(s string) ([]string, bool) {
	var segments []string
	var cur strings.Builder
	var inSingle, inDouble, escaped bool

	flush := func() bool {
		seg := strings.TrimSpace(cur.String())
		cur.Reset()
		if seg == "" {
			return false
		}
		segments = append(segments, seg)
		return true
	}

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && !inSingle {
			cur.WriteByte(ch)
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			cur.WriteByte(ch)
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			cur.WriteByte(ch)
			continue
		}
		if inSingle {
			cur.WriteByte(ch)
			continue
		}
		// Вне одинарных кавычек запрещаем подстановку команд `...` и $(...).
		if ch == '`' || (ch == '$' && i+1 < len(s) && s[i+1] == '(') {
			return nil, false
		}
		if inDouble {
			cur.WriteByte(ch)
			continue
		}
		switch ch {
		case '(', ')', '<':
			return nil, false
		case '>':
			// Разрешаем только 2>&1, >/dev/null, 2>/dev/null в границах токенов.
			if strings.HasPrefix(s[i:], ">&1") && i > 0 && s[i-1] == '2' && isTokenBoundaryBefore(s, i-1) && isTokenBoundaryAfter(s, i+3) {
				cur.WriteString(">&1")
				i += 2
				continue
			}
			if strings.HasPrefix(s[i:], ">/dev/null") && isTokenBoundaryAfter(s, i+len(">/dev/null")) {
				// Разрешаем >/dev/null и 2>/dev/null.
				if i == 0 || isTokenBoundaryBefore(s, i) || (s[i-1] == '2' && isTokenBoundaryBefore(s, i-1)) {
					cur.WriteString(">/dev/null")
					i += len(">/dev/null") - 1
					continue
				}
			}
			return nil, false
		case '&':
			if i+1 < len(s) && s[i+1] == '&' {
				if !flush() {
					return nil, false
				}
				i++
				continue
			}
			return nil, false
		case '|':
			if !flush() {
				return nil, false
			}
			if i+1 < len(s) && s[i+1] == '|' {
				i++
			}
			continue
		case ';', '\n', '\r':
			if strings.TrimSpace(cur.String()) != "" {
				if !flush() {
					return nil, false
				}
			} else if ch == ';' {
				return nil, false
			}
			continue
		default:
			cur.WriteByte(ch)
		}
	}
	if escaped || inSingle || inDouble {
		return nil, false
	}
	if strings.TrimSpace(cur.String()) != "" {
		if !flush() {
			return nil, false
		}
	}
	return segments, true
}

func isTokenBoundaryBefore(s string, idx int) bool {
	if idx <= 0 {
		return true
	}
	switch s[idx-1] {
	case ' ', '\t', '\n', '\r', ';', '|', '&':
		return true
	default:
		return false
	}
}

func isTokenBoundaryAfter(s string, idx int) bool {
	if idx >= len(s) {
		return true
	}
	switch s[idx] {
	case ' ', '\t', '\n', '\r', ';', '|', '&':
		return true
	default:
		return false
	}
}

func tokenizeReadOnlySegment(seg string) ([]string, bool) {
	var tokens []string
	var cur strings.Builder
	var inSingle, inDouble, escaped, hasToken bool

	push := func() {
		if !hasToken {
			return
		}
		tok := cur.String()
		cur.Reset()
		hasToken = false
		if tok == "2>&1" || tok == ">/dev/null" || tok == "2>/dev/null" {
			return
		}
		tokens = append(tokens, tok)
	}

	for i := 0; i < len(seg); i++ {
		ch := seg[i]
		if escaped {
			cur.WriteByte(ch)
			hasToken = true
			escaped = false
			continue
		}
		if ch == '\\' && !inSingle {
			escaped = true
			hasToken = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			hasToken = true
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			hasToken = true
			continue
		}
		if !inSingle && !inDouble && (ch == ' ' || ch == '\t') {
			push()
			continue
		}
		cur.WriteByte(ch)
		hasToken = true
	}
	if escaped || inSingle || inDouble {
		return nil, false
	}
	push()
	return tokens, true
}

func isReadOnlySegmentTokens(tokens []string) bool {
	if len(tokens) == 0 {
		return false
	}
	// Запрещаем произвольные VAR=val префиксы перед командой (например GIT_EXTERNAL_DIFF=... git diff).
	cmd := tokens[0]
	args := tokens[1:]

	// Запрещаем произвольные пути вроде ./ls в качестве read-only команды.
	if strings.Contains(cmd, "/") {
		return false
	}

	switch cmd {
	case "cd":
		return len(args) <= 1
	case "git":
		return isReadOnlyGitArgs(args)
	case "docker":
		return isReadOnlyDockerArgs(args)
	case "go":
		return isReadOnlyGoArgs(args)
	case "find":
		for _, a := range args {
			switch a {
			case "-delete", "-exec", "-execdir", "-ok", "-okdir", "-fprint", "-fprint0", "-fprintf", "-fls":
				return false
			}
		}
		return true
	case "rg":
		for _, a := range args {
			if a == "--" {
				break
			}
			if a == "--pre" || strings.HasPrefix(a, "--pre=") || a == "--pre-glob" || strings.HasPrefix(a, "--pre-glob=") {
				return false
			}
		}
		return true
	case "sort":
		for _, a := range args {
			if a == "--" {
				break
			}
			if a == "--output" || strings.HasPrefix(a, "--output=") {
				return false
			}
			if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsRune(a[1:], 'o') {
				return false
			}
		}
		return true
	case "env":
		for _, a := range args {
			if !strings.HasPrefix(a, "-") {
				return false
			}
		}
		return true
	case "date":
		for _, a := range args {
			if a == "-s" || a == "--set" || strings.HasPrefix(a, "--set=") {
				return false
			}
		}
		return true
	case "ls", "cat", "head", "tail", "grep", "egrep", "fgrep",
		"wc", "stat", "file", "pwd", "which", "type", "uname", "ps", "lsof",
		"printenv", "echo", "printf", "uniq", "cut", "tr", "diff",
		"shasum", "sha256sum", "md5sum", "jq":
		return true
	default:
		return false
	}
}

func isReadOnlyGitArgs(args []string) bool {
	i := 0
	for i < len(args) {
		a := args[i]
		if a == "-C" {
			i += 2
			continue
		}
		if a == "--no-pager" {
			i++
			continue
		}
		break
	}
	if i >= len(args) {
		return false
	}
	sub := args[i]
	rest := args[i+1:]
	for _, a := range rest {
		if a == "--" {
			break
		}
		if a == "--output" || strings.HasPrefix(a, "--output=") {
			return false
		}
	}
	switch sub {
	case "status", "diff", "log", "show", "rev-parse", "merge-base",
		"ls-files", "ls-tree", "cat-file", "rev-list", "describe":
		return true
	case "worktree":
		return len(rest) >= 1 && rest[0] == "list"
	case "branch":
		listMode := false
		for _, a := range rest {
			switch a {
			case "-d", "-D", "-m", "-M", "-f", "-c", "-C",
				"--delete", "--move", "--copy", "--force",
				"--set-upstream-to", "--unset-upstream", "--edit-description",
				"add", "remove", "set-url", "rename", "prune":
				return false
			case "--list", "-l", "--contains", "--no-contains", "--merged", "--no-merged", "--points-at":
				listMode = true
			}
			if strings.HasPrefix(a, "--set-upstream-to=") || strings.HasPrefix(a, "--delete") {
				return false
			}
			if !strings.HasPrefix(a, "-") && !listMode {
				return false
			}
		}
		return true
	case "tag":
		listMode := false
		for _, a := range rest {
			switch a {
			case "-d", "-D", "-m", "-M", "-f", "-a", "-s", "-u", "-F",
				"--delete", "--force", "--annotate", "--sign",
				"add", "remove", "set-url", "rename", "prune":
				return false
			case "-l", "--list", "--contains", "--no-contains", "--merged", "--no-merged", "--points-at":
				listMode = true
			}
			if !strings.HasPrefix(a, "-") && !listMode {
				return false
			}
		}
		return true
	case "remote":
		if len(rest) == 0 {
			return true
		}
		for _, a := range rest {
			switch a {
			case "-d", "-D", "-m", "-M", "-f",
				"add", "remove", "rm", "set-url", "rename", "prune", "set-head", "set-branches", "update":
				return false
			}
		}
		switch rest[0] {
		case "-v", "--verbose", "show", "get-url":
			return true
		default:
			return false
		}
	default:
		return false
	}
}

func isReadOnlyDockerArgs(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "ps", "images", "logs", "inspect", "stats", "version", "info":
		return true
	case "network", "volume":
		return len(args) >= 2 && args[1] == "ls"
	case "compose":
		if len(args) < 2 {
			return false
		}
		switch args[1] {
		case "ps", "logs":
			return true
		case "config":
			for _, a := range args[2:] {
				if a == "--" {
					break
				}
				if a == "--output" || strings.HasPrefix(a, "--output=") {
					return false
				}
				if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsRune(a[1:], 'o') {
					return false
				}
			}
			return true
		default:
			return false
		}
	default:
		return false
	}
}

func isReadOnlyGoArgs(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "version", "list", "doc":
		return true
	case "env":
		for _, a := range args[1:] {
			if a == "-w" || a == "-u" || strings.HasPrefix(a, "-w=") || strings.HasPrefix(a, "-u=") {
				return false
			}
		}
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
