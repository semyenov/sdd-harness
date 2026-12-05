# Предложение: Максимально простой интерфейс команд ctx для человека

## Why

После выделения машинного неймспейса `ctx agent ...` верхний уровень `ctx` по-прежнему показывает человеку 16 команд, среди которых:
- дубли (`brief` и `status`, `go` и `chat`, `tui` и `ctx`);
- сырой JSON вместо человекочитаемой сводки (`ctx status`, `ctx search`);
- болезненное подтверждение предложений и спецификаций с ручным копированием 64-символьного `--sha` и `--rev` (`ctx proposal approve <id> --sha <hex>`, `ctx spec approve <slug> --sha <hex> --rev <n>`);
- две разные команды синхронизации (`ctx sync` и `ctx worktree sync`);
- служебные/plumbing-команды (`pack`, `worktree`, `audit`, `spec`, `proposal`, `chat`, `tui`), загромождающие `ctx --help`.

Человеку в терминале нужен максимально простой, короткий и предсказуемый набор из нескольких повседневных глаголов, не требующих заучивания флагов и ручного копирования SHA-256.

## What Changes

1. Упростить верхний уровень `ctx` до 9 понятных человеческих команд (с группировкой в `ctx --help` и скрытием служебных/legacy-алиасов без потери обратной совместимости):
   - `ctx` — открыть Operator TUI (или краткую справку вне TTY);
   - `ctx go [agent]` — запустить агента прямо здесь с опциональным позиционным аргументом (`ctx go`, `ctx go codex`, `ctx go agy`, `ctx go pigo`);
   - `ctx start <slug>` — создать worktree + OpenSpec (`-o`/`--open` сразу открывает агента);
   - `ctx status` — понятная человекочитаемая сводка (ветка, задачи, связанные worktree, Web Portal, число ожидающих утверждения предложений, следующий шаг; `--json` для скриптов);
   - `ctx next` — показать следующий шаг (`-r`/`--run` сразу выполнить);
   - `ctx done [change]` (алиас `ctx finish`) — завершить фичу с автоопределением активного изменения; `-m`/`--merge` сливает в `main`, синхронизирует контекст и очищает worktree/ветку (с `--no-cleanup`, если нужно оставить worktree);
   - `ctx approve [target]` и `ctx reject <id> [reason]` — интерактивное подтверждение/отклонение ожидающих предложений и черновиков спецификаций без ручного копирования SHA-256 (с предпросмотром, подтверждением `[y/N]` или `-y`/`--yes` и автоматической отправкой точного `expected_sha256` и `expected_revision`);
   - `ctx sync` — одной командой синхронизировать и `control-plane`/OpenViking, и локальный `.context/`;
   - `ctx search <query>` — чистый человекочитаемый поиск (без `$schema`, с UTF-8 обрезкой по рунам и `--json`);
   - `ctx web` — открыть Web Portal в браузере (или `-p`/`--print` только вывести URL).
2. Скрыть служебные и legacy-команды (`brief`, `pack`, `check`, `spec`, `proposal`, `worktree`, `audit`, `chat`, `tui`) из основного вывода `ctx --help` через Kong `hidden:""`, сохранив их полную работоспособность для скриптов и операторских сценариев.
3. Обновить `PolicyEngine` в `harnessd`, чтобы блокировать агентам новые человеческие governance- и UI-команды (`ctx approve`, `ctx reject`, `ctx web`, `ctx start ... -o`).

## Boundaries & Constraints

- **Always:**
  - Сохранять 100% работоспособность всех существующих команд и флагов (скрипты, Makefile, тесты, `ctx audit reconcile`, `ctx agent ...`).
  - Отправлять на `control-plane` точные `expected_sha256` (и `expected_revision` для спецификаций) из прочитанного человеком экземпляра, сохраняя оптимистичную защиту от гонок.
  - Блокировать `ctx approve`, `ctx reject`, `ctx web` и `ctx start ... -o` для ИИ-агентов в `PolicyEngine`.
- **Ask First:**
  - Не удалять существующие подкоманды верхнего уровня (только скрывать из `ctx --help`).
- **Never:**
  - Не позволять `ctx approve` автоматически утверждать без показа данных и подтверждения `[y/N]` (кроме явного флага `-y`/`--yes`).
  - Не выводить сырые токены, `.env` или `.context/session.json`.

## Impact

- `internal/ctxclient/brief.go` — добавить `PendingProposals` в `BriefControlPlaneSummary`.
- `internal/ctxclient/agent_ops.go` — экспортировать автоопределение имени активного изменения (`ResolveActiveChangeName`).
- `cmd/ctx/human_cmd.go` (новый) и `cmd/ctx/main.go` — реализовать `GoCmd`, обновленные `StatusCmd`, `SyncCmd`, `SearchCmd`, новые `DoneCmd`, `ApproveCmd`, `RejectCmd`, `WebCmd`, чистую справку и скрытие plumbing-команд.
- `internal/harness/policy.go` — расширить `reGovernanceBypassCmd` и `reInteractiveTTYCmd`.
- `cmd/ctx/main_test.go`, `cmd/ctx/tui_routing_test.go`, `internal/harness/harness_test.go` — покрыть все новые и обновленные сценарии тестами.
