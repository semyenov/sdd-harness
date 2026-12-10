# Философия и концепты CTX

## 1. Почему "vibe coding" ломается в команде

Собрать прототип в одиночку в чате с ИИ быстро. Когда в одном репозитории работают 3-10 инженеров и несколько агентов (`agy`, `Codex`, `pi-go`), вылезают четыре системные проблемы:

1. **Амнезия между сессиями:** договоренности тонут в старых чатах, каждый новый запуск рискует сломать прошлые решения.
2. **Context Rot:** чем больше сырых файлов и логов в окне модели, тем хуже она рассуждает.
3. **Усталость от Approve:** когда инструмент спрашивает разрешение на каждый чих, люди кликают "Да" на автомате.
4. **Конфликты и подгонка тестов:** параллельные агенты перезаписывают чужие файлы и ослабляют тесты, чтобы задача позеленела.

---

## 2. Что CTX дает на практике

### Разработчику

- **Старт без пересказа проекта:** агент получает срез контекста под задачу (`ctx agent pack`, память `L0/L1/L2`), а не половину репозитория.
- **План не "уплывает":** утвержденная спека фиксируется по SHA-256, а тесты проверяют независимые ревьюеры -- тихо ослабить ассерты не выйдет.
- **Без спама подтверждениями:** рутина (`L0`) идет автономно, секреты и границы пакетов ловятся механически (`<25 ms`), человек включается только на чекпоинтах.
- **Параллельные задачи без конфликтов:** каждая фича изолирована в своем `git worktree`.
- **Один пульт вместо десятка вкладок:** чекпоинты, спеки, `/timeline` и треды с агентами собраны в Web UI -- ответ в треде сам долетает до подписанных агентов.
- **Один бинарник — установка за 30 секунд:** на ноутбук ставится ровно один статический Go-бинарник `ctx` (CLI, демон, хуки, Inline TUI и навык) без Node.js, Python и Docker, а на сервере команды крутится один бинарник `ctx-serve` (Web UI, API, MCP, миграции и раздача `/install.sh`).

### Тимлиду и архитектору

- **Управляемый параллелизм:** 3-5 задач идут одновременно в изолированных worktree, статусы видны в `/tasks` и `/timeline`, слияние в `main` контролирует оркестратор.
- **Архитектура держится проверками, а не промптами:** границы модулей (`openspec/architecture.yaml`), валидация спеков и сканирование секретов работают детерминированно.
- **Ревью по смыслу, а не по мелочам:** до человека код прогоняют независимые `Blind Hunter` и `Edge Case Hunter`.
- **Онбординг и сохранность знаний:** карта стека, контракты и решения живут в `AGENTS.md`, `openspec/` и `viking://` -- смена разработчика или модели (`Codex`, `agy`, `pi-go`) не обнуляет контекст.

---

## 3. Обычный чат с ИИ vs CTX

| Аспект | Обычный чат с ИИ | CTX |
| :--- | :--- | :--- |
| **Память и требования** | В истории чата; новая сессия стартует с нуля. | В репозитории (`openspec/` + память `L0/L1/L2`), заморожены по SHA-256 после утверждения. |
| **Контекст задачи** | В окно попадает все подряд (`Context Rot`). | Точечная сборка под задачу (`ctx agent pack`) без перечитывания всего репо. |
| **Параллельная работа** | Агенты в одной папке перезаписывают файлы друг друга. | Изоляция в `git worktree`, слияние через оркестратор. |
| **Контроль и безопасность** | Запреты в промпте или клики Approve на каждую команду. | Автономная рутина (`L0`), чекпоинты (`L1-L3`), механические проверки архитектуры и секретов (`<25 ms`, fail-closed). |
| **Проверка результата** | Один агент пишет код и сам объявляет его готовым, иногда ослабляя тесты. | Независимое ревью (`Blind Hunter`, `Edge Case Hunter`) сверяет diff тестов и граничные случаи со спекой. |
| **Командная видимость** | Решения размазаны по личным чатам. | Чекпоинты, треды, предложения и таймлайн в общем Web UI. |

### Когда CTX нужен, а когда нет

У CTX есть накладные расходы на спецификацию и чекпоинты, поэтому инструмент оправдан не везде.

**Нужен:**
- В одном репозитории параллельно работают 3+ инженеров и/или несколько ИИ-агентов.
- Проект живет дольше одного спринта, и нельзя ломать прошлые архитектурные решения.
- Изменения затрагивают несколько модулей, контракты API, БД или критичную логику.
- Нужен аудит: кто утвердил требования, почему принято решение и что проверено до мерджа.

**Избыточен (проще обычный чат или ручная правка):**
- Одноразовые скрипты, прототипы на выброс и быстрые эксперименты.
- Правки на 5-15 строк (опечатка, конфиг, мелкий багфикс).
- Небольшой личный проект, который целиком помещается в голове одного человека.
- Исследовательские вопросы ("объясни, как работает алгоритм") без изменения кода.

---

## 4. Четыре столпа CTX

### 1. Spec-Driven Development и двухзонный контракт (Spec-Anchored)

Каждое изменение начинается со спецификации в `openspec/changes/<slug>/`: `proposal.md`, `design.md`, `tasks.md` и дельта-спеки `specs/<cap>/spec.md` с `GIVEN/WHEN/THEN` и негативными сценариями.

- **Двухзонный контракт:** на **CHECKPOINT 1** контракт человека (`proposal.md` + `specs/<cap>/spec.md`) замораживается по SHA-256; менять требования под случайный код без согласия человека (`spec repin`) нельзя.
- **Generator-Evaluator:** на Шаге 4 независимые `Blind Hunter` и `Edge Case Hunter` проверяют diff тестов (запрет на ослабление ассертов) и граничные случаи.

**Источники:**
- Birgitta Böckeler, MartinFowler.com (2025): [Understanding Spec-Driven-Development: Kiro, spec-kit, and Tessl](https://martinfowler.com/articles/exploring-gen-ai/sdd-3-tools.html) -- таксономия `Spec-First` / `Spec-Anchored` / `Spec-As-Source` и сдвиг узкого места к верификации.
- GitHub Blog (2025): [Spec-driven development with AI: Get started with a new open source toolkit](https://github.blog/ai-and-ml/generative-ai/spec-driven-development-with-ai-get-started-with-a-new-open-source-toolkit/) -- пайплайн `spec -> plan -> tasks -> implement` против архитектурного дрейфа.
- Anthropic Research (2025): [Effective harnesses for long-running agents](https://www.anthropic.com/research/effective-harnesses-for-long-running-agents) -- вынос состояния в версионируемые артефакты и разделение генерации и проверки.
- Fission-AI (2025-2026): [OpenSpec](https://github.com/Fission-AI/OpenSpec) -- файловый цикл спецификаций (`propose -> apply -> sync -> archive`).

---

### 2. Context Engineering, Brownfield Discovery и иерархическая память

- **Детерминированный Brownfield Discovery (`ctx agent discover` + `step-00-brownfield-discover.md`):** после `ctx init` Go-сканер без LLM определяет стек, точки входа, модули, БД/миграции, тесты и CI; агент собирает `openspec/architecture.yaml`, компактный `AGENTS.md` (<= 150 строк) и базовые спеки на `CHECKPOINT`.
- **Иерархическая память L0 / L1 / L2 (`OpenViking`):** знания лежат в `viking://` с тремя уровнями детализации (L0 ~100 токенов -> L1 ~2000 токенов -> L2 полный файл по запросу). Запись идет только через `CTX Hub` (маскирование PII, fail-closed скан секретов, утверждение по SHA-256).
- **JIT-сборка (`ctx agent pack --limit 6`):** в окно модели попадает только релевантный срез под текущую задачу.

**Источники:**
- Anthropic Engineering (2025): [Effective context engineering for AI agents](https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents) -- борьба с Context Rot и "smallest set of high-signal tokens".
- The Linux Foundation / AAIF (2025): [Agentic AI Foundation & AGENTS.md](https://aaif.io) -- межвендорный стандарт проектных инструкций для агентов.
- BMAD Code Org (2025-2026): [BMAD Method: Brownfield Discovery](https://bmad-method.org) -- картирование существующей кодовой базы до генерации фич.
- ByteDance Volcengine (2025-2026): [OpenViking](https://openviking.ai) -- иерархическая файловая база контекста L0/L1/L2.

---

### 3. Параллельные агенты, почтовая адресация и подписки

- **Изоляция (`git worktree`):** каждая фича живет в `.worktrees/feat-<slug>` на отдельной ветке; `merge-sync` и слияние в `main` ведет оркестратор.
- **Адресация `From` / `To` и подписки (`task_subscriptions`):** человек (`admin@human`) и агент (`agy@<worktree>`) разделены. Утвержденные предложения превращаются в задачи `/tasks/{id}`, а сообщения человека в треде `CTX Daemon` доставляет всем подписанным агентам.
- **Web UI v2 и `/timeline`:** чекпоинты, треды, предложения, спеки и таймлайн в одном Go-интерфейсе с 5-цветной семантической палитрой и гибридным поиском `Cmd+K`.

**Источники:**
- Anthropic Engineering (2025): [How we built our multi-agent research system](https://www.anthropic.com/engineering/built-multi-agent-research-system) -- паттерн "оркестратор -- параллельные воркеры" с изолированными контекстами.
- Cursor Blog (2025): [Introducing Cursor 2.0 and Composer](https://cursor.com/blog/2-0) -- параллельные агенты в изолированных `git worktree`.

---

### 4. Human-in-the-Loop без усталости и механические ворота

- **Уровни риска `L0-L3`:** рутина (`L0`) проходит автономно и пишется в хронологию; человек нужен на `L1` (уточнения), `L2` (чекпоинты плана и ревью) и `L3` (критические изменения).
- **Механическое принуждение (`ctx agent arch check` + `CTX Daemon <25 ms`):** границы пакетов C3 (`openspec/architecture.yaml`), валидация OpenSpec, блокировка секретов и политики безопасности проверяются детерминированно и fail-closed.

**Источники:**
- Anthropic Engineering (2025): [Making Claude Code safer with sandboxing](https://www.anthropic.com/engineering/claude-code-sandboxing) -- технические границы снижают ручные подтверждения на 84% и убирают approval fatigue.
- OpenAI Engineering (2026): [Harness engineering: leveraging Codex in an agent-first world](https://openai.com/index/harness-engineering/) -- принцип "enforce mechanically, don't just instruct".

---

## 5. Диалектика: компромиссы, на которых построен CTX

Ни один инженерный подход не бесплатен. CTX построен как синтез из пяти реальных противоречий, с которыми сталкиваются команды при работе с ИИ-агентами:

| Противоречие | Крайности (что ломается) | Синтез в CTX |
| :--- | :--- | :--- |
| **Мультиагентность vs один агент** | Один агент упирается в окно контекста; наивный «рой» писателей множит конфликты и сжигает в ~15x больше токенов. | Одиночный агент по умолчанию; параллельные воркеры только для независимых доменов, в отдельных `git worktree` с жёстким `Bounded Worker Brief`. |
| **Больше контекста vs чистота внимания** | Без контекста агент галлюцинирует; раздутые `AGENTS.md` и шумный RAG ухудшают точность (`Context Rot`) и увеличивают цену. | Компактный `AGENTS.md` (`<= 150` строк), актуальный скан `ctx agent discover` и точечный JIT `ctx agent pack --limit 6`. |
| **Автономность vs контроль человека** | Полная автономность ведёт к необратимым ошибкам; подтверждение каждого шага убивает внимание (`Approval Fatigue`). | Рутина (`L0`) идёт автономно под механическими воротами (`ctx hook <25 ms`, `arch check`), человек подключается только на развилках (`L1–L3`). |
| **Спецификация vs скорость** | Без спеки код расползается; тяжёлый процесс превращает мелкий багфикс в waterfall. | Двухзонный OpenSpec для фич (заморозка контракта по SHA-256) и быстрый маршрут `One-Shot` для тривиальных правок. |
| **Один бинарник Go vs экосистема JS/Python** | Python/JS богаче в ML-библиотеках, но тянут `venv`/`node_modules`, медленный старт и трение с ИБ. | Разделение слоёв: интеллект остаётся в LLM и агентах, а локальный harness (`ctx`, `<25 ms`) и `ctx-serve` — два статических Go-бинарника без зависимостей. |

### Почитать подробнее (включая критику)

- Walden Yan, Cognition (2025): [Don't Build Multi-Agents](https://cognition.ai/blog/dont-build-multi-agents)
- Gloaguen et al., ETH Zurich (2026): [Evaluating AGENTS.md: Are Repository-Level Context Files Helpful for Coding Agents?](https://arxiv.org/abs/2602.11988)
- Chroma Research (2025): [Context Rot: How Increasing Input Tokens Impacts LLM Performance](https://research.trychroma.com/context-rot)
- UC Berkeley (2025): [Why Do Multi-Agent LLM Systems Fail? (MAST)](https://arxiv.org/abs/2503.13657)
- Anthropic Research (2025): [Measuring AI agent autonomy in practice](https://www.anthropic.com/research/measuring-agent-autonomy)
- OpenAI (2025): [How we monitor internal coding agents for misalignment](https://openai.com/index/how-we-monitor-internal-coding-agents-misalignment/)

---

## 6. Что делать дальше

- **Развернуть в команде:** [Внедрение в команде](./TEAM_ROLLOUT.md).
- **Попробовать локально за 5 минут:** [Quickstart и демо](./quickstart-and-demo.md).
- **Посмотреть сквозной пример задачи:** [Сквозной Walkthrough](./walkthrough.md).
