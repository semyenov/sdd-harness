# Design: Прозрачная авторизация (`ctx auth`), диагностика (`ctx doctor`) и Web-first навигация (`ctx open`)

## Architecture & Decisions

### 1. Хранилище профилей `internal/ctxclient/credentials.go`

- Расположение файла (`CredentialsPath()`):
  1. `SDD_CREDENTIALS_PATH` (для изоляции тестов и нестандартных сред),
  2. `$XDG_CONFIG_HOME/sdd-harness/credentials.json`,
  3. `~/.config/sdd-harness/credentials.json`.
- Структура:
  ```go
  type AuthProfile struct {
      Name        string    `json:"name"`
      URL         string    `json:"url"`
      Token       string    `json:"token"`
      ActorID     string    `json:"actor_id,omitempty"`
      DisplayName string    `json:"display_name,omitempty"`
      Role        string    `json:"role,omitempty"`
      UpdatedAt   time.Time `json:"updated_at"`
  }

  type CredentialsStore struct {
      ActiveProfile string                 `json:"active_profile,omitempty"`
      Profiles      map[string]AuthProfile `json:"profiles"`
  }
  ```
- Безопасность записи:
  - каталог создается с `0o700`,
  - временный файл создается через `os.CreateTemp` с `os.Chmod(0o600)`, затем `Sync()` + `Close()` + `os.Rename`.
- Нормализация URL (`NormalizeOriginURL`): приведение схемы и хоста к нижнему регистру, удаление хвостового `/`, сравнение строго по `scheme + host`. Профиль применяется только когда его нормализованный URL совпадает с запрашиваемым `baseURL` (если `baseURL` пустой -- используется URL активного профиля).
- Валидация имени профиля: `^[a-zA-Z0-9._-]{1,64}$`.

### 2. Источник токена в `internal/ctxclient/token.go`

Добавляется `ResolveTokenWithSource(baseURL, explicitToken, searchDir string) (token string, source string)`:
1. `explicitToken` (`--token`) -> `source = "flag"`.
2. `os.Getenv("CONTROL_PLANE_TOKEN")` -> `source = "env:CONTROL_PLANE_TOKEN"`.
3. `os.Getenv("AGENT_CONTROL_PLANE_TOKEN")` -> `source = "env:AGENT_CONTROL_PLANE_TOKEN"`.
4. Активный профиль из `LoadCredentials()` (если `baseURL` совпадает по `NormalizeOriginURL` с профилем и `profile.Token != ""`) -> `source = "profile:" + profile.Name`.
5. Только для `isLoopbackURL(baseURL)`: поиск `deploy/docker/.env` вверх от `searchDir` / `cwd` / `exe` -> `source = "dotenv:" + envPath`.
6. Иначе `("", "none")`.

Существующая `ResolveLocalToken(baseURL, explicitToken, searchDir string) string` делегирует в `ResolveTokenWithSource` и сохраняет 100% обратную совместимость (при этом тесты, не имеющие `credentials.json`, работают идентично). Также `ResolveEffectiveURL` учитывает активный профиль, если `--url`, `CONTROL_PLANE_URL` и `UserConfig.ControlPlaneURL` не заданы.

### 3. Диагностика среды `internal/ctxclient/doctor.go`

Функция `RunDoctor(ctx context.Context, opts DoctorOptions) *DoctorReport` собирает структурированный отчет из независимых read-only проверок (`[]DoctorCheck`, каждый со статусом `ok` | `warn` | `fail`, кратким `Summary` и опциональной подсказкой `Hint`):
1. `control_plane`: `GET /health` с коротким таймаутом (`3s`).
2. `auth`: `ResolveTokenWithSource` + `GET /api/v1/me` (выводит `source`, `actor_id`, `role`, `executor_kind`, никогда не выводит сырой токен; при `401` дает конкретную подсказку: проверить `CONTROL_PLANE_TOKEN` или выполнить `ctx auth login`).
3. `harnessd`: `IsHarnessDaemonReachable(opts.SockPath)`.
4. `binaries`: проверяет время модификации текущего бинарника (`os.Executable`) и `harnessd` относительно времени `HEAD` коммита в `opts.Dir` (если `git log -1 --format=%ct` новее `ctx`, выдает `warn` с подсказкой `make reload-cp && make install-local`).
5. `hooks`: проверяет наличие локальных файлов хуков (`.agents/hooks.json`, `.codex/hooks.json`, `.pi-go/config.json`) в `opts.Dir`.
6. `audit_spool`: открывает `harness.OpenAuditSpool(opts.StateDir, "")` и проверяет `UnresolvedMarkers()` и `PendingCount()`; если есть неразрешенные маркеры, возвращает `fail` с подсказкой `ctx unlock`.

### 4. CLI-команды `cmd/ctx/auth_doctor.go`

- `ctx auth`:
  - `ctx auth login [--profile default] [--url ...] [--token ... | --token-stdin] [--no-verify]`: валидирует токен через `GET /api/v1/me` (если не задан `--no-verify`), сохраняет профиль с `actor_id`/`display_name`/`role`, устанавливает `active_profile`, не печатает сырой токен.
  - `ctx auth whoami [--dir .] [--json]`: выводит активный URL, источник токена, список сохраненных профилей (только метаданные без токенов) и ответ `/api/v1/me`.
  - `ctx auth switch <profile>`: переключает `active_profile` на существующий профиль.
  - `ctx auth logout [--profile <name>] [--all]`: удаляет указанный или активный профиль (либо все профили при `--all`).
- `ctx doctor [--dir .] [--state-dir /tmp] [--sock ...] [--json]`: выводит компактную таблицу статусов `[OK]` / `[WARN]` / `[FAIL]` и подсказки (или JSON при `--json`); завершается кодом `1` только при наличии `fail` (и `0` при `ok`/`warn`).
- `ctx open [section] [--print-only]`:
  - допустимые разделы: `""` / `inbox` -> `/inbox`, `tasks` -> `/tasks`, `specs` -> `/specs`, `proposals` -> `/proposals`, `events` -> `/events`.
  - строит абсолютный URL через `buildPageURL(cli.effectiveURL(), path)`.
  - при `--print-only` печатает только URL; иначе запускает системный браузер (`open` на darwin, `xdg-open` на linux) через инжектируемый `openBrowserURL` (для детерминированных unit-тестов) и печатает URL.
- Регистрация в `cmd/ctx/main.go`: добавить `Auth`, `Doctor`, `Open` в группу `Повседневные команды:` / `Утверждение и поиск:`. (Команды `ctx auth` и `ctx open` намеренно НЕ добавляются в `ctx agent`, так как управление профилями и открытие браузера -- операции человека; `ctx doctor` остается безопасной read-only командой.)

## Code Map

- `internal/ctxclient/credentials.go` -- `CredentialsStore`, `AuthProfile`, `CredentialsPath`, `LoadCredentials`, `SaveCredentials`, `NormalizeOriginURL`, CRUD профилей.
- `internal/ctxclient/token.go` -- `ResolveTokenWithSource`, интеграция `credentials.json` между env и loopback `.env`.
- `internal/ctxclient/doctor.go` -- `RunDoctor`, `DoctorOptions`, `DoctorReport`, `DoctorCheck`, проверки `control_plane`, `auth`, `harnessd`, `binaries`, `hooks`, `audit_spool`.
- `internal/ctxclient/auth_doctor_test.go` -- unit-тесты `credentials.json` (`0600`, origin matching), приоритета `ResolveTokenWithSource` и `RunDoctor`.
- `cmd/ctx/auth_doctor.go` -- `AuthCmd` (`Login`, `Whoami`, `Switch`, `Logout`), `DoctorCmd`, `OpenCmd`, безопасный запуск браузера.
- `cmd/ctx/auth_doctor_test.go` -- CLI-тесты `ctx auth login|whoami|switch|logout`, `ctx doctor --json`, `ctx open --print-only`.
- `cmd/ctx/main.go` -- 3 строки регистрации `Auth`, `Doctor`, `Open` в `CLI`.

## Spec Change Log

<!-- Append-only: фиксируйте здесь инженерные корректировки спецификации. KEEP existing entries. -->

## Review Triage Log

Все 14 подтвержденных замечаний по итогам двойного ревью (Blind Hunter + Edge Case Hunter) разобраны, исправлены и покрыты регрессионными тестами:

1. **Убран тег `env:"CONTROL_PLANE_TOKEN"` с `CLI.Token` (`cmd/ctx/main.go`)**: удалены `tokenFlagSet`, `explicitFlagToken()` и `hasTokenFlag`; `cli.Token` теперь строго отражает только флаг `--token`, тогда как `ResolveTokenWithSource` / `ResolveLocalToken` читают `CONTROL_PLANE_TOKEN` и `AGENT_CONTROL_PLANE_TOKEN` в точном приоритете; `ctx auth login` больше не подхватывает ambient `CONTROL_PLANE_TOKEN` и не конфликтует с `--token-stdin`.
2. **Устранена cross-origin утечка в `ctx auth login` (`cmd/ctx/auth_doctor.go`, `cmd/ctx/main.go`)**: `AuthLoginCmd` не наследует URL чужого активного профиля через `cli.effectiveURL()`, а разрешает `targetURL` строго по порядку `--url > CONTROL_PLANE_URL > custom UserConfig.ControlPlaneURL (нормализованное сравнение) > существующий URL того же profileName > DefaultControlPlaneURL`; `cli.effectiveURL()` также сравнивает `UserConfig.ControlPlaneURL` с `DefaultControlPlaneURL` после нормализации.
3. **Защита от симлинков и прав доступа в `SaveCredentials` (`internal/ctxclient/credentials.go`)**: проверка `os.Lstat(dir)` и `os.Lstat(path)` с отклонением симлинков и не-обычных файлов; при отсутствии sticky-бита и `(!existed || filepath.Base(dir) == "sdd-harness")` выполняется обязательный `os.Chmod(dir, 0o700)` с возвратом ошибки.
4. **Защита и нормализация в `LoadCredentials` (`internal/ctxclient/credentials.go`)**: `os.Lstat(path)` отклоняет симлинки и каталоги; для всех записей `store.Profiles` нормализуется `p.Name = key`, чтобы пропущенное `"name"` в ручном JSON не ломало `TokenSource`/`Active`/`switch`.
5. **Валидация токенов и лимит `--token-stdin` (`internal/ctxclient/credentials.go`, `cmd/ctx/auth_doctor.go`)**: `ValidateToken` отклоняет `\r`, `\n`, `\x00` и все ASCII-управляющие символы (`< 0x20`, `0x7f`) без раскрытия секрета; `--token-stdin` читает `64*1024 + 1` байт и возвращает ошибку при превышении вместо молчаливого обрезания.
6. **Очистка висячего `active_profile` в `DeleteProfile` и `ctx auth logout` (`internal/ctxclient/credentials.go`, `cmd/ctx/auth_doctor.go`)**: `DeleteProfile` очищает `ActiveProfile` даже при отсутствии ключа в `Profiles`; `ctx auth logout` сохраняет очищенное состояние и корректно выводит JSON при `--json`.
7. **Усиление `ctx auth logout` (`cmd/ctx/auth_doctor.go`)**: запрещена комбинация `--all` и `--profile`; при `--all` и синтаксически поврежденном/пустом `credentials.json` (`ErrCredentialsParse`) выполняется сброс пустым хранилищем.
8. **Строго read-only `checkAuditSpool` (`internal/ctxclient/doctor.go`)**: удален вызов `harness.OpenAuditSpool`, который создавал каталоги, вызывал `Chmod` и записывал случайный `producer_id`; проверка читает `audit_spool`, `markers/*.json` и `events/*.json` строго через `os.Stat`/`os.ReadDir`/`os.ReadFile` с fail на поврежденных маркерах и не-каталоге.
9. **Проверка хуков из подкаталогов worktree (`internal/ctxclient/doctor.go`)**: `checkWorktreeHooks` разрешает корень через `git -C dir rev-parse --show-toplevel` (с fallback на `dir` вне git-репозитория).
10. **Поиск `harnessd` в `checkBinaryFreshness` (`internal/ctxclient/doctor.go`)**: проверка по порядку `Dir(resolvedExe)/harnessd`, `Dir(exePath)/harnessd` и `exec.LookPath("harnessd")` с `filepath.EvalSymlinks` перед сравнением `ModTime()`.
11. **Гигиена секретов и валидация `/api/v1/me` (`internal/ctxclient/doctor.go`, `cmd/ctx/auth_doctor.go`)**: для любых `*APIError` выводится только `HTTP %d` без `apiErr.Body`; проверяется непустой `actor.ID` после `cl.Me()` в `AuthLoginCmd`, `AuthWhoamiCmd` и `checkControlPlaneAuth`.
12. **Проброс `executor_kind` и вывод ошибок `LoadCredentials()` (`internal/ctxclient/doctor.go`, `cmd/ctx/auth_doctor.go`)**: добавлено поле `ExecutorKind` в `DoctorOptions` и `DoctorReport`, устанавливается `cl.ExecutorKind`, `executor_kind` включен в `auth` summary; ошибки парсинга/чтения `credentials.json` больше не замалчиваются в `AuthWhoamiCmd` и `checkControlPlaneAuth`.
13. **Ограничение `isLoopbackURL` и маскирование userinfo (`internal/ctxclient/token.go`, `internal/ctxclient/credentials.go`, `internal/ctxclient/doctor.go`, `cmd/ctx/auth_doctor.go`)**: `isLoopbackURL` требует схему `http`/`https` и `u.User == nil`; `RedactURL` (`u.Redacted()`) и `SanitizeNetworkError` исключают утечку паролей из URL в `RunDoctor`, `checkControlPlaneHealth`, `AuthWhoamiCmd` и ошибках `NormalizeOriginURL`.
14. **Защита `ctx open` / `defaultOpenBrowserURL` и изоляция тестов (`cmd/ctx/auth_doctor.go`, `internal/ctxclient/token_test.go`, `cmd/ctx/main_test.go`)**: `OpenCmd` и `defaultOpenBrowserURL` отклоняют пустой hostname и `u.User != nil`, проверяют `NormalizeOriginURL`, используют `cmd.Run()` для `open` на macOS; `SDD_CREDENTIALS_PATH` изолирован в `TestResolveLocalTokenLoopbackOnly` и `initCLITestRepo`.
