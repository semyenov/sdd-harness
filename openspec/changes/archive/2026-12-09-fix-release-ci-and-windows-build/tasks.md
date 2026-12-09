# Tasks: fix-release-ci-and-windows-build

- [x] 1. Вынести `openEvidenceFile` в `internal/harness/evidence_unix.go` и `internal/harness/evidence_windows.go`, обновить `internal/harness/evidence.go`.
- [x] 2. Вынести `atomicWriteFile` в `internal/harness/atomic_unix.go` и `internal/harness/atomic_windows.go`, обновить `internal/harness/recovery_cursor.go`.
- [x] 3. Задать `GIT_AUTHOR_NAME`/`GIT_AUTHOR_EMAIL`/`GIT_COMMITTER_NAME`/`GIT_COMMITTER_EMAIL` в шаге `Verify` в `.github/workflows/release.yml`.
- [x] 4. Проверить кросс-компиляцию `GOOS=windows` (`amd64` и `arm64`) и прогнать `ctx agent check --dir <wt>` и `ctx agent arch check --dir <wt>`.
