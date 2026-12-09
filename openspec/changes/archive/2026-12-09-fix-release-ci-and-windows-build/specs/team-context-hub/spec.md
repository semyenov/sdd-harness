# Delta Specification: team-context-hub

## ADDED Requirements

### Requirement: Кросс-компиляция cmd/ctx и cmd/ctx-serve под Windows и герметичный Release CI
Пакет `internal/harness` SHALL компилироваться под `GOOS=windows` (`amd64`, `arm64`) с сохранением `O_NOFOLLOW|O_NONBLOCK` и `renameio.WriteFile` на Unix-платформах, а шаг `Verify` в `.github/workflows/release.yml` SHALL задавать `GIT_AUTHOR_NAME`, `GIT_AUTHOR_EMAIL`, `GIT_COMMITTER_NAME` и `GIT_COMMITTER_EMAIL` для прохождения git-тестов на чистом GitHub Actions runner.

#### Scenario: Успешная кросс-компиляция cmd/ctx под windows/amd64 и windows/arm64
- GIVEN `internal/harness` разделяет платформо-зависимые вызовы `openEvidenceFile` и `atomicWriteFile` по build-тегам `unix` и `windows`
- WHEN выполняется `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./cmd/ctx` и `GOARCH=arm64`
- THEN обе сборки завершаются с кодом `0` без ошибок компиляции
