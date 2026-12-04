# Предложение: принудительное ведение агента по SDD-маршруту, обязательный вывод данных и автоматическая синхронизация контекста в harnessd

## Проблема

Даже при наличии глобального навыка `sdd-harness` и базовых запретов в `harnessd` агенты (`agy`, `codex`, `pi-go`) могут отклоняться от правильного SDD-маршрута, пропускать вывод статуса и работать со старым или пустым контекстом:

1. **Пропуски инжекта контекста на ходах**: `handleBeforeTurn` в `internal/harness/engine.go` ничего не инжектирует на обычном ходе (только при `SpecDrifted`, `PendingDelta` или упоминании тикета). Если клиент не вызвал `SessionStart`, контекст сжался или фаза изменилась по ходу сессии, агент теряет текущее состояние и правила фазы.
2. **Нет обязательного вывода данных и точного следующего шага**: `SessionStart` не передает детерминированный снимок состояния (`branch`, `dirty`, активные изменения в `openspec/changes/`, количество материализованных файлов и рекомендуемый следующий шаг `ctx`) и не обязывает агента выводить эти данные пользователю.
3. **Отказы `PreToolUse` не направляют на исправление**: правила CEL в `internal/harness/policy.go` запрещают недопустимую запись, но не сообщают точную корректирующую команду (`ctx spec validate`, `ctx worktree phase implement --spec <change>`).
4. **Неполная и разрушительная синхронизация контекста**:
   - `ApplyEventEffectsDurably` в `internal/harness/recovery_cursor.go` при получении SSE-событий `spec.updated` и `context.updated` вызывает `MaterializeContext` с `Materials=nil` и `PreserveMaterials=false`, фактически **стирая** `.context/materials/` вместо их обновления;
   - `handleSessionStart` не запрашивает актуальный пакет контекста (`/api/v1/context-pack`) у `control-plane`, если `.context/brief.md` отсутствует или `.context/materials/` пуст.
5. **Отсутствие `before_turn` в `pi-go`**: патч `deploy/docker/patches/pigo-enforcing-hooks.patch` перехватывает только `before_tool`, поэтому `pi-go` не получает fail-closed предпроверку хода и системный инжект состояния от `harnessd`.

## Область изменений

Изменение строго ограничено двумя опорами v1 (Remote SDD Harness и Shared Team Context):

- Детерминированная сборка и инжект компактного SDD-контракта (`worktree`, `branch`, `dirty`, `phase`, `pinned_spec`, активные изменения, открытые задачи, материалы и следующий шаг) в `SessionStart` и в `BeforeTurn` при первом ходе сессии или смене фазы/спеки/контекста, с явным требованием вывода наблюдаемых данных пользователю.
- Направляющие сообщения об отказе в `PreToolUse` (CEL-правила в `policy.go`) с точной корректирующей командой `ctx`.
- Автоматическая best-effort синхронизация контекста в `harnessd` через `POST /api/v1/context-pack`: обновление `.context/materials/` на `SessionStart` (когда контекст отсутствует/пуст) и на SSE-событиях `spec.updated` / `context.updated` с сохранением существующих материалов при недоступности `control-plane`.
- Расширение `deploy/docker/patches/pigo-enforcing-hooks.patch`, `WriteWorktreeHooks("pigo", ...)` и `deploy/docker/configs/pigo-config.json` поддержкой `before_turn` через `llmagent.BeforeModelCallback` (fail-closed при коде возврата 2 и инжект stdout в системный контекст модели).

## Non-Goals

- Ослабление fail-closed проверок секретов, границ worktree или обязательности утвержденной спецификации в фазе `implement`.
- Нарушение инварианта stdlib-only в `cmd/harness-hook`.
- Автоматическое утверждение спецификаций или предложений агентом (граница human SHA-256 approval сохраняется).
- Изменение контейнера OpenViking или прямые записи в `viking://resources/`.
