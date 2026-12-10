# Философия и концепты CTX

## 1. Почему «просто чат с агентом» ломается на масштабе команды

Собрать прототип в одиночку в чате с ИИ — быстро. Проблемы начинаются, когда в одном репозитории одновременно работают 3–10 инженеров и несколько агентных сессий (`agy`, `Codex`, `pi-go`). Тогда вскрываются четыре системных отказа:

1. **Амнезия между сессиями:** архитектурные решения тонут в чужих тредах; завтрашний агент спокойно откатит вчерашний контракт.
2. **Информационный туман:** чем больше сырых файлов и логов запихнуть в окно модели, тем хуже она рассуждает — внимание размазывается, цена растёт.
3. **Синдром кнопки «Да»:** когда инструмент требует `Approve` на каждый чих, ревью превращается в рефлекторный клик с закрытыми глазами.
4. **Гонки и подгонка тестов:** параллельные агенты перезаписывают друг друга в одной папке, а при падении тестов тихо ослабляют ассерты, лишь бы сборка позеленела.

Промпты это не лечат — модель забывает правила к середине длинной сессии. Единственный рабочий путь — перенести дисциплину из текста в детерминированный harness.

---

## 2. Что CTX даёт на практике

### Разработчику

- **Старт без пересказа проекта:** агент получает срез контекста под задачу (`ctx agent pack --limit 6`, память `L0/L1/L2`), а не половину репозитория.
- **План не «уплывает»:** на `CHECKPOINT 1` спека фиксируется по SHA-256, а diff тестов проверяют независимые ревьюеры (`Blind Hunter`, `Edge Case Hunter`) — тихо ослабить ассерты не выйдет.
- **Без спама подтверждениями:** рутина (`L0`) идёт автономно; секреты, PII и границы C3-пакетов ловятся механически в `ctx hook` (`<25 ms`, fail-closed), человек включается только на развилках (`L1–L3`).
- **Параллельные задачи без конфликтов:** каждая фича изолирована в своём `git worktree` (`.worktrees/feat-<slug>`).
- **Один пульт вместо десятка вкладок:** чекпоинты, спеки, `/timeline` и треды с агентами собраны в Web UI — ответ человека в треде `CTX Daemon` сам доставляет всем подписанным агентам (`task_subscriptions`).
- **Два статических Go-бинарника:** на ноутбук ставится один файл `ctx` (CLI, демон, хуки, Inline TUI и навык) без Node.js, Python и Docker; на сервере команды крутится один `ctx-serve` (Web UI, API, MCP, миграции PG 17 и раздача `/install.sh`).

### Тимлиду и архитектору

- **Управляемый параллелизм:** 3–5 задач идут одновременно в изолированных worktree, статусы видны в `/tasks` и `/timeline`, утверждённый proposal автоматически рождает задачу, а слияние в `main` контролирует оркестратор.
- **Исполняемый C4 вместо мёртвых диаграмм:** модель C1/C2/C3 живёт в `openspec/architecture.yaml`; границы C3-компонентов, валидация OpenSpec и скан секретов проверяются детерминированно (`ctx agent arch check`), а не «на честном слове» в промпте.
- **Ревью по смыслу, а не по мелочам:** до человека код и тесты прогоняют независимые `Blind Hunter` и `Edge Case Hunter`.
- **Сохранность знаний при смене людей и моделей:** карта стека (`ctx agent discover`), контракты и решения живут в `openspec/` и `viking://` — переключение между `Codex`, `agy` и `pi-go` не обнуляет контекст.

> **Где граница:** CTX окупается на многомодульных фичах, контрактах API/БД и параллельной работе команды. Для правки на 5–15 строк используйте маршрут `One-Shot` или обычный чат — гонять тяжёлый SDD ради опечатки незачем.

---

## 3. Обычный чат с ИИ vs CTX

| Аспект | Обычный чат с ИИ | CTX |
| :--- | :--- | :--- |
| **Память и требования** | В истории чата; новая сессия стартует с амнезией. | В репозитории (`openspec/` + память `L0/L1/L2`), заморожены по SHA-256 после утверждения. |
| **Контекст задачи** | В окно попадает всё подряд («информационный туман»). | Точечная сборка под задачу (`ctx agent pack --limit 6`) + карта C4 без перечитывания всего репо. |
| **Архитектура** | Схемы в Confluence устаревают за неделю, агент ломает границы пакетов. | Исполняемый C4 в `openspec/architecture.yaml` + механическая проверка границ `ctx agent arch check`. |
| **Параллельная работа** | Агенты в одной папке перезаписывают файлы друг друга. | Изоляция в `git worktree`, слияние через оркестратор. |
| **Контроль и безопасность** | Запреты в промпте или «синдром кнопки „Да“» на каждую команду. | Автономная рутина (`L0`), чекпоинты (`L1–L3`), механические ворота (`<25 ms`, fail-closed). |
| **Проверка результата** | Один агент пишет код и сам объявляет его готовым, иногда ослабляя тесты. | Независимое ревью (`Blind Hunter`, `Edge Case Hunter`) сверяет diff тестов и граничные случаи со спекой. |
| **Командная видимость** | Решения размазаны по личным чатам. | Чекпоинты, треды (`From/To` + подписки), предложения и `/timeline` в общем Web UI. |

---

## 4. Диалектика: на каких компромиссах собран CTX

В агентной разработке нет бесплатных решений — каждое усиление в одном месте бьёт по другому. CTX собран как баланс шести реальных противоречий:

| Противоречие | Что ломается на крайностях | Как сбалансировано в CTX |
| :--- | :--- | :--- |
| **Мультиагентность vs один агент** | Один агент упирается в контекст; наивный «рой» писателей плодит конфликты и сжигает в ~15x больше токенов. | Один агент по умолчанию; параллельные воркеры только для независимых доменов, в отдельных `git worktree` и с жёстким `Bounded Worker Brief`. |
| **Больше контекста vs чистота внимания** | Без контекста модель галлюцинирует; раздутые `AGENTS.md` и шумный RAG напускают «информационный туман» и роняют точность. | Компактный `AGENTS.md` (`<= 150` строк), актуальный скан `ctx agent discover` и точечный JIT `ctx agent pack --limit 6`. |
| **Автономность vs контроль** | Полная автономность ведёт к дорогим авариям; ручной `Approve` на каждый шаг включает «синдром кнопки „Да“». | Автономный `L0` под механическими воротами (`ctx hook <25 ms`, `arch check`), человек подключается только на `L1–L3`. |
| **Спецификация vs скорость** | Без спеки архитектура расползается; тяжёлый процесс превращает мелкий фикс в бумажную волокиту. | Двухзонный OpenSpec с заморозкой по SHA-256 для фич и быстрый `One-Shot` для тривиальных правок. |
| **Исполняемый C4 vs мёртвые схемы** | Без карты агенты быстро размывают границы модулей; ручные диаграммы в вики устаревают за недели и начинают врать. | `openspec/architecture.yaml`: `ctx agent discover` снимает его с кода, C1/C2/C3 ведут навигацию `L0/L1/L2`, а `arch check` держит границы C3. |
| **Один бинарник Go vs экосистема JS/Python** | Python/JS богаче в ML-библиотеках, но тянут `venv`/`node_modules`, медленный старт хуков и трение с ИБ. | Интеллект остаётся в LLM и агентах, а локальный harness (`ctx`, `<25 ms`) и `ctx-serve` — два статических Go-бинарника. |

### Первоисточники и критика

- Walden Yan, Cognition (2025): [Don't Build Multi-Agents](https://cognition.ai/blog/dont-build-multi-agents)
- Gloaguen et al., ETH Zurich (2026): [Evaluating AGENTS.md: Are Repository-Level Context Files Helpful for Coding Agents?](https://arxiv.org/abs/2602.11988)
- Chroma Research (2025): [Context Rot: How Increasing Input Tokens Impacts LLM Performance](https://research.trychroma.com/context-rot)
- UC Berkeley (2025): [Why Do Multi-Agent LLM Systems Fail? (MAST)](https://arxiv.org/abs/2503.13657)
- Colin Eberhardt, Scott Logic (2025): [Putting Spec Kit Through Its Paces](https://blog.scottlogic.com/2025/11/26/putting-spec-kit-through-its-paces.html)
- Thoughtworks Technology Radar (2025): [GitHub Spec Kit](https://www.thoughtworks.com/radar/tools/github-spec-kit)
- Anthropic Research (2025): [Measuring AI agent autonomy in practice](https://www.anthropic.com/research/measuring-agent-autonomy)
- OpenAI (2025): [How we monitor internal coding agents for misalignment](https://openai.com/index/how-we-monitor-internal-coding-agents-misalignment/)

---

## 5. Четыре опоры архитектуры

### 1. Spec-Anchored SDD и двухзонный контракт

Любое изменение фичи начинается в `openspec/changes/<slug>/`: `proposal.md`, `design.md`, `tasks.md` и дельта-спеки `specs/<cap>/spec.md` (`GIVEN/WHEN/THEN` + негативные сценарии). На `CHECKPOINT 1` контракт человека замораживается по SHA-256; на верификации независимые `Blind Hunter` и `Edge Case Hunter` сверяют код и diff тестов со спекой.

- Birgitta Böckeler, MartinFowler.com (2025): [Understanding Spec-Driven-Development: Kiro, spec-kit, and Tessl](https://martinfowler.com/articles/exploring-gen-ai/sdd-3-tools.html)
- GitHub Blog (2025): [Spec-driven development with AI](https://github.blog/ai-and-ml/generative-ai/spec-driven-development-with-ai-get-started-with-a-new-open-source-toolkit/)
- Anthropic Research (2025): [Effective harnesses for long-running agents](https://www.anthropic.com/research/effective-harnesses-for-long-running-agents)
- Fission-AI (2025–2026): [OpenSpec](https://github.com/Fission-AI/OpenSpec)

### 2. C4-навигация, Brownfield Discovery и память L0/L1/L2

Модель C4 в CTX — не картинка «для презентации», а схема прогрессивного раскрытия контекста:
- **C1/C2 (система и контейнеры)** -> компактный `AGENTS.md` (`<= 150` строк) и слой `L0` (~100 токенов);
- **C3 (компоненты и правила зависимостей)** -> `openspec/architecture.yaml` + детерминированный `ctx agent arch check`;
- **C4 (код)** -> подгружается точечно (`L2` / `ctx agent pack --limit 6`) только для затрагиваемых компонентов.

После `ctx init` Go-сканер `ctx agent discover` без LLM снимает стек, точки входа, модули, БД/миграции, тесты и CI. Запись в `OpenViking` (`viking://`) проходит исключительно через governance-слой `CTX Hub`.

- Simon Brown: [The C4 model for visualising software architecture](https://c4model.com/)
- Anthropic Engineering (2025): [Effective context engineering for AI agents](https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents)
- The Linux Foundation / AAIF (2025): [Agentic AI Foundation & AGENTS.md](https://aaif.io)
- BMAD Code Org (2025–2026): [BMAD Method: Brownfield Discovery](https://bmad-method.org)
- ByteDance Volcengine (2025–2026): [OpenViking](https://openviking.ai)

### 3. Параллельные worktree, почта и подписки

Изоляция задач в `git worktree`, единая адресация `From/To`, подписки `task_subscriptions`, авто-создание задач из утверждённых предложений и Web UI v2 (`/tasks`, `/proposals`, `/specs`, `/timeline`, гибридный поиск `Cmd+K`).

- **Внешний контур (OWA и А-Чат):** read-only сбор контекста по триггеру через `ctx-serve` (PII-маскирование + fail-closed скан -> `/proposals` -> `OpenViking`, без сырого дампа и без прямых токенов у локальных агентов) плюс outbound-уведомления `L1-L3` в А-Чат и формальные `L3`-согласования/дайджесты в OWA.

- Anthropic Engineering (2025): [How we built our multi-agent research system](https://www.anthropic.com/engineering/built-multi-agent-research-system)
- Cursor Blog (2025): [Introducing Cursor 2.0 and Composer](https://cursor.com/blog/2-0)

### 4. Механические ворота и уровни риска L0–L3

Разделение автономной рутины (`L0`) и точек эскалации (`L1–L3`), подкреплённое детерминированными проверками (`ctx agent arch check`, валидация OpenSpec, fail-closed скан секретов на `<25 ms`).

- Anthropic Engineering (2025): [Making Claude Code safer with sandboxing](https://www.anthropic.com/engineering/claude-code-sandboxing)
- OpenAI Engineering (2026): [Harness engineering: leveraging Codex in an agent-first world](https://openai.com/index/harness-engineering/)

---

## 6. Дальше

- [Внедрение в команде](./TEAM_ROLLOUT.md) — топология, TLS/SSE, GitHub Releases и поэтапный rollout.
- [Локальный запуск](./quickstart-and-demo.md) — стек `ctx-*` и первый цикл за 5 минут.
- [Пример задачи](./walkthrough.md) — сквозной проход от `ctx agent start` до финализации.
