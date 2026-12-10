# Философия и концепты CTX

## 1. Инженерная проблема

В одиночном прототипе чат с LLM работает. В командном репозитории, где параллельно работают 3-10 инженеров и несколько агентных сессий (`agy`, `Codex`, `pi-go`), упираются в четыре системных отказа:

1. **Потеря инвариантов между сессиями:** архитектурные решения остаются в приватных тредах, следующий запуск агента откатывает или ломает прошлые контракты.
2. **Context Rot:** рост объёма сырых файлов и логов в контекстном окне деградирует точность рассуждений и повышает стоимость токенов.
3. **Approval Fatigue:** подтверждение каждой команды превращает ревью в рефлекторный клик `Approve` без проверки сути.
4. **Гонки и reward hacking:** параллельные агенты конфликтуют в одной рабочей директории и ослабляют ассерты в тестах ради зелёного прогона.

---

## 2. Механические гарантии CTX

CTX переносит контроль из текстовых промптов в детерминированный harness.

- **Замороженный контракт (SHA-256):** спецификация (`proposal.md` + дельта-спеки `specs/<cap>/spec.md`) фиксируется по SHA-256 на `CHECKPOINT 1`. Изменить требования под случайный код без явного `spec repin` нельзя.
- **Изоляция и почтовая шина:** каждая задача выполняется в отдельном `git worktree` (`.worktrees/feat-<slug>`). Разделены акторы (`<user>@human` и `<agent>@<worktree>`), утверждённые предложения автоматически создают задачи `/tasks/{id}`, а сообщения человека в треде `CTX Daemon` доставляет всем подписанным агентам (`task_subscriptions`).
- **Исполняемая C4-архитектура (`openspec/architecture.yaml`):** модель C1/C2/C3 задаёт карту системы для прогрессивного чтения контекста, а границы C3-компонентов проверяются механически через `ctx agent arch check` — не как мёртвая схема в вики, а как исполняемый контракт.
- **Детерминированные ворота (`<25 ms`, fail-closed):** рутина (`L0`) идёт автономно; границы C3-пакетов, валидация OpenSpec, секреты и PII проверяются на горячем пути `ctx hook` до отправки в модель или `OpenViking`. Человек подключается только на развилках (`L1-L3`).
- **Независимая верификация:** до человеческого ревью diff проверяют `Blind Hunter` и `Edge Case Hunter` (сверка diff тестов против ослабления ассертов и граничные случаи по спеке).
- **Иерархическая память и JIT-контекст:** `ctx agent discover` строит карту репозитория без LLM; знания в `viking://` структурированы по уровням `L0/L1/L2`, а `ctx agent pack --limit 6` собирает минимальный срез под текущую задачу.
- **Упаковка без рантайм-зависимостей:** на машине разработчика один статический Go-бинарник `ctx` (CLI, `ctx daemon`, `ctx hook`, Inline TUI, встроенный навык) без Node.js, Python и Docker; на сервере команды один бинарник `ctx-serve` (Huma v2 API, SSR Web UI, MCP, миграции PG 17, раздача `/install.sh`).

> **Граница применимости:** CTX окупается на многомодульных изменениях, контрактах API/БД и параллельной работе 3+ инженеров или агентов. Для локальных правок на 5-15 строк используйте маршрут `One-Shot` или обычный чат — накладные расходы SDD там не нужны.

---

## 3. Диалектика и компромиссы

Любой harness — это набор компромиссов. CTX построен как синтез пяти реальных противоречий в агентной разработке:

| Противоречие | Что ломается на крайностях | Синтез в CTX |
| :--- | :--- | :--- |
| **Мультиагентность vs один агент** | Один агент упирается в окно контекста; наивный рой писателей множит конфликты и сжигает в ~15x больше токенов. | Одиночный агент по умолчанию; параллельные воркеры только для независимых доменов, в отдельных `git worktree` с жёстким `Bounded Worker Brief`. |
| **Полнота контекста vs чистота внимания** | Без контекста модель галлюцинирует; раздутые `AGENTS.md` и шумный RAG вызывают `Context Rot` и снижают точность. | Компактный `AGENTS.md` (`<= 150` строк), детерминированный скан `ctx agent discover` и JIT `ctx agent pack --limit 6`. |
| **Автономность vs контроль** | Полная автономность ведёт к необратимым ошибкам; подтверждение каждого шага убивает внимание (`Approval Fatigue`). | Автономный `L0` под механическими воротами (`ctx hook <25 ms`, `arch check`), участие человека только на `L1-L3`. |
| **Спецификация vs скорость** | Без спеки архитектура дрейфует; тяжёлый процесс превращает мелкий багфикс в waterfall. | Двухзонный OpenSpec с заморозкой по SHA-256 для фич и быстрый `One-Shot` для тривиальных правок. |
| **Архитектура как код (C4) vs мёртвые диаграммы** | Без карты агенты быстро размывают границы модулей; ручные диаграммы в Confluence устаревают за недели и начинают врать. | Исполняемая C4-модель в `openspec/architecture.yaml`: `ctx agent discover` снимает её с кода, C1/C2/C3 задают навигацию для `L0/L1/L2`, а `ctx agent arch check` механически держит границы C3. |
| **Один бинарник Go vs экосистема JS/Python** | Python/JS богаче в ML-библиотеках, но тянут `venv`/`node_modules`, медленный старт хуков и трение с ИБ. | Разделение слоёв: рассуждения остаются в LLM и агентах, а локальный harness (`ctx`, `<25 ms`) и `ctx-serve` — два статических Go-бинарника. |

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

## 4. Четыре архитектурных столпа

### 1. Spec-Anchored SDD и двухзонный контракт

Каждое изменение начинается в `openspec/changes/<slug>/`: `proposal.md`, `design.md`, `tasks.md` и дельта-спеки `specs/<cap>/spec.md` (`GIVEN/WHEN/THEN` + негативные сценарии). На `CHECKPOINT 1` контракт человека замораживается по SHA-256; на этапе верификации независимые `Blind Hunter` и `Edge Case Hunter` проверяют реализацию и diff тестов.

- Birgitta Böckeler, MartinFowler.com (2025): [Understanding Spec-Driven-Development: Kiro, spec-kit, and Tessl](https://martinfowler.com/articles/exploring-gen-ai/sdd-3-tools.html)
- GitHub Blog (2025): [Spec-driven development with AI](https://github.blog/ai-and-ml/generative-ai/spec-driven-development-with-ai-get-started-with-a-new-open-source-toolkit/)
- Anthropic Research (2025): [Effective harnesses for long-running agents](https://www.anthropic.com/research/effective-harnesses-for-long-running-agents)
- Fission-AI (2025-2026): [OpenSpec](https://github.com/Fission-AI/OpenSpec)

### 2. Context Engineering, C4-навигация и память L0/L1/L2

Модель C4 в CTX — это не документация «для галочки», а схема прогрессивного раскрытия контекста для агентов:
- **C1/C2 (контекст и контейнеры)** -> компактный `AGENTS.md` (`<= 150` строк) и слой `L0` (~100 токенов);
- **C3 (компоненты и допустимые зависимости)** -> `openspec/architecture.yaml` + детерминированный `ctx agent arch check`;
- **C4 (код)** -> подгружается точечно (`L2` / `ctx agent pack --limit 6`) только для затрагиваемых компонентов.

После `ctx init` Go-сканер `ctx agent discover` без LLM определяет стек, точки входа, модули, БД/миграции, тесты и CI, чтобы собрать первичную C4-карту. Запись в `OpenViking` (`viking://`) идёт только через governance-слой `CTX Hub`.

- Simon Brown: [The C4 model for visualising software architecture](https://c4model.com/)
- Anthropic Engineering (2025): [Effective context engineering for AI agents](https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents)
- The Linux Foundation / AAIF (2025): [Agentic AI Foundation & AGENTS.md](https://aaif.io)
- BMAD Code Org (2025-2026): [BMAD Method: Brownfield Discovery](https://bmad-method.org)
- ByteDance Volcengine (2025-2026): [OpenViking](https://openviking.ai)

### 3. Параллельные worktree, адресация и подписки

Изоляция задач через `git worktree`, единая почтовая адресация `From/To`, подписки `task_subscriptions`, авто-создание задач из утверждённых предложений и Web UI v2 (`/tasks`, `/proposals`, `/specs`, `/timeline`, гибридный поиск `Cmd+K`).

- Anthropic Engineering (2025): [How we built our multi-agent research system](https://www.anthropic.com/engineering/built-multi-agent-research-system)
- Cursor Blog (2025): [Introducing Cursor 2.0 and Composer](https://cursor.com/blog/2-0)

### 4. Механические ворота и уровни риска L0-L3

Разделение автономной рутины (`L0`) и точек эскалации (`L1-L3`), подкреплённое детерминированными проверками (`ctx agent arch check`, валидация OpenSpec, fail-closed скан секретов на `<25 ms`).

- Anthropic Engineering (2025): [Making Claude Code safer with sandboxing](https://www.anthropic.com/engineering/claude-code-sandboxing)
- OpenAI Engineering (2026): [Harness engineering: leveraging Codex in an agent-first world](https://openai.com/index/harness-engineering/)

---

## 5. Дальше

- [Внедрение в команде](./TEAM_ROLLOUT.md) — топология, TLS/SSE, раздача через GitHub Releases и поэтапный rollout.
- [Локальный запуск](./quickstart-and-demo.md) — стек `ctx-*` и первый цикл за 5 минут.
- [Пример задачи](./walkthrough.md) — сквозной проход от `ctx agent start` до финализации.
