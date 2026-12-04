# Возможность: tui-cli

## ADDED Requirements

### Requirement: Архивация очищает устаревшую привязку спецификации в сессии
После успешного выполнения `ctx spec archive <change>` команда SHALL проверять `.context/session.json` в целевом каталоге и, если `spec_slug` совпадает с архивированным изменением, очищать поля привязки спецификации, сбрасывать `phase` в `spec` и обновлять `.context/brief.md`.

#### Scenario: Архивация закрепленного изменения сбрасывает сессию в фазу spec
- **GIVEN** в worktree `.context/session.json` закрепляет `spec_slug="demo"` в фазе `implement`
- **WHEN** разработчик запускает `ctx spec archive demo --dir <worktree>`
- **THEN** `openspec/changes/demo` переносится в `openspec/changes/archive/`, в `.context/session.json` очищаются `spec_slug`/`spec_sha256`/`spec_approved` и устанавливается `phase="spec"`, а `.context/brief.md` отражает очищенную привязку

### Requirement: Безопасная перепривязка фазы worktree и явный выбор спецификации
`ctx worktree phase <phase>` SHALL поддерживать опциональный флаг `--spec <change>` для явного закрепления активного локального изменения OpenSpec. При переходе в `implement` без `--spec`, если текущий `spec_slug` соответствует архивному локальному изменению в `openspec/changes/archive/*-<slug>`, `ctx` MUST NOT оставлять worktree в `implement` с неподтвержденным архивным slug: при единственном валидном активном изменении оно привязывается автоматически, иначе возвращается ошибка со списком кандидатов без записи `implement`. Неархивные Hub-привязки MUST сохраняться без перезаписи.

#### Scenario: Переход в implement с архивным spec_slug автоматически перепривязывает единственное активное изменение
- **GIVEN** `.context/session.json` закрепляет архивное изменение `task-context-assembly` (`spec_approved=false`), а в `openspec/changes/` есть единственное валидное активное изменение `russian-localization`
- **WHEN** разработчик запускает `ctx worktree phase --dir . implement`
- **THEN** `ctx` привязывает `russian-localization` с SHA-256 и `spec_approved=true`, материализует `.context/spec.md` и `.context/brief.md` и устанавливает `phase=implement`

#### Scenario: Переход в implement с архивным spec_slug при нескольких активных изменениях завершается ошибкой fail-closed
- **GIVEN** `.context/session.json` закрепляет архивное изменение, а в `openspec/changes/` существуют два валидных активных изменения (`alpha`, `beta`)
- **WHEN** разработчик запускает `ctx worktree phase --dir . implement` без `--spec`
- **THEN** `ctx` возвращает ошибку со списком `alpha` и `beta` и подсказкой `--spec <change>`, не переводя сессию в неподтвержденный `implement`

#### Scenario: Явный флаг --spec закрепляет выбранное активное изменение
- **GIVEN** в `openspec/changes/` существуют два валидных активных изменения (`alpha`, `beta`)
- **WHEN** разработчик запускает `ctx worktree phase --dir . --spec beta implement`
- **THEN** `ctx` закрепляет `beta` с `spec_approved=true` и `phase=implement`
