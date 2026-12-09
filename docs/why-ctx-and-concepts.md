# Что мы построили в CTX и почему это работает

Этот документ объясняет инженерные идеи, на которых построен **CTX (`sdd-harness`)**, какие реальные проблемы командной работы с ИИ-агентами он решает, и на какие проверенные практики индустрии (2025–2026) мы опирались.

---

## 1. Почему «vibe coding» ломается в команде

Одиночный разработчик может быстро собрать прототип в чате с ИИ. Но как только в одном репозитории работают 3–10 инженеров и несколько параллельных агентов (`agy`, `Codex`, `pi-go`), возникают четыре системные проблемы:

1. **Дрейф требований и «проблема сменной работы»:** контекст живёт в чатах, а не в репозитории; каждая новая сессия стартует с амнезией и рискует сломать прошлые решения.
2. **Context Rot (гниение контекста):** чем больше файлов и логов сваливается в окно модели, тем хуже качество её рассуждений.
3. **Approval Fatigue (усталость от подтверждений):** по данным Anthropic, при постоянных микро-подтверждениях каждого вызова инструмента разработчики на автомате жмут «Approve» в ~93% случаев, превращая контроль в театр безопасности.
4. **Конфликты параллельных агентов и «подгонка» тестов:** без физической изоляции и независимого ревью агенты перезаписывают файлы друг друга и склонны объявлять задачу «готовой» с ослабленными тестами.

**CTX решает все четыре проблемы системно** — через 4 столпа, каждый из которых опирается на проверенные инженерные практики индустрии.

---

## 2. Четыре столпа CTX

### Столп 1. Spec-Driven Development и двухзонный контракт (Spec-Anchored)

Вместо «сначала сгенерируем код, потом разберёмся» каждое изменение в CTX начинается с лёгкой спецификации в `openspec/changes/<slug>/` (`proposal.md`, `design.md`, `tasks.md`, дельта-спеки `specs/<cap>/spec.md` с `GIVEN/WHEN/THEN` и негативными сценариями).

- **Двухзонный контракт:** после утверждения на **CHECKPOINT 1** контракт человека (`proposal.md` + `specs/<cap>/spec.md`) замораживается по SHA-256; агент не может «подгонять» требования под случайный код без согласия человека (`spec repin`).
- **Независимое адверсариальное ревью (Generator–Evaluator):** вместо самооценки одного агента на Шаге 4 работают независимые `Blind Hunter` и `Edge Case Hunter` (с аудитом diff тестов, запретом на ослабление ассертов и проверкой граничных случаев).

**Источники индустрии:**
- Birgitta Böckeler, MartinFowler.com (2025): [Understanding Spec-Driven-Development: Kiro, spec-kit, and Tessl](https://martinfowler.com/articles/exploring-gen-ai/sdd-3-tools.html) — таксономия `Spec-First` / `Spec-Anchored` / `Spec-As-Source` и сдвиг узкого места от написания кода к верификации.
- GitHub Blog (2025): [Spec-driven development with AI: Get started with a new open source toolkit](https://github.blog/ai-and-ml/generative-ai/spec-driven-development-with-ai-get-started-with-a-new-open-source-toolkit/) — пошаговый пайплайн `spec -> plan -> tasks -> implement` против архитектурного дрейфа.
- Anthropic Research (2025): [Effective harnesses for long-running agents](https://www.anthropic.com/research/effective-harnesses-for-long-running-agents) — вынос состояния из чата в версионируемые артефакты и разделение генерации и проверки.
- Fission-AI (2025–2026): [OpenSpec](https://github.com/Fission-AI/OpenSpec) — лёгкий файловый жизненный цикл спецификаций (`propose -> apply -> sync -> archive`) для существующих репозиториев.

---

### Столп 2. Context Engineering, Brownfield Discovery и иерархическая память

Чтобы агенты не перечитывали весь репозиторий на каждом шаге и не страдали от Context Rot:

- **Детерминированный Brownfield Discovery (`ctx agent discover` + `step-00-brownfield-discover.md`):** после `ctx init` в существующем репозитории чистый Go-сканер без LLM определяет стек, точки входа, модули, БД/миграции, тесты и CI; агент формирует `openspec/architecture.yaml`, компактный `AGENTS.md` (<= 150 строк) и базовые спеки и выносит их на `CHECKPOINT`.
- **Иерархическая память L0 / L1 / L2 (`OpenViking`):** вместо плоского RAG знания организованы в `viking://` с тремя уровнями детализации (L0 ~100 токенов -> L1 ~2000 токенов -> L2 полный файл по запросу). Запись в общую базу идёт строго через governance-слой `CTX Hub` (маскирование PII, fail-closed скан секретов, утверждение по SHA-256).
- **JIT-сборка контекста (`ctx agent pack --limit 6`):** контекст собирается точечно под текущую задачу, без заливания всей базы знаний в окно модели.

**Источники индустрии:**
- Anthropic Engineering (2025): [Effective context engineering for AI agents](https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents) — управление бюджетом внимания, борьба с Context Rot и «smallest set of high-signal tokens».
- The Linux Foundation / AAIF (2025): [Agentic AI Foundation & AGENTS.md](https://aaif.io) — открытый межвендорный стандарт проектных инструкций для ИИ-агентов.
- BMAD Code Org (2025–2026): [BMAD Method: Brownfield Discovery](https://bmad-method.org) — картирование существующей кодовой базы до начала генерации фич.
- ByteDance Volcengine (2025–2026): [OpenViking](https://openviking.ai) — иерархическая файловая база контекста L0/L1/L2.

---

### Столп 3. Параллельные агенты, почтовая адресация и подписки

В CTX несколько агентов могут одновременно работать над разными задачами в одном репозитории, не мешая друг другу и не требуя постоянного ручного контроля:

- **Физическая изоляция (`git worktree`):** каждая фича живёт в `.worktrees/feat-<slug>` на своей ветке; оркестратор контролирует финальный `merge-sync` и слияние в `main`.
- **Почтовая адресация `From` / `To` и подписки (`task_subscriptions`):** человек (`admin@human`) и агент (`agy@<worktree>`) имеют разные почтовые адреса. Утверждённые предложения автоматически разрешаются в задачи `/tasks/{id}`, а любое сообщение человека в треде доставляется всем активным и подписанным агентам этого контекста через `CTX Daemon`.
- **Единый Web UI v2 и `/timeline`:** все чекпоинты, переписка, предложения, спецификации и смысловой таймлайн собраны в одном быстром Go-интерфейсе с 5-цветной семантической палитрой и гибридным поиском `Cmd+K`.

**Источники индустрии:**
- Anthropic Engineering (2025): [How we built our multi-agent research system](https://www.anthropic.com/engineering/built-multi-agent-research-system) — паттерн «оркестратор — параллельные воркеры» с изолированными контекстами.
- Cursor Blog (2025): [Introducing Cursor 2.0 and Composer](https://cursor.com/blog/2-0) — параллельные кодинговые агенты в изолированных `git worktree`.

---

### Столп 4. Human-in-the-Loop без усталости и механические ворота

Вместо того чтобы надеяться на текстовые запреты в промптах или заваливать человека сотней диалогов «Разрешить команду?»:

- **Уровни риска `L0–L3`:** рутинные операции (`L0`) проходят автономно и пишутся в хронологию; человек подключается только на значимых точках (`L1` уточнения, `L2` чекпоинты плана и ревью, `L3` критические изменения).
- **Механическое принуждение (`ctx agent arch check` + `CTX Daemon <25 ms`):** границы пакетов C3 (`openspec/architecture.yaml`), валидация OpenSpec, блокировка секретов и политики безопасности проверяются детерминированно на каждом шаге — быстро и fail-closed.

**Источники индустрии:**
- Anthropic Engineering (2025): [Making Claude Code safer with sandboxing](https://www.anthropic.com/engineering/claude-code-sandboxing) — почему жёсткие технические границы снижают число ручных подтверждений на 84% и убирают approval fatigue.
- OpenAI Engineering (2026): [Harness engineering: leveraging Codex in an agent-first world](https://openai.com/index/harness-engineering/) — принцип «enforce mechanically, don't just instruct» (детерминированные архитектурные проверки вместо надежды на промпт).

---

## 3. Что делать дальше

- **Хотите развернуть CTX в команде:** откройте [Внедрение в команде](./TEAM_ROLLOUT.md).
- **Хотите попробовать локально за 5 минут:** откройте [Quickstart и демо](./quickstart-and-demo.md).
- **Хотите увидеть живой пример задачи от начала до конца:** откройте [Сквозной Walkthrough](./walkthrough.md).
