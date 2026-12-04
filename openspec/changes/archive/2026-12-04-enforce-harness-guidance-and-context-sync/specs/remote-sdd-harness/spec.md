# Возможность: remote-sdd-harness

## ADDED Requirements

### Requirement: Детерминированный SDD-контракт ведения и обязательный вывод данных на SessionStart и BeforeTurn
`harnessd` MUST формировать и инжектировать в модель ограниченный по размеру (<= 1800 байт) блок состояния и инструкций маршрута на `SessionStart` и на `BeforeTurn` при первом ходе сессии или при любом изменении фазы, закрепленной спецификации или активного набора изменений. Блок SHALL содержать worktree, ветку/чистоту Git, фазу SDD, статус закрепленной спецификации, активные изменения OpenSpec, число материалов в `.context/materials/`, рекомендуемый следующий шаг и явное требование выводить пользователю наблюдаемый статус и фактические результаты проверок.

#### Scenario: BeforeTurn инжектирует полный SDD-контракт при отсутствии предшествующего SessionStart или при смене фазы
- **GIVEN** сессия `harnessd` в worktree с активным изменением OpenSpec не получала `SessionStart` (или сменила фазу на диске с `spec` на `implement`)
- **WHEN** поступает событие `before_turn` с валидным промптом без секретов
- **THEN** `harnessd` возвращает `DecisionAllow` и непустой `InjectContext`, содержащий текущую фазу, статус спецификации, рекомендуемый следующий шаг и требование вывода наблюдаемых данных

#### Scenario: Повторный ход без смены состояния инжектирует компактный якорь без раздувания контекста
- **GIVEN** `harnessd` уже передал полный SDD-контракт для текущего отпечатка состояния сессии
- **WHEN** поступает следующий `before_turn` без смены фазы, спецификации, дрейфа или дельты
- **THEN** `harnessd` возвращает компактный однострочный якорь текущей фазы и следующего шага вместо повторного дублирования полного блока

### Requirement: Направляющие сообщения при отказах PreToolUse
Когда `PolicyEngine` отклоняет вызов инструмента на `PreToolUse` из-за нарушения правил фазы SDD (`spec`, `implement`, `review`), причина отказа (`Reason`) SHALL содержать точную корректирующую команду `ctx` или разрешенный шаг возврата на правильный маршрут.

#### Scenario: Попытка изменить код в фазе spec возвращает отказ с командой перехода через ctx
- **GIVEN** сессия находится в фазе `spec`
- **WHEN** агент пытается записать файл в `internal/app.go`
- **THEN** `harnessd` возвращает `DecisionDeny` с причиной, объясняющей ограничение фазы `spec` и указывающей путь через `ctx spec validate` и `ctx worktree phase implement`

### Requirement: Паритет хука before_turn для pi-go
Патч `deploy/docker/patches/pigo-enforcing-hooks.patch`, шаблон `deploy/docker/configs/pigo-config.json` и `WriteWorktreeHooks` для `pigo` SHALL подключать событие `before_turn`, обеспечивая fail-closed блокировку при коде возврата `2` и передачу stdout хука в системный контекст модели при коде возврата `0`.

#### Scenario: Конфигурация хуков worktree для pigo включает before_turn
- **GIVEN** `ctx` записывает конфигурацию хуков worktree для агента `pigo`
- **WHEN** вызывается `WriteWorktreeHooks(workDir, "pigo", hookBin, sockPath)`
- **THEN** `.pi-go/config.json` содержит запись хука `before_turn` с вызовом `harness-hook --agent=pigo --event=before_turn` наряду с `before_tool`, `after_tool` и `turn_complete`
