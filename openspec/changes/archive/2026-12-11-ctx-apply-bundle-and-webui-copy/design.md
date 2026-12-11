# Design: Короткая операторская команда `ctx apply --bundle` и надежное копирование команд в Web UI

## Architecture

### 1. Операторский перенос комплектов (`cmd/ctx/apply_bundle.go` + `cmd/ctx/apply_cmd.go`)

- В `ApplyCmd` (`cmd/ctx/apply_cmd.go`) добавляются два флага:
  - `Bundle bool` (`name:"bundle"`, короткое использование: `ctx apply --bundle`)
  - `Change string` (`name:"change"`, опциональный фильтр по `<slug>` при наличии нескольких комплектов)
- Если `c.Bundle` включен, `ApplyCmd.Run` делегирует выполнение в `runApplyBundle(ctx, cli, c)` (не запуская `make install-local` / `make reload-cp`):
  1. **Поиск кандидатов (`discoverPendingBundles`):**
     - Получает список worktree через `git worktree list --porcelain` (с fallback на `repoDir`, если вызывается вне git-worktree в изолированном тесте).
     - В каждом worktree сканирует `<wt>/openspec/changes/*/bundle/`.
     - При заданном `--change <slug>` оставляет только совпадающий `<slug>`.
     - Если найдено `0` комплектов -- возвращает информативное сообщение без ошибки (или ошибку при явно заданном `--change`).
     - Если найдено `> 1` комплектов без `--change` -- возвращает fail-closed ошибку со списком найденных `<slug>` и подсказкой `ctx apply --bundle --change <slug>`.
  2. **Определение целевых путей (`planBundleCopy`):**
     - Читает YAML frontmatter `owned_paths` из `<wt>/openspec/changes/<slug>/proposal.md` (простой безопасный парсер без лишних зависимостей).
     - Для каждого файла в `bundle/` (`os.Lstat`, строгий запрет `ModeSymlink` и `..`):
       - если первый сегмент пути уже совпадает с префиксом одного из `owned_paths` (например, `bundle/.agents/skills/ctx/SKILL.md`), целевой путь = `<wt>/<rel>`;
       - иначе, если в `owned_paths` указан ровно один каталог (например, `.agents/skills/ctx`) или в корне `bundle/` лежит `SKILL.md` (дефолт `.agents/skills/ctx`), целевой путь = `<wt>/<targetDir>/<rel>`;
       - иначе (неоднозначный маппинг) -- fail-closed ошибка с пояснением.
     - Каждая целевая пара проходит проверку `isPathWithinRoot(wtDir, dstPath)` (после `filepath.Clean` и `filepath.Rel`, без выхода `..`).
  3. **Выполнение и очистка (`executeBundlePlan`):**
     - При `--dry-run` выводит план (`slug`, `worktree`, список пар `src -> dst`) в тексте или JSON (`--json`) без записи на диск.
     - В обычном режиме копирует каждый файл (создавая каталоги `0o755`, сохраняя права файла), затем удаляет `<wt>/openspec/changes/<slug>/bundle` и опциональный `<wt>/openspec/changes/<slug>/apply.sh`.

### 2. Единое копирование в Web UI (`internal/api/templates/ui/00_core.js` + `60_doc_ui.js`)

- **`00_core.js`:**
  - Вынести `copyText` в область видимости IIFE (она уже доступна для `60_doc_ui.js`, так как все `templates/ui/*.js` конкатенируются в один IIFE `ui_enhance.js`!).
  - В обработчике `[data-copy-code]` (`00_core.js:399-405`) очищать завершающий перевод строки (`(code.textContent || "").replace(/\r?\n$/, "")`), сохраняя внутренние переносы строк многострочных сниппетов.
- **`60_doc_ui.js`:**
  - В `initCodeCopyButtons()`:
    1. Для `<pre>` внутри `.ctx-body` (и `.ctx-msg-body`, `main`): **пропускать** `<pre>`, у которых `pre.closest(".ctx-codeblock")` уже содержит `[data-copy-code]` (устранение дублирующей кнопки!). Для остальных `<pre>` использовать `copyText((code ? code.textContent : pre.textContent || "").replace(/\r?\n$/, ""), btn)` вместо голого `navigator.clipboard.writeText` (работает и по HTTP `127.0.0.1`).
    2. Для inline `<code>` (вне `<pre>`, внутри `main`, еще не обработанных `dataset.inlineCopyBound`): если обрезанный `textContent` однострочный (`<= 240` символов) и начинается с одного из известных CLI-префиксов (`ctx `, `make `, `git `, `sh `, `bash `, `go `, `rsync `, `docker `), добавлять сразу после `<code>` компактную кнопку `<button type="button" class="ctx-inline-copy-btn" data-copy-text="..." aria-label="Скопировать команду">` с подписью `Копировать` (используя исключительно `document.createElement` + `textContent`, без `innerHTML`). Клик автоматически обрабатывается существующим глобальным делегатом `[data-copy-text]` в `00_core.js` с `fallbackCopy` и toast!
    3. Вызов `initCodeCopyButtons()` уже подключен в `99_boot.js` на загрузку, `htmx:afterSwap` и `htmx:historyRestore`, поэтому работает и на `/tasks/{id}`, и на `/pages/{id}`, и после SSE/HTMX-обновлений!

## Code Map

- `cmd/ctx/apply_cmd.go` — флаги `--bundle`, `--change` в `ApplyCmd` и маршрутизация в `runApplyBundle`.
- `cmd/ctx/apply_bundle.go` — поиск комплектов в worktrees, парсинг `owned_paths`, fail-closed планирование, копирование и очистка `bundle/` + `apply.sh`.
- `cmd/ctx/apply_bundle_test.go` — герметичные unit-тесты (`t.TempDir()`, без хостовых файлов): перенос skill-bundle, `--dry-run`, `--json`, множественные комплекты (`--change`), защита от path traversal и symlinks, автоудаление `bundle/` и `apply.sh`.
- `internal/api/templates/ui/00_core.js` — обрезка завершающего `\n` в `[data-copy-code]`.
- `internal/api/templates/ui/60_doc_ui.js` — дедупликация кнопки на `.ctx-codeblock`, использование `copyText` с `fallbackCopy` для standalone `<pre>`, кнопки копирования в 1 клик для inline CLI-команд `<code>`.
- `internal/api/copy_commands_ui_test.go` — тесты на сборку `ui_enhance.js`, отсутствие `innerHTML`, наличие дедупликации `.ctx-codeblock`, обрезки `\n` в `data-copy-code`, inline-копирования команд и корректный SSR-рендер кнопок копирования на `/tasks/{id}` и `/pages/{id}`.

## Verification Strategy

1. `go test -race ./cmd/ctx/... ./internal/api/... ./internal/web/...`
2. `ctx agent spec validate --dir <wt> --change ctx-apply-bundle-and-webui-copy`
3. `ctx agent arch check --dir <wt>`
4. `go vet ./cmd/ctx/... ./internal/api/... ./internal/web/...`

## Spec Change Log

## Review Triage Log

- 2026-12-11 (pass 1/5, self-review blind+edge + golangci-lint): intent_gap=0, bad_spec=0, patch=3, defer=0, reject=0; addressed_findings=[internal/api/templates/ui/60_doc_ui.js:467 исключены заголовки h1..h4 и summary из вставки inline-кнопки копирования; cmd/ctx/apply_bundle.go:305,319 заменены HasPrefix+TrimPrefix на strings.CutPrefix (modernize); cmd/ctx/apply_bundle.go:379 заменен fmt.Errorf без аргументов на errors.New (perfsprint)]. Проверены безопасность путей и symlinks в cmd/ctx/apply_bundle.go, детерминированность ui_enhance.js без innerHTML и отсутствие регрессий в cmd/ctx и internal/api.
