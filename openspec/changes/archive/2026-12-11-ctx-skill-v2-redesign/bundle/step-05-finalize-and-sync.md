# Шаг 5: Презентация, финализация и синхронизация общего контекста

## Правила

- Никаких `git push` без отдельного явного запроса пользователя.
- Никогда не используйте `git add -A` / `git add .` -- только точные пути.
- Никогда не коммитьте `.ctx/`, `.context/`, `.agents/hooks.json`, `.agents/mcp_config.json`, `.codex/`, `.pi-go/` и секреты.
- Показывайте только фактически выполненные команды проверок и их реальные результаты (`PASS`/`FAIL` с таймингами).

## Инструкции

### 1. Подготовка к `CHECKPOINT 2`

1. Убедитесь, что все задачи в `tasks.md` закрыты (`ctx agent task list --dir <wt>`), а worktree переведен в `phase=review` (`ctx agent phase review --dir <wt>`), чтобы Stop hook не перезапускал линтеры при ожидании ответа человека.
2. Проверьте каноничность спецификаций (`ctx agent spec audit --dir <wt>`) и зафиксируйте финальный снимок ревью:
   ```bash
   ctx agent diff --dir <wt> --base <baseline_commit>
   ```
   Запомните дайджест `# Review snapshot: <sha>`.
3. Подготовьте **Suggested Review Order** (сгруппированный по смысловым блокам, от главной точки входа к вспомогательному коду, тесты и документация в конце; на каждую остановку -- 1 строка `<= 15` слов и кликабельная ссылка `file://...#L...`).

### 2. CHECKPOINT 2 (обязательное утверждение финализации)

Опубликуйте `CHECKPOINT 2` по единому стандарту из `SKILL.md`:
1. Выполните `ctx agent checkpoint create --stage review --dir <wt> --change <slug>` и сразу запустите фоновый `ctx agent page wait --id <uuid> --timeout 2h` (`WaitMsBeforeAsync: 500`, `IsDaemon: false`).
2. В чате выведите компактный отчет (`[Шаг 5/5 · Финализация]`):
   - что реализовано (и закрытые находки из `## Spec Change Log` / `## Review Triage Log`);
   - **Suggested Review Order** с кликабельными `file://` ссылками;
   - **риски и обратимость** (`[A]` vs `[K]`), `followup_review_recommended`, отложенные `defer` (если были);
   - фактическую строку проверок (`go test -race`, `ctx agent arch check`, `ctx agent spec validate`);
   - нижний `>`-блок со ссылками `CTX Hub` и вариантами:
     - `[A]` Архивировать OpenSpec, закоммитить, влить в `main`, синхронизировать контекст и убрать worktree
     - `[K]` Архивировать OpenSpec и закоммитить в ветку `feat/<slug>` без слияния в `main`
     - `[E]` Внести доработки перед финализацией

**ОСТАНОВИТЕСЬ (HALT)** и дождитесь решения пользователя (`[A]`, `[K]` или `[E]`).

### 3. Выполнение финализации (после выбора `[A]` или `[K]`)

1. Если человек ответил текстом в чате без клика на странице -- закройте открытую страницу через `ctx agent page close --id <uuid> --reason "Подтверждено в чате"`.
2. **При `[A]` (архивация, коммит, слияние в `main`, синхронизация и уборка):**
   ```bash
   ctx agent finish <slug> --dir <wt> --snapshot <sha> --commit "<Conventional Commit>" --merge --cleanup
   ```
   (Если команда ушла в фон, явно сообщите пользователю, что идет финализация и слияние.)
3. **При `[K]` (архивация и коммит в ветке `feat/<slug>` без слияния в `main`):**
   ```bash
   ctx agent finish <slug> --dir <wt> --snapshot <sha> --commit "<Conventional Commit>" [--path <путь>...]
   ```
4. **Восстановление после сбоев `ctx agent finish`:**
   - **Грязный основной `main` (`содержит незакоммиченные изменения`):** никогда не сбрасывайте чужие правки в `main` сами. Сообщите точную ошибку и дайте человеку безопасную команду с `git stash`:
     ```bash
     git stash push -u -m "wip before <slug> merge" && \
     ctx agent finish <slug> --dir <wt> --snapshot <sha> --commit "<msg>" --merge --cleanup && \
     git stash pop
     ```
     либо предложите вариант `[K]` без слияния.
   - **Архив уже создан, коммита нет / снимок устарел:** обновите снимок через `ctx agent diff --dir <wt>` и повторите `ctx agent finish`.
   - **Отказ `pre-commit` или конфликт слияния с `main`:** `main` остается чистым; устраните причину в ветке, перепроверьте тесты и повторите `ctx agent finish`.
   - **Слияние прошло, но sync/cleanup не завершились:** повторите `ctx agent finish <slug> --dir <wt> --merge --cleanup` (`AlreadyMerged` не создаст второй коммит).

### 4. Итоговый ответ

Сообщите пользователю только фактически подтвержденные результаты:
- хеш коммита, статус ветки/слияния и уборки worktree;
- статус архивации OpenSpec и синхронизации `CTX Hub` / `.ctx/`.

Если требуются последующие действия оператора (`make install-local` после правок `cmd/ctx`/`internal/harness`, `make reload-cp` после правок `cmd/ctx-serve`/`internal/api`/`internal/contextpack`, `ctx repo sync` после правки `architecture.yaml`, `git push` по запросу), вынесите их внизу отдельным блоком:
```markdown
> **Действия для вас (опционально / далее):**
> - `<команда>` -- <зачем>
```

Рабочий цикл завершен.
