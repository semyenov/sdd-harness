# Capability: remote-sdd-harness

## ADDED Requirements

### Requirement: Обработка SSE-событий handoff, consult и draft_answer в harnessd
The system SHALL subscribe `harnessd` to metadata-only `task_handoff_updated` and extended `task_message_posted` (`consult`, `draft_answer`) SSE events, format concise non-sensitive notices without leaking raw message bodies, and trigger targeted wakeup (`dispatchWake`) for the recipient actor or session.

#### Scenario: harnessd доставляет компактное уведомление и пробуждает целевого участника при handoff и consult
- **GIVEN** запущен `harnessd` с подключенным SSE-потоком и зарегистрированной сессией целевого участника
- **WHEN** приходит SSE-событие `task_handoff_updated` (`status=open`) или `task_message_posted` (`kind=consult`, `hop_count=1`)
- **THEN** `harnessd` формирует метаданное уведомление (`HANDOFF` или `CONSULT (hop 1/2)`) без сырого текста тела и вызывает `dispatchWake` для целевого получателя

### Requirement: Парсинг и валидация DAG параллельных волн (owned_paths и depends_on) в OpenSpec
The system SHALL parse optional YAML frontmatter (`wave`, `owned_paths`, `depends_on`) in `openspec/changes/<slug>/proposal.md`, validate path hygiene and reject self-dependencies and dependency cycles during `openspec` validation, and compute independent-wave `owned_paths` overlaps and `blocked_by` readiness across active and archived changes.

#### Scenario: Анализатор волн выявляет пересечение owned_paths и блокирует циклические зависимости
- **GIVEN** в `openspec/changes/` одновременно активны изменения `wave-a` (`owned_paths: ["internal/api/"]`) и `wave-b` (`owned_paths: ["internal/api/handoffs.go"]`) без взаимной зависимости, а также тестовый набор с циклом `wave-x -> wave-y -> wave-x`
- **WHEN** выполняются `AnalyzeActiveWaves` и `ValidateAllActive`
- **THEN** `AnalyzeActiveWaves` сообщает о пересечении путей между `wave-a` и `wave-b` и учитывает архивные зависимости как выполненные, а `ValidateAllActive` отклоняет циклические зависимости с явным путем цикла
