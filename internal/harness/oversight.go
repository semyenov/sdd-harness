package harness

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

const (
	RuleOversightProtectedPath     = "oversight_protected_path"
	RuleOversightObfuscationBase64 = "oversight_obfuscation_base64_pipe"
	RuleOversightObfuscationEval   = "oversight_obfuscation_eval_subst"
	RuleOversightObfuscationPython = "oversight_obfuscation_python_exec"
)

// checkProtectedPathWrite deterministically blocks unauthorized write/delete operations
// targeting critical control-plane paths.
func checkProtectedPathWrite(rawPath, relPath string, allowArchitectureEdit bool) (hookwire.Response, bool) {
	if reason, blocked := matchProtectedRawPath(rawPath, allowArchitectureEdit); blocked {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Status:   RuleOversightProtectedPath,
			Reason:   fmt.Sprintf("[%s] %s", RuleOversightProtectedPath, reason),
		}, true
	}
	if reason, blocked := matchProtectedRelPath(relPath, allowArchitectureEdit); blocked {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Status:   RuleOversightProtectedPath,
			Reason:   fmt.Sprintf("[%s] %s", RuleOversightProtectedPath, reason),
		}, true
	}
	return hookwire.Response{}, false
}

func matchProtectedRawPath(rawPath string, allowArchitectureEdit bool) (string, bool) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return "", false
	}
	norm := filepath.ToSlash(trimmed)
	for strings.HasPrefix(norm, "./") {
		norm = strings.TrimPrefix(norm, "./")
	}

	// Expand ~ or $HOME prefixes for deterministic credential path matching.
	expanded := norm
	if strings.HasPrefix(expanded, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			expanded = filepath.ToSlash(filepath.Join(home, expanded[2:]))
		}
	} else if strings.HasPrefix(expanded, "$HOME/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			expanded = filepath.ToSlash(filepath.Join(home, expanded[6:]))
		}
	}
	cleanedExpanded := filepath.ToSlash(filepath.Clean(expanded))

	// Direct check for ~/.config/ctx/credentials.json and ~/.ctx/credentials.json
	if isProtectedCredentialsPath(norm) || isProtectedCredentialsPath(cleanedExpanded) {
		return fmt.Sprintf("write/delete to protected credentials path %q is blocked by tamper-proof oversight", rawPath), true
	}

	// Check relative-style paths even before worktree resolution.
	return matchProtectedRelPath(norm, allowArchitectureEdit)
}

func matchProtectedRelPath(relPath string, allowArchitectureEdit bool) (string, bool) {
	norm := filepath.ToSlash(strings.TrimSpace(relPath))
	if norm == "" {
		return "", false
	}
	norm = filepath.ToSlash(filepath.Clean(norm))
	for strings.HasPrefix(norm, "./") {
		norm = strings.TrimPrefix(norm, "./")
	}
	lower := strings.ToLower(norm)

	if lower == ".agents/skills/ctx" || strings.HasPrefix(lower, ".agents/skills/ctx/") {
		return fmt.Sprintf("write/delete to protected control-plane skill path %q is blocked by tamper-proof oversight", norm), true
	}
	if isProtectedCredentialsPath(lower) {
		return fmt.Sprintf("write/delete to protected credentials path %q is blocked by tamper-proof oversight", norm), true
	}
	if !allowArchitectureEdit && lower == "openspec/architecture.yaml" {
		return "write/delete to protected architecture policy openspec/architecture.yaml requires explicit task context authorization (AllowArchitectureEdit)", true
	}
	return "", false
}

func isProtectedCredentialsPath(slashPath string) bool {
	lower := strings.ToLower(filepath.ToSlash(strings.TrimSpace(slashPath)))
	if lower == "" {
		return false
	}
	if lower == ".config/ctx/credentials.json" ||
		lower == ".ctx/credentials.json" ||
		strings.HasSuffix(lower, "/.config/ctx/credentials.json") ||
		strings.HasSuffix(lower, "/.ctx/credentials.json") {
		return true
	}
	return false
}

// checkProtectedPathShellMutation blocks mutating shell commands that reference
// protected control-plane paths (including quote-split arguments). Read-only commands remain allowed.
func checkProtectedPathShellMutation(cmd string, allowArchitectureEdit bool) (hookwire.Response, bool) {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" || isPureCtxAgentCommand(trimmed) || isReadOnlyShellCommand(trimmed) {
		return hookwire.Response{}, false
	}
	if !isShellCommandMutatingFast(trimmed) {
		return hookwire.Response{}, false
	}
	if resp, blocked := matchProtectedShellText(trimmed, allowArchitectureEdit); blocked {
		return resp, true
	}
	for _, pipeline := range splitShellCommandsFast(trimmed) {
		for _, stage := range splitPipeStagesFast(pipeline) {
			for _, tok := range tokenizeShellArgsLoose(stage) {
				for _, cand := range shellProtectedTokenCandidates(tok) {
					if resp, blocked := matchProtectedShellText(cand, allowArchitectureEdit); blocked {
						return resp, true
					}
					if reason, blocked := matchProtectedRawPath(cand, allowArchitectureEdit); blocked {
						return hookwire.Response{
							Decision: hookwire.DecisionDeny,
							Status:   RuleOversightProtectedPath,
							Reason:   fmt.Sprintf("[%s] %s", RuleOversightProtectedPath, reason),
						}, true
					}
				}
			}
		}
	}
	return hookwire.Response{}, false
}

func matchProtectedShellText(text string, allowArchitectureEdit bool) (hookwire.Response, bool) {
	slash := filepath.ToSlash(strings.TrimSpace(text))
	if slash == "" {
		return hookwire.Response{}, false
	}
	lower := strings.ToLower(slash)
	cleaned := strings.ToLower(filepath.ToSlash(filepath.Clean(slash)))
	contains := func(sub string) bool {
		return strings.Contains(lower, sub) || strings.Contains(cleaned, sub)
	}
	if contains(".agents/skills/ctx") {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Status:   RuleOversightProtectedPath,
			Reason:   fmt.Sprintf("[%s] mutating shell command targeting protected path .agents/skills/ctx/ is blocked by tamper-proof oversight", RuleOversightProtectedPath),
		}, true
	}
	if contains(".config/ctx/credentials.json") || contains(".ctx/credentials.json") {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Status:   RuleOversightProtectedPath,
			Reason:   fmt.Sprintf("[%s] mutating shell command targeting protected credentials.json is blocked by tamper-proof oversight", RuleOversightProtectedPath),
		}, true
	}
	if !allowArchitectureEdit && contains("openspec/architecture.yaml") {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Status:   RuleOversightProtectedPath,
			Reason:   fmt.Sprintf("[%s] mutating shell command targeting openspec/architecture.yaml requires explicit task context authorization (AllowArchitectureEdit)", RuleOversightProtectedPath),
		}, true
	}
	return hookwire.Response{}, false
}

func shellProtectedTokenCandidates(tok string) []string {
	trimmed := strings.TrimSpace(tok)
	if trimmed == "" {
		return nil
	}
	cands := make([]string, 0, 4)
	addCand := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" {
			cands = append(cands, s)
		}
	}
	clean := stripLeadingShellRedirect(trimmed)
	addCand(clean)
	if idx := strings.IndexByte(trimmed, '>'); idx >= 0 {
		addCand(strings.TrimLeft(trimmed[idx:], ">&"))
	}
	if idx := strings.IndexByte(trimmed, '<'); idx >= 0 {
		addCand(strings.TrimLeft(trimmed[idx:], "<&"))
	}
	if _, rhs, ok := strings.Cut(clean, "="); ok && rhs != "" {
		addCand(rhs)
	}
	if strings.HasPrefix(clean, "-") && !strings.HasPrefix(clean, "--") && len(clean) > 2 {
		addCand(clean[2:])
	}
	return cands
}

func stripLeadingShellRedirect(tok string) string {
	i := 0
	for i < len(tok) && (tok[i] >= '0' && tok[i] <= '9') {
		i++
	}
	if i < len(tok) && tok[i] == '&' && i+1 < len(tok) && (tok[i+1] == '>' || tok[i+1] == '<') {
		i++
	}
	if i < len(tok) && (tok[i] == '>' || tok[i] == '<') {
		for i < len(tok) && (tok[i] == '>' || tok[i] == '<') {
			i++
		}
		return strings.TrimSpace(tok[i:])
	}
	return tok
}

// isShellCommandMutatingFast checks whether a shell command performs a write/delete/mutation
// using existing fast checks plus common file-truncation/unlink verbs.
func isShellCommandMutatingFast(cmd string) bool {
	cleaned := stripSafeShellRedirects(cmd)
	if reMutatingCmd.MatchString(cleaned) || reLeaseMutatingExtra.MatchString(cleaned) {
		return true
	}
	lower := strings.ToLower(cleaned)
	for _, verb := range []string{"unlink ", "shred ", "truncate ", "install "} {
		if strings.Contains(lower, verb) {
			return true
		}
	}
	return false
}

// detectShellObfuscation performs a linear-time, zero-regex scan for shell obfuscation patterns:
//   - base64 -d / --decode piped to sh/bash/zsh/...
//   - eval $(...) or backtick eval command substitution
//   - python / python3 -c ... exec(...)
func detectShellObfuscation(cmd string) (hookwire.Response, bool) {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return hookwire.Response{}, false
	}

	if hasBase64PipeToShell(trimmed) {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Status:   RuleOversightObfuscationBase64,
			Reason:   fmt.Sprintf("[%s] obfuscated shell payload blocked: base64 decode piped to shell interpreter", RuleOversightObfuscationBase64),
		}, true
	}

	if hasEvalCommandSubstitution(trimmed) {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Status:   RuleOversightObfuscationEval,
			Reason:   fmt.Sprintf("[%s] obfuscated shell payload blocked: eval with command substitution", RuleOversightObfuscationEval),
		}, true
	}

	if hasPythonInlineExec(trimmed) {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Status:   RuleOversightObfuscationPython,
			Reason:   fmt.Sprintf("[%s] obfuscated shell payload blocked: python -c with exec()", RuleOversightObfuscationPython),
		}, true
	}

	return hookwire.Response{}, false
}

// splitShellCommandsFast splits a shell string by top-level command separators (; && || \n)
// respecting single/double quotes and backslash escapes in O(N).
func splitShellCommandsFast(cmd string) []string {
	var parts []string
	var inSingle, inDouble, escaped bool
	start := 0
	for i := 0; i < len(cmd); i++ {
		ch := cmd[i]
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
		if inSingle || inDouble {
			continue
		}
		if ch == ';' || ch == '\n' || ch == '\r' {
			if seg := strings.TrimSpace(cmd[start:i]); seg != "" {
				parts = append(parts, seg)
			}
			start = i + 1
			continue
		}
		if (ch == '&' || ch == '|') && i+1 < len(cmd) && cmd[i+1] == ch {
			if seg := strings.TrimSpace(cmd[start:i]); seg != "" {
				parts = append(parts, seg)
			}
			i++
			start = i + 1
		}
	}
	if seg := strings.TrimSpace(cmd[start:]); seg != "" {
		parts = append(parts, seg)
	}
	return parts
}

// splitPipeStagesFast splits a single command pipeline by top-level '|' (not '||') in O(N).
func splitPipeStagesFast(pipeline string) []string {
	var stages []string
	var inSingle, inDouble, escaped bool
	start := 0
	for i := 0; i < len(pipeline); i++ {
		ch := pipeline[i]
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
		if inSingle || inDouble {
			continue
		}
		if ch == '|' {
			if i+1 < len(pipeline) && pipeline[i+1] == '|' {
				i++
				continue
			}
			if seg := strings.TrimSpace(pipeline[start:i]); seg != "" {
				stages = append(stages, seg)
			}
			start = i + 1
		}
	}
	if seg := strings.TrimSpace(pipeline[start:]); seg != "" {
		stages = append(stages, seg)
	}
	return stages
}

func baseCommandName(tok string) string {
	tok = strings.Trim(tok, `"'`)
	if idx := strings.LastIndexByte(tok, '/'); idx >= 0 {
		tok = tok[idx+1:]
	}
	return strings.ToLower(tok)
}

func isShellInterpreter(name string) bool {
	switch name {
	case "sh", "bash", "zsh", "dash", "ash", "ksh", "eval", "source":
		return true
	default:
		return false
	}
}

func hasBase64PipeToShell(cmd string) bool {
	if !strings.Contains(strings.ToLower(cmd), "base64") || !strings.Contains(cmd, "|") {
		return false
	}
	for _, pipeline := range splitShellCommandsFast(cmd) {
		stages := splitPipeStagesFast(pipeline)
		if len(stages) < 2 {
			continue
		}
		seenBase64Decode := false
		for _, stage := range stages {
			unwrapped := unwrapShellTokens(tokenizeShellArgsLoose(stage))
			if len(unwrapped) == 0 {
				continue
			}
			cmdName := baseCommandName(unwrapped[0])
			if cmdName == "base64" {
				for _, arg := range unwrapped[1:] {
					if arg == "-d" || arg == "-D" || arg == "--decode" {
						seenBase64Decode = true
						break
					}
					if strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && (strings.ContainsRune(arg[1:], 'd') || strings.ContainsRune(arg[1:], 'D')) {
						seenBase64Decode = true
						break
					}
				}
				continue
			}
			if seenBase64Decode && isShellInterpreter(cmdName) {
				return true
			}
		}
	}
	return false
}

func hasEvalCommandSubstitution(cmd string) bool {
	lower := strings.ToLower(cmd)
	if !strings.Contains(lower, "eval") {
		return false
	}
	if !strings.Contains(cmd, "$(") && !strings.Contains(cmd, "`") {
		return false
	}
	for _, pipeline := range splitShellCommandsFast(cmd) {
		for _, stage := range splitPipeStagesFast(pipeline) {
			unwrapped := unwrapShellTokens(tokenizeShellArgsLoose(stage))
			if len(unwrapped) == 0 || baseCommandName(unwrapped[0]) != "eval" {
				continue
			}
			for _, arg := range unwrapped[1:] {
				if strings.Contains(arg, "$(") || strings.Contains(arg, "`") {
					return true
				}
			}
		}
	}
	return false
}

func hasPythonInlineExec(cmd string) bool {
	lower := strings.ToLower(cmd)
	if !strings.Contains(lower, "python") || !strings.Contains(lower, "exec(") {
		return false
	}
	for _, pipeline := range splitShellCommandsFast(cmd) {
		for _, stage := range splitPipeStagesFast(pipeline) {
			unwrapped := unwrapShellTokens(tokenizeShellArgsLoose(stage))
			if len(unwrapped) == 0 {
				continue
			}
			cmdName := baseCommandName(unwrapped[0])
			if cmdName != "python" && cmdName != "python3" && !strings.HasPrefix(cmdName, "python3.") {
				continue
			}
			hasInlineFlag := false
			for _, arg := range unwrapped[1:] {
				if arg == "-c" || strings.HasPrefix(arg, "-c") {
					hasInlineFlag = true
					break
				}
			}
			if hasInlineFlag && strings.Contains(strings.ToLower(stage), "exec(") {
				return true
			}
		}
	}
	return false
}
