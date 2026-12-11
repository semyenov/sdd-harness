# Шаг 2: Проектирование и спецификация (OpenSpec)

## Правила

- В `phase=spec` разрешены правки только в `<wt>/openspec/`, `specs/` и `docs/`. Production-код изменять запрещено.
- Никаких лишних промежуточных согласований до `CHECKPOINT 1`, кроме закрытия реальных пробелов в требованиях.
- Для работы с worktree используйте файловые инструменты по путям внутри `<wt>/openspec/...` и команды `ctx agent ... --dir <wt>`.

## Инструкции

1. **Глубокое исследование кодовой базы и командной памяти (Pull):**
   - Подтяните релевантные спеки и решения через `ctx agent pack "<тема>" --limit 6` (без `--full`, затем `--full` или `spec get` только для 1-2 нужных) и `ctx agent search "<термин>"`.
   - При параллельной работе проверьте пересечения `owned_paths` через `ctx agent wave plan --dir <wt>`, а владельцев затрагиваемых возможностей -- через `ctx agent maintainers resolve --capability <cap>`.
   - Изучите затрагиваемые модули, контракты, существующие тесты и базовые спеки в `<wt>/openspec/specs/`, фиксируя точные `path:line` первопричин и ограничений.
2. **Подготовка 4 артефактов OpenSpec в `<wt>/openspec/changes/<slug>/`:**
   - `proposal.md` (контракт человека) -- YAML frontmatter (`owned_paths`, при новой capability -- `new_capability: true`), `## Why`, `## What Changes`, `## Boundaries & Constraints` (`**Always:**`, `**Ask First:**`, `**Never:**`), `## Non-Goals`.
   - `design.md` (инженерный слой) -- `## Architecture`, `## Code Map`, пустые append-only `## Spec Change Log` и `## Review Triage Log`, `## Verification Strategy`.
   - `tasks.md` -- упорядоченный по зависимостям чек-лист (`- [ ]`), где каждый пункт ссылается на конкретные файлы/пакеты и действие.
   - `specs/<capability>/spec.md` (контракт человека) -- дельта-спецификации (`## ADDED/MODIFIED/REMOVED Requirements`, `### Requirement:` с RFC 2119 и `#### Scenario:` в формате `GIVEN/WHEN/THEN`). Если `ctx agent start` запускался без `--capability` и создал лишний шаблон, удалите его строго на этом шаге (`phase=spec`), до `ctx agent phase implement`.
3. **Самопроверка готовности и кросс-анализ:**
   - Проверьте, что спецификация **Actionable** (конкретные пути и шаги), **Testable** (каждый `Scenario:` проверяем автотестом), **Complete** (покрыты edge/negative cases) и **Coherent** (нет противоречий с `Boundaries & Constraints`).
   - Убедитесь, что каждое требование из `specs/*/spec.md` имеет задачу в `tasks.md` и способ проверки в `design.md`.
4. **Автоматическая валидация OpenSpec и L0-веха 1/4:**
   ```bash
   ctx agent spec validate --dir <wt> --change <slug>
   ctx agent log --dir <wt> "Веха 1/4 (исследование и спецификация): <первопричина (path:line), затронутые файлы/модули и выбранный план>; openspec validation OK."
   ```
   Добейтесь `openspec validation OK` и запишите веху 1/4 в `/tasks/{id}`, чтобы пользователь видел итог исследования в ленте задачи.

## CHECKPOINT 1 (обязательное утверждение человеком)

Опубликуйте `CHECKPOINT 1` по единому стандарту из `SKILL.md`:
1. Выполните `ctx agent checkpoint create --stage plan --dir <wt> --change <slug>` и сразу запустите фоновый `ctx agent page wait --id <uuid> --timeout 2h` (`WaitMsBeforeAsync: 500`, `IsDaemon: false`).
2. В чате выведите **подробный структурированный отчет** (`[Шаг 2/5 · Спецификация · CHECKPOINT 1]`):
   - проблема и первопричина с конкретными `path:line` из исследования;
   - план изменений по задачам/файлам и обоснование ключевых решений;
   - **риски и обратимость** (`Low`/`Medium`/`High`) + границы скоупа (`Non-Goals`);
   - кликабельные `file://` ссылки на все 4 файла OpenSpec (`code <wt>`);
   - фактический результат `ctx agent spec validate` (`PASS`) и статус фонового `ctx agent page wait`;
   - нижний `>`-блок со ссылками `CTX Hub` и вариантами `[A] Утвердить спецификацию и перейти к реализации` | `[E] Внести правки в спецификацию`.

**ОСТАНОВИТЕСЬ (HALT)** и дождитесь решения пользователя (`[A]` или `[E]`).

- При **`[E]`**: внесите правки, повторно выполните `ctx agent spec validate`, закройте старую страницу (`ctx agent page close`) и вернитесь к `CHECKPOINT 1`.
- При **`[A]`**:
  1. Если человек ответил в чате без клика на странице -- закройте страницу через `ctx agent page close`.
  2. Перечитайте файлы `<wt>/openspec/changes/<slug>/` с диска (на случай ручных правок) и повторно выполните `ctx agent spec validate --dir <wt> --change <slug>`.
  3. Переключите фазу worktree и закрепите SHA-256:
     ```bash
     ctx agent phase implement --dir <wt> --spec <slug>
     ```
     Проверьте `phase=implement, spec=<slug>, approved=true` в выводе.

## ДАЛЕЕ

Прочитайте полностью и выполните `./step-03-implement.md`.
