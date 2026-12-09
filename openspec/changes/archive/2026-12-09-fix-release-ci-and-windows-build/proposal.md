# Proposal: Исправление Release CI и кросс-компиляции под Windows

## Why

Публикация GitHub Release `v0.1.0` упала в GitHub Actions по двум причинам:
1. На чистом runner `ubuntu-latest` не задана Git-идентичность (`user.name`/`user.email`), из-за чего тесты `cmd/ctx` и `internal/harness` с `git commit` завершаются с `fatal: empty ident name not allowed`.
2. Кросс-компиляция `cmd/ctx` под `windows/amd64` и `windows/arm64` падает в `internal/harness`:
   - `evidence.go:40` использует POSIX-флаги `syscall.O_NOFOLLOW | syscall.O_NONBLOCK`;
   - `recovery_cursor.go:96` напрямую вызывает `renameio.WriteFile`, который не собирается под Windows.

## What Changes

- Вынести открытие файла без перехода по симлинкам в платформо-зависимые хелперы `internal/harness/evidence_unix.go` (`//go:build unix`, `os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK`) и `internal/harness/evidence_windows.go` (`//go:build windows`, `os.OpenFile` после `Lstat`).
- Вынести атомарную запись файла в `internal/harness/atomic_unix.go` (`//go:build unix`, `renameio.WriteFile`) и `internal/harness/atomic_windows.go` (`//go:build windows`, `os.CreateTemp` + `Sync` + `Close` + `os.Rename`), использовать его в `recovery_cursor.go`.
- Задать `GIT_AUTHOR_NAME`, `GIT_AUTHOR_EMAIL`, `GIT_COMMITTER_NAME`, `GIT_COMMITTER_EMAIL` в шаге `Verify` в `.github/workflows/release.yml`.
- Проверить кросс-компиляцию `GOOS=windows GOARCH=amd64` и `GOOS=windows GOARCH=arm64` для `./cmd/ctx` и `./cmd/ctx-serve`, а также `ctx agent check`.

## Boundaries & Constraints

- **Always:**
  - На Unix (`darwin`, `linux`) поведение `evidence.go` (`O_NOFOLLOW|O_NONBLOCK`) и `recovery_cursor.go` (`renameio.WriteFile`) остается 100% идентичным.
  - На Windows проверка `os.Lstat` и `Mode().IsRegular()` сохраняется до открытия файла.
- **Ask First:**
  - Удаление зависимости `renameio` с Unix-платформ.
- **Never:**
  - Не ослаблять тесты в `cmd/ctx` или `internal/harness` и не отключать шаг `Verify` в `release.yml`.

## Non-Goals

- Переписывание git-хелперов во всех тестах репозитория (достаточно задать Git-идентичность в CI-окружении).
