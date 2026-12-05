# Предложение: Переход на Pull-загрузку материалов агентом и легкую проверку сервера на каждом BeforeTurn

## Why

Автоматическая выгрузка `.context/materials/*.md` со стороны `harnessd` через `/api/v1/context/pack` (с эмбеддингами Ollama) на `SessionStart` и первом `BeforeTurn` создает три проблемы:
1. На старте сессии демон не знает реальную подзадачу агента и собирает шумные файлы по имени репозитория или приветствию.
2. Запрос с эмбеддингами тормозит первый ответ агента на 3-5 секунд.
3. На диске появляются дублирующиеся и устаревающие копии материалов, хотя агент сам умеет делать точные запросы через `ctx agent pack`, `ctx agent search`, `ctx agent spec get` и `ctx agent proposal list`.

При этом важно, чтобы на каждом ходе (`BeforeTurn`) `harnessd` быстро проверял `control-plane`: если ничего нового на сервере не появилось — ход проходит тихо и быстро без лишнего шума; если коллега утвердил новое решение или обновил спецификацию — агент сразу получает короткий сигнал о дельте.

## What Changes

1. Убрать авто-материализацию `.context/materials/` (`ensureSessionMaterials`) из `handleSessionStart` и `handleBeforeTurn` в `internal/harness/engine.go`.
2. Добавить легкий callback `OnCheckHubUpdates(ctx, sess) (*HubSnapshot, error)` в `EngineCallbacks` и его реализацию в `internal/harness/daemon.go` (быстрые чтения `GET /api/v1/specs` и `GET /api/v1/proposals?status=approved` без Ollama и эмбеддингов):
   - Вызывается на каждом `BeforeTurn` (и на `SessionStart` для фиксации базового снимка).
   - Если новых утвержденных предложений и измененных спецификаций нет — ничего лишнего в `InjectContext` не добавляется.
   - Если появились новые утвержденные решения или обновились спецификации — в `InjectContext` добавляется короткая строка `Team hub updated: ...` с подсказкой забрать детали через `ctx agent`, а при изменении закрепленной удаленной спецификации выставляется `SPEC DRIFT`.
   - При недоступности `control-plane` ошибка не блокирует ход (best-effort).
3. Переименовать локальный служебный каталог состояния worktree из `.context/` в `.ctx/` (оставив `.ctx/session.json` и `admission.json`, с fallback-чтением устаревшего `.context/` для совместимости с существующими worktree) и добавить `/.ctx/` в `.gitignore` и `.git/info/exclude`.
4. Обновить тесты и инструкции навыка `.agents/skills/sdd-harness/`.

## Boundaries & Constraints

- **Always:**
  - Сохранять `MaterializeContext` и `fetchContextPack` для явных операций (`ctx sync`, `ctx worktree sync`, recovery cursor), не ломая существующие контракты.
  - Выдерживать жесткий короткий таймаут (`<= 1.2s`) проверки `control-plane` на `BeforeTurn`, чтобы не тормозить интерактивный цикл.
- **Never:**
  - Не запускать векторный поиск / Ollama из `BeforeTurn`.
  - Не блокировать `BeforeTurn` при оффлайн `control-plane`.

## Impact

- `internal/harness/engine.go`
- `internal/harness/daemon.go`
- `internal/harness/harness_test.go`
- `.agents/skills/sdd-harness/{SKILL.md,step-01-brief-and-route.md,step-02-spec.md}`
