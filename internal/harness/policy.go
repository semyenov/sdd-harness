package harness

import (
	"errors"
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
	reCredReadCmd         = regexp.MustCompile(`(?i)(\bcat\b|\bless\b|\bhead\b|\btail\b|\bgrep\b|\bsed\b|\brg\b|\bcut\b|\bawk\b|\bbase64\b|\bstrings\b).*(\.env\b|id_rsa|id_ed25519|\.pem\b|\.key\b|credentials\.json)`)
	reMutatingCmd         = regexp.MustCompile(`(?i)(\brm\b|\bmv\b|\bcp\b|\bmkdir\b|\btouch\b|\bchmod\b|\bchown\b|\btee\b|\bsed\s+-i|\bgit\s+(add|commit|push|checkout|switch|reset|clean|apply|merge|rebase|cherry-pick|revert)|\s>\s|\s>>\s)`)
	reLeaseMutatingExtra  = regexp.MustCompile(`(?i)((?:^|[^0-9&])(?:[0-9]*)>>?\s*[^\s&]|(?:^|[;&|\s])(?:gofmt\s+-w|perl\s+-i|ruby\s+-i|python3?\s+-c|dd\s+of=))`)
	reGovernanceBypassCmd = regexp.MustCompile(`(?i)(?:^|[;&|(\s])(?:[^\s;&|]*\/)?ctx\s+(?:approve|reject|unlock|apply|spec\s+approve|proposal\s+(?:approve|reject)|audit\s+reconcile)\b`)
	reInteractiveTTYCmd   = regexp.MustCompile(`(?i)(?:^|[;&|(\s])(?:[^\s;&|]*\/)?ctx\s+(?:tui|helper|go|chat|web|start\s+[^;&|]*(?:--open|\s-o(?:\s|$)))\b`)
	rePureCtxAgentCmd     = regexp.MustCompile(`^\s*(?:"[^"]+\/ctx"|'[^']+\/ctx'|(?:[^\s;&|` + "`" + `$<>()]*\/)?ctx)\s+agent(?:\s|$)`)
)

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

	var relPaths []string
	if isWrite {
		var resp hookwire.Response
		var blocked bool
		relPaths, resp, blocked = evaluateWriteTargets(in, toolLower)
		if blocked {
			return resp
		}
	} else if rawPath := extractPath(in.ToolArgs); rawPath != "" {
		relPath, resp, blocked := evaluateReadTarget(in, isShell, rawPath)
		if blocked {
			return resp
		}
		if relPath != "" {
			relPaths = []string{relPath}
		}
	}

	if isShell && cmdText != "" {
		if resp, blocked := evaluateShellPolicy(in, cmdText); blocked {
			return resp
		}
	}

	return p.evaluateCELRules(in, toolLower, isWrite, isShell, cmdText, relPaths)
}

func evaluateReadTarget(in ToolCheckInput, isShell bool, rawPath string) (string, hookwire.Response, bool) {
	resolvedRel, err := resolveInsideWorktree(in.WorktreeRoot, rawPath)
	if err != nil {
		if !isShell && isAllowedAgentMetadataRead(rawPath) {
			return "", hookwire.Response{}, false
		}
		return "", hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Reason:   fmt.Sprintf("path boundary violation: %v", err),
		}, true
	}
	relPath := filepath.ToSlash(resolvedRel)
	if isSensitiveFile(relPath) {
		return "", hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Reason:   fmt.Sprintf("access to sensitive file %q is blocked by policy", relPath),
		}, true
	}
	return relPath, hookwire.Response{}, false
}

func evaluateWriteTargets(in ToolCheckInput, toolLower string) ([]string, hookwire.Response, bool) {
	rawPaths := extractWritePaths(toolLower, in.ToolArgs)
	if len(rawPaths) == 0 {
		if shouldFailClosedEmptyWritePath(in) {
			return nil, hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Reason:   fmt.Sprintf("write tool %q has no extractable target path; fail-closed while path guards are active", toolLower),
			}, true
		}
		return nil, hookwire.Response{}, false
	}

	allowedWritePaths := in.AllowedWritePaths
	if len(allowedWritePaths) == 0 && in.Phase == contracts.PhaseImplement && in.WorktreeRoot != "" && in.PinnedSpecPath != "" {
		resolved, err := ResolveC3WriteScope(in.WorktreeRoot, in.PinnedSpecPath, nil)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return nil, hookwire.Response{
					Decision: hookwire.DecisionDeny,
					Status:   StatusC3WriteScopeViolation,
					Reason:   fmt.Sprintf("failed to resolve C3 write-scope from openspec/architecture.yaml (fail-closed): %v", err),
				}, true
			}
		} else if len(resolved) > 0 {
			allowedWritePaths = resolved
		}
	}

	relPaths := make([]string, 0, len(rawPaths))
	for _, rawPath := range rawPaths {
		if resp, blocked := checkProtectedPathWrite(rawPath, "", in.AllowArchitectureEdit); blocked {
			return nil, resp, true
		}
		resolvedRel, err := resolveInsideWorktree(in.WorktreeRoot, rawPath)
		if err != nil {
			return nil, hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Reason:   fmt.Sprintf("path boundary violation: %v", err),
			}, true
		}
		relPath := filepath.ToSlash(resolvedRel)
		if resp, blocked := checkProtectedPathWrite("", relPath, in.AllowArchitectureEdit); blocked {
			return nil, resp, true
		}
		if resp, blocked := EvaluateProductionWriteGuard(in, relPath, true); blocked {
			return nil, resp, true
		}
		if resp, blocked := checkC3WriteScope(relPath, allowedWritePaths, in.FreezeContracts); blocked {
			return nil, resp, true
		}
		if isSensitiveFile(relPath) {
			return nil, hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Reason:   fmt.Sprintf("access to sensitive file %q is blocked by policy", relPath),
			}, true
		}
		relPaths = append(relPaths, relPath)
	}
	return relPaths, hookwire.Response{}, false
}

func shouldFailClosedEmptyWritePath(in ToolCheckInput) bool {
	// Fail closed whenever phase != implement or any path guard (SDD gate, C3 scope/freeze, or oversight) is active.
	// Tamper-proof oversight protects .agents/skills/ctx/ and credentials.json unconditionally on write tools.
	if in.Phase != contracts.PhaseImplement {
		return true
	}
	if in.EnforceSDDGate || hasOpenSpecConfig(in.WorktreeRoot) {
		return true
	}
	if len(in.AllowedWritePaths) > 0 || in.FreezeContracts || !in.AllowArchitectureEdit {
		return true
	}
	return true
}

func evaluateShellPolicy(in ToolCheckInput, cmdText string) (hookwire.Response, bool) {
	if resp, blocked := detectShellObfuscation(cmdText); blocked {
		return resp, true
	}
	if resp, blocked := checkProtectedPathShellMutation(cmdText, in.AllowArchitectureEdit); blocked {
		return resp, true
	}
	if reDestructiveCmd.MatchString(cmdText) {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Reason:   "destructive shell command blocked by policy",
		}, true
	}
	if reCredReadCmd.MatchString(cmdText) || hasSensitiveFileShellRead(cmdText) {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Reason:   "credential/secret file read blocked by policy",
		}, true
	}
	if reGovernanceBypassCmd.MatchString(cmdText) {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Reason:   "governance approval and audit reconciliation commands require manual operator execution outside agent hooks",
		}, true
	}
	if reInteractiveTTYCmd.MatchString(cmdText) {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Reason:   "interactive TTY ctx commands (tui, go, chat, start --open) are for human operators only; use non-interactive `ctx agent ...` commands",
		}, true
	}
	pureCtxAgent := isPureCtxAgentCommand(cmdText)
	readOnlyShell := isReadOnlyShellCommand(cmdText)
	if !(pureCtxAgent || readOnlyShell) {
		if in.Phase == contracts.PhaseReview {
			if isShellCommandMutatingFast(cmdText) {
				return hookwire.Response{
					Decision: hookwire.DecisionDeny,
					Reason:   "mutating shell command blocked in SDD review phase",
				}, true
			}
			return hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Reason:   "non-read-only shell command blocked in SDD review phase (fail-closed allowlist)",
			}, true
		}
		if in.Phase == contracts.PhaseSpec {
			if isShellCommandMutatingFast(cmdText) {
				return hookwire.Response{
					Decision: hookwire.DecisionDeny,
					Reason:   "mutating shell command blocked in SDD spec phase; use file tools under openspec/, specs/, or docs/",
				}, true
			}
			return hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Reason:   "non-read-only shell command blocked in SDD spec phase (fail-closed allowlist); use read-only commands or file tools under openspec/, specs/, or docs/",
			}, true
		}
	}
	return hookwire.Response{}, false
}

func (p *PolicyEngine) evaluateCELRules(in ToolCheckInput, toolLower string, isWrite, isShell bool, cmdText string, relPaths []string) hookwire.Response {
	if len(relPaths) == 0 {
		relPaths = []string{""}
	}
	pinnedSlash := filepath.ToSlash(strings.TrimPrefix(in.PinnedSpecPath, "./"))
	for _, relPath := range relPaths {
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
			"pinned_spec_path": pinnedSlash,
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
	}
	return hookwire.Response{Decision: hookwire.DecisionAllow}
}
