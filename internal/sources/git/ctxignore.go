package gitsource

import (
	"bufio"
	"path"
	"strings"
)

type ctxIgnoreRule struct {
	pattern  string
	negated  bool
	dirOnly  bool
	anchored bool
}

type ctxIgnoreMatcher struct {
	rules []ctxIgnoreRule
}

func parseCtxIgnore(content string) *ctxIgnoreMatcher {
	m := &ctxIgnoreMatcher{}
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		rule := ctxIgnoreRule{}
		if strings.HasPrefix(line, "!") {
			rule.negated = true
			line = strings.TrimSpace(strings.TrimPrefix(line, "!"))
			if line == "" {
				continue
			}
		}
		if strings.HasPrefix(line, "/") {
			rule.anchored = true
			line = strings.TrimPrefix(line, "/")
		}
		if strings.HasSuffix(line, "/") {
			rule.dirOnly = true
			line = strings.TrimSuffix(line, "/")
		}
		line = strings.TrimPrefix(line, "./")
		if line == "" {
			continue
		}
		if strings.Contains(line, "/") {
			rule.anchored = true
		}
		rule.pattern = line
		m.rules = append(m.rules, rule)
	}
	return m
}

func (m *ctxIgnoreMatcher) Match(rel string) bool {
	if m == nil || len(m.rules) == 0 {
		return false
	}
	norm := strings.TrimPrefix(strings.TrimSpace(rel), "./")
	norm = strings.Trim(norm, "/")
	if norm == "" || norm == "." {
		return false
	}
	ignored := false
	for _, r := range m.rules {
		if matchRule(r, norm) {
			ignored = !r.negated
		}
	}
	return ignored
}

func matchRule(r ctxIgnoreRule, norm string) bool {
	if r.dirOnly {
		parts := strings.Split(norm, "/")
		for i := 1; i < len(parts); i++ {
			prefix := strings.Join(parts[:i], "/")
			if matchAnchored(r.pattern, prefix, r.anchored) {
				return true
			}
		}
		return false
	}
	return matchAnchored(r.pattern, norm, r.anchored)
}

func matchAnchored(pattern, target string, anchored bool) bool {
	if anchored {
		return matchGlob(pattern, target)
	}
	if matchGlob(pattern, target) {
		return true
	}
	if !strings.Contains(pattern, "/") {
		for seg := range strings.SplitSeq(target, "/") {
			if ok, err := path.Match(pattern, seg); err == nil && ok {
				return true
			}
		}
	}
	return false
}

func matchGlob(pattern, target string) bool {
	if !strings.Contains(pattern, "**") {
		ok, err := path.Match(pattern, target)
		return err == nil && ok
	}
	return matchGlobSegs(strings.Split(pattern, "/"), strings.Split(target, "/"))
}

func matchGlobSegs(pat, tgt []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			pat = pat[1:]
			if len(pat) == 0 {
				return true
			}
			for i := 0; i <= len(tgt); i++ {
				if matchGlobSegs(pat, tgt[i:]) {
					return true
				}
			}
			return false
		}
		if len(tgt) == 0 {
			return false
		}
		ok, err := path.Match(pat[0], tgt[0])
		if err != nil || !ok {
			return false
		}
		pat = pat[1:]
		tgt = tgt[1:]
	}
	return len(tgt) == 0
}
