# Шаг 0: Brownfield Context Discovery (первичный сбор контекста)

**Цель:** детерминированно собрать базовый контекст brownfield-репозитория после `ctx init`, подготовить черновики `openspec/architecture.yaml`, компактного `AGENTS.md` и baseline-спеков в `openspec/specs/`, провалидировать их и утвердить через `CHECKPOINT` до синхронизации в `CTX Hub` и `OpenViking`.

## Правила

- **НИКОГДА** не перечитывайте слепо все дерево файлов: начинайте с `ctx agent discover --dir .`.
- **НИКОГДА** не читайте и не включайте в артефакты `.env*`, `credentials.json`, `.ctx/session.json`, `*.pem`, `*.key`, токены или учетные данные.
- **НИКОГДА** не запускайте `ctx agent sync` до явного утверждения человеком на `CHECKPOINT`.

## 1. Инициализация, диагностика и read-only сканирование

Если репозиторий еще не подключен к CTX, оператор выполняет `ctx init` и `ctx doctor --brownfield`. Проверьте `base_branch` (`develop`/`main`), `.ctxignore` и (при мультирепо) `ctx repo list`.

Затем выполните один read-only вызов сканера:
```bash
ctx agent discover --dir .
```
Из отчета зафиксируйте `DiscoveryState` (`needs_discovery` / `partial`), `missing_artifacts`, языки, точки входа, модули, БД/миграции, тесты, CI и интеграции.

## 2. Точечное чтение ключевых файлов

Прочитайте только минимальный набор (5-10 файлов): `README.md`, основные манифесты (`go.mod`, `package.json`, `Makefile`, `Dockerfile` и т.п.) и 1-3 ключевые точки входа. Неясные границы выносите как открытые вопросы на `CHECKPOINT`.

## 3. Подготовка черновиков трех базовых артефактов

Подготовьте только отсутствующие или требующие уточнения артефакты в `<wt>`:
1. **`openspec/architecture.yaml` (C4-манифест):** `c1`, `containers`, `components` с `packages` и `allowed_imports` (можно начать с `ctx agent arch init --dir <wt>`). Проверьте через `ctx agent arch check --dir <wt>`.
2. **Компактный `AGENTS.md` (<= 150 строк / <= 1500 токенов):** только нетривиальные инварианты архитектуры, команды сборки/тестов/верификации, рантайм-ловушки и границы безопасности.
3. **Sharded baseline-спеки в `openspec/specs/<capability>/spec.md`:** 1-5 компактных файлов с требованиями RFC 2119 и сценариями `GIVEN/WHEN/THEN`. Проверьте через `ctx agent spec validate --dir <wt>`.

## 4. CHECKPOINT: обязательное утверждение человеком

Опубликуйте черновики по единому стандарту `CHECKPOINT` из `SKILL.md` (`ctx agent page create --task <uuid> --body-file <file> ...` + фоновый `ctx agent page wait --id <uuid> --timeout 2h`). В чате покажите `[Шаг 0/5 · Discovery]`, итоги `discover`, кликабельные `file://` ссылки на черновики, результаты `arch check` / `spec validate`, открытые вопросы и варианты `[A] Утвердить и синхронизировать` | `[E] Внести правки`. **ОСТАНОВИТЕСЬ (HALT).**

## 5. Синхронизация после утверждения

Только после `[A]`: закоммитьте утвержденные артефакты точными путями (без `git add -A`), выполните `ctx agent sync --dir <wt>`, затем вернитесь к `./step-01-brief-and-route.md`.
