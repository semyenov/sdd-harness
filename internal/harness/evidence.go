package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

const maxEvidenceBytes = 32 * 1024 * 1024

// FileEvidence captures canonical path, size, and SHA-256 of a written file.
type FileEvidence struct {
	RelPath string
	SHA256  string
	Size    int64
}

// CaptureFileEvidence safely hashes a file inside worktreeRoot using O_NOFOLLOW
// and a strict 32 MiB cap, failing closed on symlinks or paths escaping root.
func CaptureFileEvidence(worktreeRoot, targetPath string) (*FileEvidence, error) {
	rel, err := resolveInsideWorktree(worktreeRoot, targetPath)
	if err != nil {
		return nil, err
	}
	absPath := filepath.Join(worktreeRoot, rel)

	f, err := os.OpenFile(absPath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("open with O_NOFOLLOW: %w", err)
	}
	defer func() { _ = f.Close() }()

	stat, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file: %s", rel)
	}
	if stat.Size() > maxEvidenceBytes {
		return nil, fmt.Errorf("file exceeds %d byte evidence limit: %s", maxEvidenceBytes, rel)
	}

	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxEvidenceBytes+1))
	if err != nil {
		return nil, err
	}
	if n > maxEvidenceBytes {
		return nil, fmt.Errorf("file grew past %d byte limit while hashing", maxEvidenceBytes)
	}
	return &FileEvidence{
		RelPath: filepath.ToSlash(rel),
		SHA256:  hex.EncodeToString(h.Sum(nil)),
		Size:    n,
	}, nil
}
