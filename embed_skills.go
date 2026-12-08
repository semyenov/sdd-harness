package sddharness

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"sort"
)

//go:embed all:.agents/skills/sdd-harness/*.md
var embeddedSkillFS embed.FS

// EmbeddedSkillFS возвращает файловую систему со встроенными файлами навыка sdd-harness.
func EmbeddedSkillFS() (fs.FS, error) {
	return fs.Sub(embeddedSkillFS, ".agents/skills/sdd-harness")
}

// EmbeddedSkillSHA256 вычисляет детерминированный SHA-256 всех встроенных файлов навыка.
func EmbeddedSkillSHA256() (string, error) {
	sub, err := EmbeddedSkillFS()
	if err != nil {
		return "", err
	}
	entries, err := fs.ReadDir(sub, ".")
	if err != nil {
		return "", err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		raw, err := fs.ReadFile(sub, name)
		if err != nil {
			return "", err
		}
		h.Write([]byte(name))
		h.Write([]byte{0})
		h.Write(raw)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
