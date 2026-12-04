# Предложение: Автоматический сквозной цикл SDD в одной сессии и синхронизация спецификации от реализации

## Why

Сейчас для полного прохождения задачи через `sdd-harness` разработчику приходится вручную переключать каталоги worktree, запускать `harnessd`, отслеживать активные задачи/worktree, отдельно запускать синхронизацию общего контекста (`control-plane` + OpenViking) после архивации и вручную разруливать ситуации, когда реализация осознанно расходится со спецификацией. Кроме того, обнаружены три практических сбоя в реальной работе:

1. `pi-go` передает в хук `after_tool` только `result` без `args` (без пути `path`), из-за чего при работе из корневого репозитория по вложенному `.worktrees/<name>` маркеры `before_tool` регистрируются во вложенной сессии, а `after_tool` ищет их в родительской и накапливает неразрешенные маркеры аудита.
2. `harnessd` запрашивает контекстный пакет по ошибочному маршруту `/api/v1/context-pack` вместо `/api/v1/context/pack`, из-за чего автоматическая материализация `.context/materials/` из `control-plane` возвращает `404`.
3. При правке активной спецификации в `openspec/changes/<change>/` в ходе реализации (`phase=implement`) система не обнаруживает расхождение между файлами на диске и закрепленным `SpecSHA256` в `.context/session.json`, а команда архивации не обновляет общий контекст и не везде сбрасывает устаревшую привязку сессии.

## What Changes

- **Стартовый обзор задач, worktree и брифа в `harnessd`**:
  - Исправить маршрут `fetchContextPack` на `POST /api/v1/context/pack` и разрешить материализацию контекста по имени репозитория даже при отсутствии активного изменения; автоматически подгружать пустые `.context/materials/` также на первом `BeforeTurn` (для клиентов без отдельного `SessionStart`).
  - Добавить в `buildGuidanceBlock` (в пределах бюджета `<= 1800` байт) компактный обзор связанных worktree (`git worktree list --porcelain`: ветка, фаза, активное изменение, счетчик `done/total` из `tasks.md`) и обязательное правило начинать интерактивную сессию с показа задач и брифа.
- **Корреляция вложенных worktree и закрытие маркеров `pi-go`**:
  - В `deploy/docker/patches/pigo-enforcing-hooks.patch` передавать в `after_tool` объединенные `args` и `result` (сохраняя `path`/`file_path`/`command` и `error`).
  - В `Engine.consumePendingAction` добавить резервный поиск ожидающего маркера во вложенных сессиях под `sess.WorktreeRoot`, чтобы `after_tool` без `path` корректно закрывал маркеры.
  - В `findNestedSessionRootForTool` поддержать безопасное распознавание shell-команд, явно нацеленных на вложенный worktree (`cd <nested-wt> && ...` или `git -C <nested-wt> ...` без `..`), чтобы работа с `.worktrees/<name>` из единой сессии агента не упиралась в фазу корневого репозитория.
  - В `PolicyEngine` явно блокировать попытки агента обходить человеческое утверждение через `ctx spec approve`, `ctx proposal approve`, `ctx proposal reject` и `ctx audit reconcile`.
- **Обратная синхронизация спецификации от реализации (spec realignment)**:
  - Вынести единый детерминированный расчет тела и SHA-256 активного изменения OpenSpec (`openspec.ChangeSpecBundle`).
  - В `harnessd` (`handleBeforeTurn` и `handleStop`) обнаруживать расхождение между локальными файлами `openspec/changes/<slug>/specs/*/spec.md` и закрепленным `SpecSHA256` в фазе `implement`, сообщать `LOCAL SPEC CHANGED` и блокировать выпуск `admission` (`local_spec_changed_blocks_admission`) до валидации и явного переприкрепления с подтверждением человека.
  - В `ctx` добавить `ctx spec repin [<change>] --dir <dir>` (и `NextStepRepinSpec` в `ctx next`) для валидации обновленного изменения, перезаписи `.context/spec.md`, обновления `SpecSHA256` в `.context/session.json` и сохранения `.context/materials/`.
- **Единая архивация и гарантированное обновление общего контекста**:
  - Добавить единую функцию `ctxclient.ArchiveChange` (архивация OpenSpec, сброс привязки сессии с сохранением `.context/materials/`, запуск `POST /api/v1/sources/sync` в `control-plane` без провала архивации при оффлайн-сервере) и подключить ее во всех трех точках: `ctx spec archive`, `ctx next --run` и `ctx tui`.
  - Добавить команду `ctx worktree sync --dir <dir> [--spec <slug>]` для явного обновления `.context/{brief.md,spec.md,materials/}` из `control-plane`.
- **Постоянная работа локального `harnessd` и обновленный общий навык**:
  - Добавить скрипт запуска локального `harnessd` (читает токен из `deploy/docker/.env` без вывода секретов) и установку macOS `LaunchAgent` (`io.sdd-harness.harnessd`) в `make install-local`.
  - Обновить `.agents/skills/sdd-harness/SKILL.md` полным автоматическим сценарием работы в одной сессии, включая контур обновления спецификации от реализации и обязательный `ctx sync` после слияния в `main`.

## Non-Goals

- Отмена обязательного подтверждения человеком для утверждения/переутверждения спецификации и финализации (`archive` + `merge` + `sync`).
- Изменение формата `openspec/specs/` или снятие заморозки `openspec/specs/` в фазе `implement`.
- Изменение `cmd/harness-hook` за пределы стандартной библиотеки Go или изменение кода OpenTUI.
