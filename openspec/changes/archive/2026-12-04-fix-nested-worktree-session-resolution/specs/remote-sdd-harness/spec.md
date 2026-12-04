# Возможность: remote-sdd-harness

## ADDED Requirements

### Requirement: Приоритет ближайшего .context/session.json для вложенных worktree
При разрешении SDD-сессии `Engine` MUST выбирать ближайший каталог с `.context/session.json` вверх от рабочего каталога (а для `PreToolUse`/`PostToolUse` -- от целевого пути внутри границ `cwd`), чтобы вложенный worktree `.worktrees/<name>` никогда не перехватывался сессией родительского репозитория и корректно применял правила своей фазы.

#### Scenario: Запись в openspec/ вложенного worktree из корня родительского репозитория разрешена в фазе spec
- **GIVEN** родительский репозиторий зарегистрирован в `Engine`, а в `.worktrees/feat-demo` существует `.context/session.json` с `phase="spec"`
- **WHEN** агент с `CWD=<repo>` вызывает `write_file` для `<repo>/.worktrees/feat-demo/openspec/changes/demo/proposal.md`
- **THEN** `Engine` разрешает сессию `.worktrees/feat-demo` и возвращает `DecisionAllow`

#### Scenario: Запись в production-код вложенного worktree в фазе spec по-прежнему отклоняется
- **GIVEN** в `.worktrees/feat-demo` существует `.context/session.json` с `phase="spec"`
- **WHEN** агент с `CWD=<repo>` вызывает `write_file` для `<repo>/.worktrees/feat-demo/internal/app.go`
- **THEN** `Engine` разрешает сессию `.worktrees/feat-demo` и возвращает `DecisionDeny` по правилу фазы `spec`
