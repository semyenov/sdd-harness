# Возможность: tui-cli

## ADDED Requirements

### Requirement: Переприкрепление обновленной локальной спецификации командой ctx spec repin
CLI `ctx` SHALL предоставлять команду `ctx spec repin [<change>] --dir <dir>`, которая валидирует обновленное активное изменение в `openspec/changes/<change>/`, пересчитывает его SHA-256, обновляет `.context/spec.md` и `.context/session.json` (`SpecSHA256`, `SpecApproved=true`, `SpecDrifted=false`), сохраняет `.context/materials/` и выводит прежний и новый SHA-256. При обнаружении локального расхождения в фазе `implement` `ctx next` SHALL предлагать шаг `repin_spec`.

#### Scenario: ctx spec repin обновляет закрепленный SHA-256 после правки спецификации от реализации
- **GIVEN** worktree в фазе `implement` закреплен за валидным изменением `demo`, чей файл `openspec/changes/demo/specs/demo/spec.md` был изменен после перехода в `implement`
- **WHEN** разработчик выполняет `ctx spec repin demo --dir <worktree>`
- **THEN** `.context/session.json` получает новый `SpecSHA256`, `.context/spec.md` обновляется, существующие `.context/materials/` сохраняются, а `ctx next` больше не сообщает о расхождении

### Requirement: Единая архивация с очисткой привязки и синхронизацией общего контекста
Все точки архивации (`ctx spec archive`, `ctx next --run` при `archive_change` и действие архивации в `ctx tui`) SHALL использовать единую операцию `ctxclient.ArchiveChange`, которая архивирует изменение OpenSpec, сбрасывает устаревшую привязку спецификации в `.context/session.json` с сохранением `.context/materials/` и инициирует синхронизацию источников `control-plane` (`POST /api/v1/sources/sync`), если не указан флаг `--no-sync`. Недоступность `control-plane` SHALL отображаться предупреждением без отмены выполненной локальной архивации.

#### Scenario: Архивация через ctx spec archive очищает привязку и вызывает синхронизацию control-plane
- **GIVEN** в worktree в фазе `implement` закреплено валидное изменение `demo`, а `control-plane` доступен
- **WHEN** выполняется `ctx spec archive demo --dir <worktree>`
- **THEN** изменение архивируется в `openspec/changes/archive/`, привязка в `.context/session.json` сбрасывается в `phase=spec` с сохранением `.context/materials/`, и отправляется запрос `POST /api/v1/sources/sync`

#### Scenario: Архивация через ctx next --run использует ту же очистку привязки и синхронизацию
- **GIVEN** в worktree проверки пройдены, рабочее дерево чистое и `ctx next` рекомендует `archive_change`
- **WHEN** выполняется `ctx next --dir <worktree> --run`
- **THEN** изменение архивируется через единую `ctxclient.ArchiveChange`, очищая привязку сессии и запуская синхронизацию `control-plane`

### Requirement: Команда явной синхронизации контекста worktree и автозапуск локального harnessd
CLI `ctx` SHALL предоставлять подкоманду `ctx worktree sync --dir <dir> [--spec <slug>]` для ручного обновления `.context/{brief.md,spec.md,materials/}` из `control-plane`. Цель `make install-local` на macOS SHALL устанавливать LaunchAgent `io.sdd-harness.harnessd`, запускающий `harnessd` через локальный скрипт-обертку без хранения секретов в plist-файле или Git.

#### Scenario: ctx worktree sync обновляет .context/brief.md и .context/materials/
- **GIVEN** worktree с `.context/session.json` и доступный `control-plane`, возвращающий пакет материалов
- **WHEN** разработчик запускает `ctx worktree sync --dir <worktree>`
- **THEN** `.context/materials/` и `.context/brief.md` обновляются без загрязнения `git status`
