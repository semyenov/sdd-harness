# Предложение: Единый интерфейс агента через CLI ctx

## Why

Сейчас для прохождения полного цикла задачи агенту приходится комбинировать разнородные инструменты: прямые `curl`-запросы к `control-plane`, цепочки `git`-команд для стартового брифинга, два отдельных MCP-сервера (`sdd-control-plane` и `openviking` со сложной авторизацией и OAuth-проблемами в части клиентов), а также ручную передачу `CONTROL_PLANE_TOKEN` в shell. Перевод всех операций агента (брифинг, сборка контекста, поиск, чтение спецификаций, предложения, проверки, архивация и синхронизация) на единый CLI `ctx` радикально упрощает работу всех трех клиентов (`agy`, `codex`, `pi-go`) и устраняет зависимость от MCP и `curl`.

## What Changes

- **Новые команды `ctx` (единый агентский интерфейс):**
  - `ctx brief [--dir .] [--json]` -- единый read-only брифинг: текущий worktree/ветка/чистота, фаза SDD, закрепленная спецификация и статус дрейфа (`SPEC DRIFT` / `LOCAL SPEC CHANGED`), активные изменения OpenSpec с прогрессом `tasks.md`, связанные worktree, материализованные `.context/materials/`, рекомендуемый шаг (`Skill step` + `Next step`) и состояние `control-plane`/`OpenViking` (`status`, `postgres_ok`, `openviking_ok`). Без секретов.
  - `ctx pack <query> [--spec <slug>] [--limit 8] [--max-bytes 65536] [--full] [--json]` -- сборка гибридного пакета контекста из `control-plane` (PostgreSQL FTS + командные решения + семантический поиск OpenViking).
  - `ctx spec get <slug> [--json]` -- чтение конкретной спецификации из `control-plane`.
  - `ctx proposal create --kind <note|decision|spec_delta> --title "..." --body "..." [--spec-id ...] [--json]` -- отправка заметки/решения/дельты спецификации на ревью команде.
  - `ctx check [--dir .] [--json]` -- детерминированный запуск проверок из `.harness/checks.json` с отчетом по каждому шагу.
- **Безопасное авторазрешение локального токена в `ctx` (только для loopback):**
  - Если `--token` и `CONTROL_PLANE_TOKEN` не заданы, `ctx` проверяет `AGENT_CONTROL_PLANE_TOKEN`, а при обращении строго к loopback-адресу (`127.0.0.1`, `localhost`, `::1`) читает локальный токен из `deploy/docker/.env` без сохранения в `config.json`, без вывода секрета в stdout/stderr/логи и без отправки на не-loopback URL.
- **Упрощение подсказок `harnessd` и навыка `.agents/skills/sdd-harness/`:**
  - `buildGuidanceBlock` в `internal/harness/engine.go` заменяет список MCP-инструментов на компактную сводку единого интерфейса `CLI (ctx): ...`.
  - `SKILL.md` и `step-01`..`step-05` переводятся на работу исключительно через `ctx` для брифинга, контекста, предложений, проверок и синхронизации (без `curl` и обязательных вызовов MCP).

## Non-Goals

- Удаление MCP-серверов `control-plane` или `OpenViking` (они остаются доступными для внешних интеграций, но не требуются агенту).
- Хранение токенов в `UserConfig` (`config.json`) или печать токенов в вывод `ctx`.
- Снятие запретов `PolicyEngine` на операторские команды (`ctx spec approve`, `ctx proposal approve/reject`, `ctx audit reconcile`).
