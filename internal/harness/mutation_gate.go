package harness

import (
	"encoding/json"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const defaultMutationMinEfficacy = 0.80

var defaultMutationCriticalPrefixes = []string{
	"internal/security",
	"internal/harness",
	"internal/store",
}

// MutationGateConfig configures the pure-Go gremlins mutation testing gate.
type MutationGateConfig struct {
	MinEfficacy      float64
	CriticalPrefixes []string
}

// DefaultMutationGateConfig returns the default mutation gate configuration.
func DefaultMutationGateConfig() MutationGateConfig {
	prefixes := make([]string, len(defaultMutationCriticalPrefixes))
	copy(prefixes, defaultMutationCriticalPrefixes)
	return MutationGateConfig{
		MinEfficacy:      defaultMutationMinEfficacy,
		CriticalPrefixes: prefixes,
	}
}

// MutationResult represents the parsed outcome of a gremlins unleash run.
type MutationResult struct {
	Package    string
	Killed     int
	Lived      int
	TimedOut   int
	NotCovered int
	Efficacy   float64
	Passed     bool
}

type gremlinsJSONReport struct {
	Package           string `json:"package"`
	GoModule          string `json:"go_module"`
	Killed            *int   `json:"killed"`
	Lived             *int   `json:"lived"`
	TimedOut          *int   `json:"timed_out"`
	NotCovered        *int   `json:"not_covered"`
	MutantsKilled     *int   `json:"mutants_killed"`
	MutantsLived      *int   `json:"mutants_lived"`
	MutantsTimedOut   *int   `json:"mutants_timed_out"`
	MutantsNotCovered *int   `json:"mutants_not_covered"`
}

var (
	reGremlinsPackage    = regexp.MustCompile(`(?i)\bpackage\s*:\s*([^\s,]+)`)
	reGremlinsKilled     = regexp.MustCompile(`(?i)\bkilled\s*:\s*(\d+)`)
	reGremlinsLived      = regexp.MustCompile(`(?i)\blived\s*:\s*(\d+)`)
	reGremlinsTimedOut   = regexp.MustCompile(`(?i)\btimed[\s_-]*out\s*:\s*(\d+)`)
	reGremlinsNotCovered = regexp.MustCompile(`(?i)\bnot[\s_-]*covered\s*:\s*(\d+)`)
)

// ParseGremlinsOutput parses either JSON or text output from `gremlins unleash`
// and computes Efficacy = Killed / (Killed + Lived).
func ParseGremlinsOutput(raw string, minEfficacy float64) MutationResult {
	threshold := minEfficacy
	if threshold <= 0 {
		threshold = defaultMutationMinEfficacy
	}

	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return MutationResult{}
	}

	var res MutationResult
	if strings.HasPrefix(trimmed, "{") {
		var report gremlinsJSONReport
		if err := json.Unmarshal([]byte(trimmed), &report); err == nil {
			res.Package = mutationFirstNonEmpty(report.Package, report.GoModule)
			res.Killed = firstInt(report.MutantsKilled, report.Killed)
			res.Lived = firstInt(report.MutantsLived, report.Lived)
			res.TimedOut = firstInt(report.MutantsTimedOut, report.TimedOut)
			res.NotCovered = firstInt(report.MutantsNotCovered, report.NotCovered)
			finalizeMutationResult(&res, threshold)
			return res
		}
	}

	if m := reGremlinsPackage.FindStringSubmatch(trimmed); len(m) == 2 {
		res.Package = strings.TrimSpace(m[1])
	}
	res.Killed = extractInt(reGremlinsKilled, trimmed)
	res.Lived = extractInt(reGremlinsLived, trimmed)
	res.TimedOut = extractInt(reGremlinsTimedOut, trimmed)
	res.NotCovered = extractInt(reGremlinsNotCovered, trimmed)

	finalizeMutationResult(&res, threshold)
	return res
}

func finalizeMutationResult(res *MutationResult, threshold float64) {
	evaluated := res.Killed + res.Lived
	if evaluated <= 0 {
		res.Efficacy = 0
		res.Passed = false
		return
	}
	res.Efficacy = float64(res.Killed) / float64(evaluated)
	res.Passed = res.Efficacy >= threshold
}

func mutationFirstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func firstInt(values ...*int) int {
	for _, v := range values {
		if v != nil {
			return *v
		}
	}
	return 0
}

func extractInt(re *regexp.Regexp, s string) int {
	m := re.FindStringSubmatch(s)
	if len(m) != 2 {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0
	}
	return n
}

// ShouldRunMutationGate returns the sorted, deduplicated list of affected
// critical Go packages that require a mutation testing run.
func ShouldRunMutationGate(changedFiles []string, cfg MutationGateConfig) []string {
	prefixes := cfg.CriticalPrefixes
	if len(prefixes) == 0 {
		prefixes = defaultMutationCriticalPrefixes
	}

	normPrefixes := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		np := normalizeRelPath(p)
		if np != "" {
			normPrefixes = append(normPrefixes, np)
		}
	}

	matched := make(map[string]struct{})
	for _, f := range changedFiles {
		nf := normalizeRelPath(f)
		if nf == "" || !strings.HasSuffix(nf, ".go") {
			continue
		}
		pkg := path.Dir(nf)
		if pkg == "." || pkg == "" {
			continue
		}
		for _, prefix := range normPrefixes {
			if pkg == prefix || strings.HasPrefix(pkg, prefix+"/") {
				matched[pkg] = struct{}{}
				break
			}
		}
	}

	if len(matched) == 0 {
		return nil
	}

	out := make([]string, 0, len(matched))
	for pkg := range matched {
		out = append(out, pkg)
	}
	sort.Strings(out)
	return out
}

func normalizeRelPath(p string) string {
	s := strings.TrimSpace(p)
	if s == "" {
		return ""
	}
	s = filepath.ToSlash(s)
	s = path.Clean(s)
	s = strings.TrimPrefix(s, "./")
	s = strings.TrimPrefix(s, "/")
	if s == "." {
		return ""
	}
	return s
}
