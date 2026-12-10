package openspec

import (
	"bufio"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

type ctxIgnoreRule struct {
	pattern  string
	negated  bool
	dirOnly  bool
	anchored bool
}

// CtxIgnore реализует детерминированный матчер правил из корневого .ctxignore.
type CtxIgnore struct {
	rules []ctxIgnoreRule
}

// LoadCtxIgnore читает <rootDir>/.ctxignore (не более maxSafeManifestBytes).
// При отсутствии или ошибке чтения возвращается пустой матчер.
func LoadCtxIgnore(rootDir string) *CtxIgnore {
	p := filepath.Join(rootDir, ".ctxignore")
	f, err := os.Open(p)
	if err != nil {
		return &CtxIgnore{}
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxSafeManifestBytes))
	if err != nil {
		return &CtxIgnore{}
	}
	return ParseCtxIgnore(string(raw))
}

// ParseCtxIgnore разбирает содержимое .ctxignore в набор правил.
func ParseCtxIgnore(content string) *CtxIgnore {
	ci := &CtxIgnore{}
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
		ci.rules = append(ci.rules, rule)
	}
	return ci
}

// HasRules возвращает true, если матчер содержит хотя бы одно правило.
func (c *CtxIgnore) HasRules() bool {
	return c != nil && len(c.rules) > 0
}

// Match возвращает true, если относительный путь rel должен быть исключен.
func (c *CtxIgnore) Match(rel string, isDir bool) bool {
	if c == nil || len(c.rules) == 0 {
		return false
	}
	norm := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(rel)), "./")
	norm = strings.Trim(norm, "/")
	if norm == "" || norm == "." {
		return false
	}
	ignored := false
	for _, r := range c.rules {
		if matchCtxIgnoreRule(r, norm, isDir) {
			ignored = !r.negated
		}
	}
	return ignored
}

func matchCtxIgnoreRule(r ctxIgnoreRule, norm string, isDir bool) bool {
	if r.dirOnly {
		if isDir && matchPatternWithAnchoring(r.pattern, norm, r.anchored) {
			return true
		}
		// Также проверяем все родительские сегменты пути (для плоских списков файлов).
		parts := strings.Split(norm, "/")
		for i := 1; i < len(parts); i++ {
			prefix := strings.Join(parts[:i], "/")
			if matchPatternWithAnchoring(r.pattern, prefix, r.anchored) {
				return true
			}
		}
		return false
	}
	return matchPatternWithAnchoring(r.pattern, norm, r.anchored)
}

func matchPatternWithAnchoring(pattern, target string, anchored bool) bool {
	if anchored {
		return matchGlob(pattern, target)
	}
	if matchGlob(pattern, target) {
		return true
	}
	// Незакрепленный шаблон без '/' проверяется против каждого сегмента (базового имени).
	if !strings.Contains(pattern, "/") {
		for seg := range strings.SplitSeq(target, "/") {
			if ok, err := path.Match(pattern, seg); err == nil && ok {
				return true
			}
		}
	}
	return false
}

// matchGlob поддерживает '*', '?' и '**' (любое число сегментов пути).
func matchGlob(pattern, target string) bool {
	if !strings.Contains(pattern, "**") {
		ok, err := path.Match(pattern, target)
		return err == nil && ok
	}
	patSegs := strings.Split(pattern, "/")
	tgtSegs := strings.Split(target, "/")
	return matchGlobSegments(patSegs, tgtSegs)
}

func matchGlobSegments(pat, tgt []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			pat = pat[1:]
			if len(pat) == 0 {
				return true
			}
			for i := 0; i <= len(tgt); i++ {
				if matchGlobSegments(pat, tgt[i:]) {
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
