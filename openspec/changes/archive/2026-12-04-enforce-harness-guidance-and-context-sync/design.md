# Дизайн: принудительное ведение агента, обязательный вывод данных и синхронизация контекста в harnessd

## 1. Детерминированный SDD-контракт на SessionStart и BeforeTurn

### Источник данных и формат инжекта
В `internal/harness/engine.go` вводится внутренняя функция `buildGuidanceBlock(ctx, sess)` (ограничение размера <= 1800 байт), которая детерминированно собирает:
- `worktree`, текущую ветку Git (`branch`) и флаг незакоммиченных изменений (`dirty`);
- текущую `phase` (`spec` / `implement` / `review`), `pinned_spec` (`approved`, короткий `sha256`, `SPEC DRIFT`);
- список активных изменений в `openspec/changes/` (исключая `archive/`), количество открытых задач `- [ ]` и количество файлов в `.context/materials/`;
- вычисленный следующий шаг маршрута (например: валидировать/утвердить OpenSpec и переключить фазу `ctx worktree phase implement --dir . --spec <change>`, либо продолжить открытые задачи и выполнить проверки перед завершением, либо начать новое изменение через `ctx start <slug>`);
- обязательный контракт вывода данных пользователю:
  - на старте сессии и при смене фазы явно сообщить наблюдаемый статус (`worktree`, ветка, чистота Git, `phase`, `pinned_spec`, активные изменения, количество материалов в `.context/materials/`, рекомендуемый следующий шаг);
  - при завершении работы явно вывести фактически выполненные команды проверки и их результат;
  - следовать навыку `sdd-harness` и не обходить политики фаз.

### Дедупликация инжекта в `BeforeTurn`
В `SessionBinding` добавляется in-memory поле `LastGuidedFingerprint string` (не сериализуется в `session.json`, `json:"-"`).
Отпечаток вычисляется из `(Phase, SpecSlug, SpecSHA256, SpecApproved, SpecDrifted, LastSeenSeq, activeChangesSummary)`.
- `handleSessionStart` формирует полный блок, сохраняет отпечаток и возвращает его в `InjectContext`.
- `handleBeforeTurn` после `refreshSessionFromDisk` и fail-closed проверок (утвержденная спецификация в `implement`, сканирование секретов `gitleaks`) сравнивает текущий отпечаток с `LastGuidedFingerprint`:
  - если отпечаток изменился или `SessionStart` еще не выполнялся -- инжектирует полный блок руководства и обновляет отпечаток;
  - если отпечаток не менялся -- добавляет ультра-компактный однострочный якорь (`SDD[phase=..., spec=..., next=...]`), чтобы контекст не раздувался, но фаза и маршрут всегда оставались перед моделью, плюс любые `SPEC DRIFT`, `PendingDelta` и подсказки по тикетам.

## 2. Направляющие отказы в PreToolUse

В `internal/harness/policy.go` (`DefaultCELRules`) тексты `Reason` сохраняют существующие ключевые фразы (для обратной совместимости тестов и диагностики), но дополняются точным действием возврата на маршрут:
- `spec-only-spec-paths`: указывает завершить и проверить OpenSpec (`ctx spec validate --dir .`), получить подтверждение пользователя и переключить фазу (`ctx worktree phase implement --dir . --spec <change>`).
- `implement-freeze-approved-specs`: указывает не менять `openspec/specs/` напрямую, а оформить новое изменение в `openspec/changes/` или использовать `ctx spec archive` после завершения.
- `review-no-write`: указывает, что фаза `review` предназначена только для чтения и аудита; для правок нужно переключиться в `implement` или `spec` через `ctx worktree phase`.

## 3. Автоматическая синхронизация контекста в harnessd

### Новый callback в `EngineCallbacks` и `Daemon`
В `internal/harness/engine.go` добавляется опциональный callback:
```go
OnFetchContextPack func(ctx context.Context, sess SessionBinding) ([]ContextMaterial, error)
```
В `internal/harness/daemon.go` `NewDaemon` подключает реализацию `d.fetchContextPack(ctx, sess)`, которая с таймаутом `<= 2s` вызывает `POST /api/v1/context-pack` в `control-plane` (с `Authorization: Bearer <token>`), формируя запрос из `sess.SpecSlug`, `sess.SpecTitle` и заголовка активного `openspec/changes/*/proposal.md`.

### Точки синхронизации
1. **SSE (`ApplyEventEffectsDurably` в `internal/harness/recovery_cursor.go`)**:
   - При `EventSpecUpdated` и `EventContextUpdated` для каждой зарегистрированной сессии `harnessd` запрашивает свежие материалы через `d.fetchContextPack(ctx, sess)`.
   - Если `control-plane` вернул непустой набор материалов -- передает их в `MaterializeContext` (обновляя `.context/materials/` и `.context/brief.md`).
   - Если `control-plane` недоступен, вернул ошибку или пустой список -- вызывает `MaterializeContext` с `PreserveMaterials: true`, сохраняя существующие `.context/materials/` (никогда не стирая их в `(none)` при временном сбое).
2. **`SessionStart` (`handleSessionStart` в `internal/harness/engine.go`)**:
   - Если в worktree отсутствует `.context/brief.md` или в `.context/materials/` нет ни одного `.md` файла, и задан `OnFetchContextPack`, `harnessd` выполняет bounded (`<= 1.5s`) best-effort синхронизацию и вызывает `MaterializeContext`, чтобы агент сразу получил материализованные материалы.
   - Ошибка сети/таймаут `control-plane` на `SessionStart` не блокирует работу в офлайн-режиме: `harnessd` логирует/продолжает с локальными файлами.

## 4. Паритет `before_turn` в `pi-go`

- `deploy/docker/patches/pigo-enforcing-hooks.patch` расширяется функцией `BuildBeforeTurnCallbacks(hooks []HookConfig) []llmagent.BeforeModelCallback` (подключаемой в сборке агента `pi-go`):
  - на первом вызове модели в ходе (когда последнее сообщение в `req.Contents` от `user`) запускает хуки с `event == "before_turn"`, передавая JSON `{"event":"before_turn","data":{"cwd":...,"prompt":...}}` на stdin;
  - при коде возврата `2` возвращает ошибку блокировки (fail-closed, модель не вызывается);
  - при коде возврата `0` и непустом stdout добавляет текст в `req.Config.SystemInstruction`, доставляя системный контекст `harnessd` в модель.
- `WriteWorktreeHooks("pigo", ...)` в `internal/ctxclient/chat.go` и `deploy/docker/configs/pigo-config.json` добавляют запись `{"event": "before_turn", "command": "... --agent=pigo --event=before_turn ...", "timeout": 15}`.

## Границы безопасности и отказов

- `cmd/harness-hook` остается 100% stdlib-only.
- Секреты, токены, PII и сырой `.context/session.json` не попадают в `InjectContext`, логи и `audit_events`.
- Сетевые вызовы синхронизации контекста строго ограничены короткими таймаутами и никогда не переводят fail-closed проверки в fail-open.
- OpenViking остается немодифицированным контейнером; доступ только через `control-plane` и MCP.
