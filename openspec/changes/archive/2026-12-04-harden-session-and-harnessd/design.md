# Дизайн: надежная привязка спецификации сессии, сохранение MCP-учетных данных и жизненный цикл локального harnessd

## Владение данными и переходы состояния

### 1. Очистка привязки при архивации (`ctx spec archive`)

- `openspec.ArchiveChange(dir, change)` остается чистой файловой операцией OpenSpec.
- После успешного `ArchiveChange` команда `SpecArchiveCmd` вызывает `ctxclient.ClearArchivedSpecBinding(dir, change)`.
- Если `.context/session.json` существует и его `spec_slug == change`:
  - очищаются `spec_slug`, `spec_id`, `spec_title`, `spec_sha256`, `pinned_spec_path`, `spec_approved`, `spec_drifted` и удаляется `.context/spec.md`;
  - фаза сбрасывается в `spec`;
  - обновляются `.context/brief.md` и `.context/session.json` с сохранением `session_id`, `actor_id` и `repo_name`.
- Если `.context/session.json` отсутствует или закрепляет другой slug, `.context/` не изменяется.

### 2. Переключение фазы (`ctx worktree phase [--spec <change>] <phase>`)

- `WorktreePhaseCmd` получает опциональный флаг `--spec`, передаваемый в `ctxclient.UpdateWorktreePhaseWithSpec`.
- При `phase == implement`:
  1. Если задан `--spec`, валидируется и привязывается указанный локальный change (при ошибке возвращается явный отказ без записи `session.json`).
  2. Если `--spec` не задан, но в сессии есть `spec_slug`: проверяется локальный change `openspec/changes/<slug>`. Если его нет, проверяется архив `openspec/changes/archive/*-<slug>`:
     - при архивном `spec_slug` собираются все валидные активные изменения: одно изменение привязывается автоматически с `spec_approved=true`; при 0 или >1 активных изменениях возвращается ошибка со списком кандидатов и подсказкой `--spec` без изменения фазы;
     - при неархивном `spec_slug` (например, Hub-спеке `auth`) slug сохраняется без перезаписи.
  3. Если `spec_slug` пуст: при 1 активном изменении оно привязывается автоматически, при >1 возвращается ошибка с подсказкой `--spec`.
- Команда выводит `approved=%v` и предупреждение в `stderr`, если фаза `implement` осталась без утвержденной привязки.

### 3. Сохранение `.context/materials/` на той же спецификации

- `harness.BriefInput` получает флаг `PreserveMaterials bool`.
- При `PreserveMaterials=true` и пустом `Materials` функция `MaterializeContext` не удаляет `.context/materials/` и восстанавливает список файлов в `## Materialized Context Files` из существующего `.context/brief.md` и файлов `.context/materials/*.md`.
- `updateWorktreePhase` выставляет `PreserveMaterials=true`, если `spec_slug` не сменился.

### 4. Живая проверка сокета `harnessd`, `make agent` и сохранение MCP-заголовков

- `ctxclient.IsHarnessDaemonReachable(sockPath)` проверяет сокет через `net.DialTimeout("unix", sockPath, 200*time.Millisecond)`.
- `prepareAgentEnvironment` и `EnsureHarnessDaemon` опираются на `IsHarnessDaemonReachable` вместо `os.Stat`, корректно восстанавливая работу при битом сокете.
- `make agent-status` остается строго read-only; `make agent` поднимает `./bin/harnessd`, если в worktree есть `.agents/hooks.json` или `.codex/hooks.json`, а сокет недоступен.
- `WriteWorktreeMCP` для `agy` и `pigo` сохраняет существующие заголовки `Authorization` и `X-API-Key` для совпадающего URL сервера, если токены не переданы в параметрах вызова.

## Границы безопасности и сбоев

- `cmd/harness-hook` остается строго stdlib-only и fail-closed на `pre_tool` и `before_turn`.
- `internal/harness` остается fail-closed при отсутствии утвержденной спецификации в фазе `implement`.
- Секреты, токены и сырое содержимое `.context/session.json` не выводятся в stdout, stderr и логи.
- OpenViking остается немодифицированным внешним контейнером, доступным только по HTTP/MCP.
