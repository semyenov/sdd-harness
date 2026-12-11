package sddharness

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"sort"
)

//go:embed all:.agents/skills/ctx/*.md all:.agents/skills/ctx/references/*.md
var embeddedSkillFS embed.FS

// EmbeddedSkillFS возвращает файловую систему со встроенными файлами навыка ctx.
func EmbeddedSkillFS() (fs.FS, error) {
	return fs.Sub(embeddedSkillFS, ".agents/skills/ctx")
}

// EmbeddedSkillSHA256 вычисляет детерминированный SHA-256 всех встроенных файлов навыка рекурсивно.
func EmbeddedSkillSHA256() (string, error) {
	sub, err := EmbeddedSkillFS()
	if err != nil {
		return "", err
	}
	var names []string
	if err := fs.WalkDir(sub, ".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		names = append(names, path)
		return nil
	}); err != nil {
		return "", err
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
