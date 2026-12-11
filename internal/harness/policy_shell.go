package harness

import (
	"slices"
	"strings"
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

func isReadOnlyShellCommand(cmd string) bool {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" || strings.Contains(trimmed, "$'") {
		return false
	}
	if reDestructiveCmd.MatchString(trimmed) || reCredReadCmd.MatchString(trimmed) || hasSensitiveFileShellRead(trimmed) {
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

// hasSensitiveFileShellRead performs quote-aware tokenization across shell pipelines
// to catch reads of sensitive files (e.g. credentials.json, *.key, .env, private keys)
// even when split by shell quotes or invoked via utilities like rg, cut, awk, base64, strings, jq.
func hasSensitiveFileShellRead(cmd string) bool {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return false
	}
	for _, pipeline := range splitShellCommandsFast(trimmed) {
		for _, stage := range splitPipeStagesFast(pipeline) {
			tokens := tokenizeShellArgsLoose(stage)
			if len(tokens) == 0 {
				continue
			}
			// Check input redirections targeting sensitive files anywhere in the stage
			// (including leading or attached redirections such as `<.env cat`, `0<.env cat`, `cat<.e''nv`).
			if hasSensitiveInputRedirToken(tokens) {
				return true
			}
			unwrapped := unwrapShellTokens(tokens)
			if len(unwrapped) == 0 {
				continue
			}
			if hasSensitiveInputRedirToken(unwrapped) {
				return true
			}
			cmdName := baseCommandName(unwrapped[0])
			if !isSecretReadingShellCommand(cmdName) {
				continue
			}
			if slices.ContainsFunc(unwrapped[1:], isSensitiveShellToken) {
				return true
			}
		}
	}
	return false
}

func hasSensitiveInputRedirToken(tokens []string) bool {
	for i, tok := range tokens {
		if tok == "<" || strings.HasSuffix(tok, "<") {
			if i+1 < len(tokens) && isSensitiveShellToken(tokens[i+1]) {
				return true
			}
			continue
		}
		if idx := strings.IndexByte(tok, '<'); idx >= 0 && idx+1 < len(tok) {
			if isSensitiveShellToken(tok[idx+1:]) {
				return true
			}
		}
	}
	return false
}

const maxShellWrapperUnwrapSteps = 32

// unwrapShellTokens strips leading redirections, env assignments, and wrapper commands
// (env, sudo, command, builtin, exec, nohup, nice, time) with their flags, and expands
// `env -S` / `--split-string` payloads so obfuscation and secret-read detectors inspect
// the effective command and its arguments.
func unwrapShellTokens(tokens []string) []string {
	cur := tokens
	for step := 0; step < maxShellWrapperUnwrapSteps && len(cur) > 0; step++ {
		idx := skipShellWrappers(cur)
		if idx >= len(cur) {
			return nil
		}
		cur = cur[idx:]
		if baseCommandName(cur[0]) == "env" {
			cur = unwrapEnvWrapper(cur[1:])
			continue
		}
		return cur
	}
	return cur
}

// skipShellWrappers advances past leading redirections, env assignments (VAR=val),
// and wrapper commands (env, sudo, command, builtin, exec, nohup, nice, time) with their flags.
// If `env` uses `-S`/`--split-string`, it stops at `env` so `unwrapShellTokens` can expand it.
func skipShellWrappers(tokens []string) int {
	idx := 0
	for idx < len(tokens) {
		tok := tokens[idx]
		if skip := leadingShellRedirSkip(tok); skip > 0 {
			idx += skip
			continue
		}
		if strings.Contains(tok, "=") && !strings.HasPrefix(tok, "-") {
			idx++
			continue
		}
		switch baseCommandName(tok) {
		case "env":
			nextIdx, hasSplit := skipEnvWrapperArgs(tokens, idx+1)
			if hasSplit {
				return idx
			}
			idx = nextIdx
		case "command":
			idx = skipCommandWrapperArgs(tokens, idx+1)
		case "sudo":
			idx = skipSudoWrapperArgs(tokens, idx+1)
		case "builtin", "nohup":
			idx = skipBuiltinWrapperArgs(tokens, idx+1)
		case "exec":
			idx = skipExecWrapperArgs(tokens, idx+1)
		case "nice":
			idx = skipNiceWrapperArgs(tokens, idx+1)
		case "time":
			idx = skipTimeWrapperArgs(tokens, idx+1)
		default:
			return idx
		}
	}
	return idx
}

func leadingShellRedirSkip(tok string) int {
	if tok == "" {
		return 0
	}
	i := 0
	for i < len(tok) && tok[i] >= '0' && tok[i] <= '9' {
		i++
	}
	if i == 0 && tok[0] == '&' && len(tok) > 1 && tok[1] == '>' {
		i = 1
	}
	if i >= len(tok) || (tok[i] != '<' && tok[i] != '>') {
		return 0
	}
	op := tok[i]
	i++
	if i < len(tok) && tok[i] == op {
		i++
	}
	if i == len(tok) {
		return 2
	}
	return 1
}

func unwrapEnvWrapper(args []string) []string {
	for idx := 0; idx < len(args); {
		tok := args[idx]
		if tok == "--" {
			return args[idx+1:]
		}
		if tok == "-S" || tok == "--split-string" {
			if idx+1 >= len(args) {
				return nil
			}
			expanded := tokenizeShellArgsLoose(args[idx+1])
			spliced := make([]string, 0, len(expanded)+len(args)-(idx+2))
			spliced = append(spliced, expanded...)
			spliced = append(spliced, args[idx+2:]...)
			return spliced
		}
		if splitVal, ok := strings.CutPrefix(tok, "--split-string="); ok {
			expanded := tokenizeShellArgsLoose(splitVal)
			spliced := make([]string, 0, len(expanded)+len(args)-(idx+1))
			spliced = append(spliced, expanded...)
			spliced = append(spliced, args[idx+1:]...)
			return spliced
		}
		if strings.HasPrefix(tok, "-") && !strings.HasPrefix(tok, "--") && len(tok) > 1 {
			if sIdx := strings.IndexByte(tok[1:], 'S'); sIdx >= 0 {
				var splitVal string
				restStart := idx + 1
				if 1+sIdx+1 < len(tok) {
					splitVal = tok[1+sIdx+1:]
				} else if idx+1 < len(args) {
					splitVal = args[idx+1]
					restStart = idx + 2
				}
				expanded := tokenizeShellArgsLoose(splitVal)
				spliced := make([]string, 0, len(expanded)+len(args)-restStart)
				spliced = append(spliced, expanded...)
				spliced = append(spliced, args[restStart:]...)
				return spliced
			}
		}
		switch tok {
		case "-u", "--unset", "-C", "--chdir", "-P":
			idx += 2
			continue
		case "-", "-i", "-0", "-v", "--ignore-environment", "--null", "--debug":
			idx++
			continue
		}
		if strings.HasPrefix(tok, "--unset=") || strings.HasPrefix(tok, "--chdir=") {
			idx++
			continue
		}
		if strings.HasPrefix(tok, "-") && !strings.HasPrefix(tok, "--") && len(tok) > 1 {
			last := tok[len(tok)-1]
			if (last == 'u' || last == 'C' || last == 'P') && !strings.ContainsAny(tok[1:len(tok)-1], "uCP") {
				idx += 2
			} else {
				idx++
			}
			continue
		}
		if strings.Contains(tok, "=") && !strings.HasPrefix(tok, "-") {
			idx++
			continue
		}
		return args[idx:]
	}
	return nil
}

func skipEnvWrapperArgs(tokens []string, idx int) (int, bool) {
	for idx < len(tokens) {
		tok := tokens[idx]
		if tok == "--" {
			return idx + 1, false
		}
		if tok == "-S" || tok == "--split-string" || strings.HasPrefix(tok, "--split-string=") {
			return idx, true
		}
		if strings.HasPrefix(tok, "-") && !strings.HasPrefix(tok, "--") && len(tok) > 1 && strings.ContainsRune(tok[1:], 'S') {
			return idx, true
		}
		switch tok {
		case "-u", "--unset", "-C", "--chdir", "-P":
			idx += 2
			continue
		case "-", "-i", "-0", "-v", "--ignore-environment", "--null", "--debug":
			idx++
			continue
		}
		if strings.HasPrefix(tok, "--unset=") || strings.HasPrefix(tok, "--chdir=") {
			idx++
			continue
		}
		if strings.HasPrefix(tok, "-") && !strings.HasPrefix(tok, "--") && len(tok) > 1 {
			last := tok[len(tok)-1]
			if (last == 'u' || last == 'C' || last == 'P') && !strings.ContainsAny(tok[1:len(tok)-1], "uCP") {
				idx += 2
			} else {
				idx++
			}
			continue
		}
		if strings.Contains(tok, "=") && !strings.HasPrefix(tok, "-") {
			idx++
			continue
		}
		break
	}
	return idx, false
}

func skipCommandWrapperArgs(tokens []string, idx int) int {
	for idx < len(tokens) {
		tok := tokens[idx]
		if tok == "--" {
			return idx + 1
		}
		if strings.HasPrefix(tok, "-") && !strings.HasPrefix(tok, "--") && len(tok) > 1 {
			idx++
			continue
		}
		break
	}
	return idx
}

func skipSudoWrapperArgs(tokens []string, idx int) int {
	for idx < len(tokens) {
		tok := tokens[idx]
		if tok == "--" {
			return idx + 1
		}
		switch tok {
		case "-u", "-g", "-C", "-D", "-p", "-r", "-R", "-t", "-h", "-T", "-U",
			"--user", "--group", "--chdir", "--chroot", "--close-from", "--prompt",
			"--role", "--type", "--host", "--command-timeout", "--other-user":
			idx += 2
			continue
		}
		if strings.HasPrefix(tok, "--") {
			idx++
			continue
		}
		if strings.HasPrefix(tok, "-") && len(tok) > 1 {
			last := tok[len(tok)-1]
			if strings.ContainsRune("ugCDprRthTU", rune(last)) && !strings.ContainsAny(tok[1:len(tok)-1], "ugCDprRthTU") {
				idx += 2
			} else {
				idx++
			}
			continue
		}
		if strings.Contains(tok, "=") && !strings.HasPrefix(tok, "-") {
			idx++
			continue
		}
		break
	}
	return idx
}

func skipBuiltinWrapperArgs(tokens []string, idx int) int {
	if idx < len(tokens) && tokens[idx] == "--" {
		return idx + 1
	}
	return idx
}

func skipExecWrapperArgs(tokens []string, idx int) int {
	for idx < len(tokens) {
		tok := tokens[idx]
		if tok == "--" {
			return idx + 1
		}
		if tok == "-a" {
			idx += 2
			continue
		}
		if strings.HasPrefix(tok, "-") && !strings.HasPrefix(tok, "--") && len(tok) > 1 {
			last := tok[len(tok)-1]
			if last == 'a' && !strings.ContainsRune(tok[1:len(tok)-1], 'a') {
				idx += 2
			} else {
				idx++
			}
			continue
		}
		break
	}
	return idx
}

func skipNiceWrapperArgs(tokens []string, idx int) int {
	for idx < len(tokens) {
		tok := tokens[idx]
		if tok == "--" {
			return idx + 1
		}
		if tok == "-n" || tok == "--adjustment" {
			idx += 2
			continue
		}
		if strings.HasPrefix(tok, "--adjustment=") {
			idx++
			continue
		}
		if strings.HasPrefix(tok, "-") && !strings.HasPrefix(tok, "--") && len(tok) > 1 {
			idx++
			continue
		}
		break
	}
	return idx
}

func skipTimeWrapperArgs(tokens []string, idx int) int {
	for idx < len(tokens) {
		tok := tokens[idx]
		if tok == "--" {
			return idx + 1
		}
		if tok == "-f" || tok == "--format" || tok == "-o" || tok == "--output" {
			idx += 2
			continue
		}
		if strings.HasPrefix(tok, "--") || (strings.HasPrefix(tok, "-") && len(tok) > 1) {
			idx++
			continue
		}
		break
	}
	return idx
}

func isSecretReadingShellCommand(cmdName string) bool {
	switch cmdName {
	case "cat", "less", "more", "head", "tail", "grep", "egrep", "fgrep", "rg",
		"sed", "awk", "gawk", "mawk", "cut", "base64", "strings", "jq",
		"tr", "sort", "uniq", "diff", "wc", "xxd", "hexdump", "od", "nl", "tac", "rev",
		"openssl", "shasum", "sha256sum", "md5sum", "python", "python3", "perl", "ruby", "node":
		return true
	default:
		return strings.HasPrefix(cmdName, "python3.")
	}
}

func isSensitiveShellToken(tok string) bool {
	clean := strings.TrimSpace(tok)
	if clean == "" {
		return false
	}
	clean = strings.TrimLeft(clean, "<>")
	if clean == "" {
		return false
	}
	if isSensitiveFile(clean) {
		return true
	}
	if _, rhs, ok := strings.Cut(clean, "="); ok && rhs != "" && isSensitiveFile(rhs) {
		return true
	}
	if strings.HasPrefix(clean, "-") && !strings.HasPrefix(clean, "--") && len(clean) > 2 {
		if isSensitiveFile(clean[2:]) {
			return true
		}
	}
	return false
}

func tokenizeShellArgsLoose(stage string) []string {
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
		if tok != "" {
			tokens = append(tokens, tok)
		}
	}

	for i := 0; i < len(stage); i++ {
		ch := stage[i]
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
	push()
	return tokens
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
		if slices.ContainsFunc(args, isSensitiveShellToken) {
			return false
		}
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
		if slices.ContainsFunc(args, isSensitiveShellToken) {
			return false
		}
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
	case "cat", "head", "tail", "grep", "egrep", "fgrep",
		"wc", "stat", "file", "uniq", "cut", "tr", "diff",
		"shasum", "sha256sum", "md5sum", "jq":
		return !slices.ContainsFunc(args, isSensitiveShellToken)
	case "ls", "pwd", "which", "type", "uname", "ps", "lsof",
		"printenv", "echo", "printf":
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
