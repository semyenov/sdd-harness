# Возможность: remote-sdd-harness

## ADDED Requirements

### Requirement: Обнаружение локального изменения активной спецификации в фазе implement
В фазе `implement`, когда сессия закреплена за локальным изменением OpenSpec (`SpecID == ""`, непустые `SpecSlug` и `SpecSHA256`), `harnessd` MUST сравнивать актуальный SHA-256 файлов `openspec/changes/<slug>/specs/*/spec.md` с закрепленным `SpecSHA256`. При расхождении или ошибке валидации локальной спецификации `BeforeTurn` SHALL внедрять предупреждение `LOCAL SPEC CHANGED` с инструкцией переутвердить и переприкрепить спецификацию через `ctx spec repin`, а `Stop` MUST блокировать выпуск `admission` со статусом `local_spec_changed_blocks_admission`.

#### Scenario: Правка активной спецификации в фазе implement отражается на BeforeTurn и блокирует admission на Stop
- **GIVEN** сессия находится в фазе `implement` с закрепленным локальным изменением `demo` и его исходным `SpecSHA256`
- **WHEN** агент обновляет `openspec/changes/demo/specs/demo/spec.md` вслед за изменением реализации без переприкрепления
- **THEN** `BeforeTurn` внедряет предупреждение `LOCAL SPEC CHANGED` с командой `ctx spec repin`, а `Stop` возвращает статус `local_spec_changed_blocks_admission` и не записывает `admission.json`

#### Scenario: После переприкрепления обновленной спецификации Stop-шлюз снова выпускает admission
- **GIVEN** агент обновил `openspec/changes/demo/specs/demo/spec.md`, а пользователь подтвердил обновление командой `ctx spec repin`
- **WHEN** выполняется `Stop` в фазе `implement` с проходящими проверками
- **THEN** `harnessd` подтверждает совпадение `SpecSHA256` и возвращает статус `admitted`

### Requirement: Закрытие вложенных маркеров аудита и разрешение shell-команд вложенных worktree
При обработке `PostToolUse` без целевого пути в аргументах `Engine` MUST искать соответствующий ожидающий маркер не только в текущей сессии, но и в зарегистрированных вложенных сессиях worktree под `sess.WorktreeRoot`, чтобы клиенты без `path` в `after_tool` не оставляли неразрешенные маркеры. Патч `pi-go` SHALL передавать аргументы инструмента (`args`) вместе с `result` в `after_tool`. При обработке `PreToolUse` для shell-команд вида `cd <nested-wt> && ...` или `git -C <nested-wt> ...` без переходов `..` `Engine` SHALL разрешать сессию указанного вложенного worktree, если в нем существует `.context/session.json`.

#### Scenario: PostToolUse без пути закрывает маркер вложенной сессии worktree
- **GIVEN** `Engine` с `AuditSpool` принял `PreToolUse` для `read` по файлу внутри `.worktrees/feat-demo` из корневого `CWD`
- **WHEN** поступает `PostToolUse` для `read` с корневым `CWD` и пустыми `ToolArgs`
- **THEN** `Engine` находит и закрывает маркер вложенной сессии, и `AuditSpool.UnresolvedMarkers()` становится пустым

#### Scenario: Shell-команда git -C во вложенном worktree оценивается по фазе вложенной сессии
- **GIVEN** корневой репозиторий находится в фазе `spec`, а `.worktrees/feat-demo` находится в фазе `implement`
- **WHEN** агент с `CWD=<repo>` вызывает `bash` с командой `git -C .worktrees/feat-demo commit -m "feat: demo"`
- **THEN** `Engine` разрешает сессию `.worktrees/feat-demo` (`phase=implement`) и возвращает `DecisionAllow`

### Requirement: Запрет обхода человеческого утверждения в PolicyEngine
`PolicyEngine` MUST отклонять shell-команды агента, пытающиеся выполнить операции человеческого утверждения или сверки аудита (`ctx spec approve`, `ctx proposal approve`, `ctx proposal reject`, `ctx audit reconcile`), во всех фазах SDD.

#### Scenario: Попытка агента вызвать ctx spec approve или ctx audit reconcile отклоняется
- **GIVEN** активная сессия агента в любой фазе SDD (`spec`, `implement` или `review`)
- **WHEN** агент вызывает shell-инструмент с командой `ctx spec approve demo --sha abc --rev 1` или `ctx audit reconcile --reason auto`
- **THEN** `PreToolUse` возвращает `DecisionDeny` с явным указанием, что команда требует ручного выполнения оператором

### Requirement: Стартовый обзор связанных worktree и задач в guidance-блоке harnessd
`buildGuidanceBlock` SHALL включать компактную сводку обнаруженных связанных worktree (`git worktree list --porcelain`: ветка, фаза, активное изменение OpenSpec и прогресс задач `done/total`) в пределах общего бюджета `<= 1800` байт, чтобы агент на первом ходе мог сразу показать пользователю активные задачи и бриф.

#### Scenario: SessionStart в корневом репозитории показывает связанный feature worktree и прогресс его задач
- **GIVEN** в репозитории существует связанный worktree `.worktrees/feat-demo` с активным изменением `demo` и `tasks.md` (1 выполненная и 2 открытые задачи)
- **WHEN** срабатывает `SessionStart` в корневом репозитории
- **THEN** `InjectContext` в пределах `<= 1800` байт содержит сводку по связанному worktree `feat/demo`, изменению `demo` и прогрессу задач `1/3`
