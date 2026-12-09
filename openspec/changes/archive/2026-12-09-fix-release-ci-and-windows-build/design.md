# Design: Исправление Release CI и кросс-компиляции под Windows

## Architecture

1. `internal/harness/evidence_unix.go` (`//go:build unix`): `openEvidenceFile(absPath string) (*os.File, error)` вызывает `os.OpenFile(absPath, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)`.
2. `internal/harness/evidence_windows.go` (`//go:build windows`): `openEvidenceFile(absPath string) (*os.File, error)` вызывает `os.OpenFile(absPath, os.O_RDONLY, 0)` (после `os.Lstat` и проверки `IsRegular()`).
3. `internal/harness/atomic_unix.go` (`//go:build unix`): `atomicWriteFile(path string, data []byte, perm os.FileMode) error` вызывает `renameio.WriteFile(path, data, perm)`.
4. `internal/harness/atomic_windows.go` (`//go:build windows`): `atomicWriteFile(path string, data []byte, perm os.FileMode) error` пишет во временный файл в том же каталоге (`os.CreateTemp`), вызывает `Sync()` + `Close()` и `os.Rename(tmpName, path)` (с удалением временного файла при ошибке).
5. `.github/workflows/release.yml`: добавить `GIT_AUTHOR_NAME`, `GIT_AUTHOR_EMAIL`, `GIT_COMMITTER_NAME`, `GIT_COMMITTER_EMAIL` в `env:` шага `Verify`.

## Code Map

- `internal/harness/evidence.go` -- заменить прямой `os.OpenFile(...syscall.O_NOFOLLOW...)` на `openEvidenceFile(absPath)`.
- `internal/harness/evidence_unix.go` -- Unix-реализация `openEvidenceFile`.
- `internal/harness/evidence_windows.go` -- Windows-реализация `openEvidenceFile`.
- `internal/harness/recovery_cursor.go` -- заменить `renameio.WriteFile(...)` на `atomicWriteFile(...)`.
- `internal/harness/atomic_unix.go` -- Unix-реализация `atomicWriteFile`.
- `internal/harness/atomic_windows.go` -- Windows-реализация `atomicWriteFile`.
- `.github/workflows/release.yml` -- добавить `GIT_AUTHOR_*`/`GIT_COMMITTER_*` в шаг `Verify`.

## Spec Change Log

<!-- Append-only log -->

## Review Triage Log

<!-- Append-only log -->

## Verification Strategy

- `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o /dev/null ./cmd/ctx ./cmd/ctx-serve`
- `CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -o /dev/null ./cmd/ctx`
- `ctx agent check --dir <wt>` и `ctx agent arch check --dir <wt>`.
