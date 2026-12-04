# Предложение: надежная привязка спецификации сессии, сохранение MCP-учетных данных и жизненный цикл локального harnessd

## Проблема

В локальном SDD-процессе воспроизводятся пять связанных сбоев:

1. **Архивная спецификация остается закрепленной после `ctx spec archive`**: архивирование изменения в `openspec/changes/archive/` оставляет `.context/session.json` привязанным к заархивированному `spec_slug` с `spec_approved=false`.
2. **`ctx worktree phase implement` оставляет worktree в нерабочем состоянии**: если в `.context/session.json` сохранился заархивированный `spec_slug`, `ctx worktree phase implement` переводит фазу в `implement` с прежним неподтвержденным slug, после чего `harnessd` отклоняет все ходы агента. Также у `ctx worktree phase` отсутствует флаг `--spec` для явного выбора активного изменения.
3. **`ctx worktree phase` стирает `.context/materials/`**: `UpdateWorktreePhase` вызывает `harness.MaterializeContext` с пустым списком материалов, что удаляет `.context/materials/` и сбрасывает индекс `## Materialized Context Files` в `.context/brief.md` в `(none)`.
4. **Битый сокет и отсутствие запуска локального `harnessd`**: `prepareAgentEnvironment` проверяет сокет через `os.Stat` вместо живого подключения (`net.DialTimeout`), поэтому зависший сокет после падения демона не перезапускает `harnessd`. Дополнительно `make agent` запускает агента без проверки доступности локального `harnessd`, когда в worktree настроены хуки.
5. **Потеря заголовков авторизации MCP при `ctx chat` / `ctx go`**: `WriteWorktreeMCP` перезаписывает `.pi-go/config.json` и `.agents/mcp_config.json` без заголовков `Authorization` и `X-API-Key`, если соответствующие переменные окружения пусты, из-за чего клиенты получают `401` и уходят в ошибочный OAuth-ретрай.

## Область изменений

Изменение строго ограничено двумя опорами v1 (Remote SDD Harness и CLI/TUI):

- Очистка архивной привязки в `.context/session.json` при выполнении `ctx spec archive` (с возвратом в `phase=spec`, если архивируется закрепленный `spec_slug`).
- Флаг `--spec <change>` для `ctx worktree phase`, автоматическая перепривязка архивного локального `spec_slug` при наличии единственного валидного активного изменения, сохранение неархивных Hub-привязок и отказ (fail-closed) при неоднозначности или отсутствии активного изменения.
- Сохранение существующих `.context/materials/` и их индекса в `.context/brief.md` при смене фазы на той же спецификации.
- Проверка живой доступности Unix-сокета `harnessd` через `net.DialTimeout` в `internal/ctxclient` и автоподъем `harnessd` в цели `make agent` при наличии локальных хуков (при сохранении строго read-only поведения `make agent-status`).
- Сохранение уже существующих заголовков `Authorization` и `X-API-Key` в `WriteWorktreeMCP` для того же URL сервера, если токены не переданы в окружении.

## Non-Goals

- Ослабление fail-closed поведения `cmd/harness-hook` или `internal/harness` при недоступности `harnessd` или отсутствии утвержденной спецификации в фазе `implement`.
- Добавление сторонних зависимостей в `cmd/harness-hook` (инвариант stdlib-only сохраняется).
- Новые разделы UI, внешние ленты уведомлений и интеграции вне v1.
- Изменение контейнера OpenViking или правил governance-утверждения в `control-plane`.
