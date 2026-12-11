---
owned_paths:
  - cmd/ctx/apply_cmd.go
  - cmd/ctx/apply_bundle.go
  - cmd/ctx/apply_bundle_test.go
  - internal/api/templates/ui/00_core.js
  - internal/api/templates/ui/60_doc_ui.js
  - internal/api/copy_commands_ui_test.go
---

# Proposal: Короткая операторская команда `ctx apply --bundle` и надежное копирование команд в Web UI

## Why

1. При работе с защищенными путями (`tamper-proof oversight`, например `.agents/skills/ctx/`) агент складывает обновления в `<wt>/openspec/changes/<slug>/bundle/`, после чего оператор вынужден копировать длинные многострочные команды `rsync`/`rm` из TUI-чата. В TUI-терминале (`agy`) строки длиннее ~95 символов переносятся и обрезаются, из-за чего копирование ломается.
2. В Go SSR Web UI (`CTX Hub`) в `internal/api/templates/ui/60_doc_ui.js:442-469` функция `initCodeCopyButtons()` вешает вторую дублирующую кнопку «Копировать» поверх `.ctx-codeblock` (у которого кнопка `[data-copy-code]` уже есть в `.ctx-codehead`) и не использует `fallbackCopy` на plain HTTP (`http://127.0.0.1:8799`). Кроме того, `[data-copy-code]` в `00_core.js:403` копирует завершающий `\n` (риск автовыполнения команды при вставке в shell), а inline-команды (`` `ctx ...` ``, `` `make ...` ``, `` `sh ...` ``) на `/tasks/{id}` и `/pages/{id}` вообще не имеют кнопки копирования в 1 клик.

## What Changes

- **CLI `ctx` (`cmd/ctx/apply_cmd.go`, `cmd/ctx/apply_bundle.go`, `cmd/ctx/apply_bundle_test.go`):**
  - Добавить флаг `--bundle` (и опциональный `--change <slug>`) в операторскую команду `ctx apply`:
    - `ctx apply --bundle` (18 символов!) автоматически находит `openspec/changes/<slug>/bundle/` в текущем каталоге и во всех связанных git worktree (`git worktree list --porcelain`);
    - поддерживает `--change <slug>`, `--dry-run` и `--json`;
    - безопасно переносит файлы из `bundle/` в целевой каталог worktree (сопоставляя либо полные repo-относительные пути, либо единый каталог из `owned_paths` в `proposal.md` / по умолчанию `.agents/skills/ctx` при наличии `SKILL.md`), отклоняет symlinks и выход за пределы worktree (`..` / абсолютные пути);
    - после успешного переноса удаляет `openspec/changes/<slug>/bundle/` и сопутствующий `apply.sh` (если есть).
- **Web UI `CTX Hub` (`internal/api/templates/ui/00_core.js`, `internal/api/templates/ui/60_doc_ui.js`, `internal/api/copy_commands_ui_test.go`):**
  - Устранить дублирующую кнопку «Копировать» в `initCodeCopyButtons()` для `<pre>` внутри `.ctx-codeblock` и перевести standalone `<pre>` на единую функцию `copyText()` с `fallbackCopy` и toast-уведомлением.
  - В `[data-copy-code]` (`00_core.js`) обрезать завершающий перевод строки (`replace(/\r?\n$/, "")`), чтобы скопированная команда не запускалась самопроизвольно при вставке в терминал.
  - В `initCodeCopyButtons()` (`60_doc_ui.js`) добавить ненавязчивую кнопку копирования в 1 клик (`[data-copy-text]`) рядом с inline-командами `<code>` (вне `<pre>`, начинающимися с `ctx `, `make `, `git `, `sh `, `bash `, `go `, `rsync `, `docker `) на страницах `/tasks/{id}`, `/pages/{id}` и других разделах `CTX Hub` (строго без `innerHTML`).

## Boundaries & Constraints

- **Always:**
  - `ctx apply --bundle` остается строго операторской командой (не добавлять в `ctx agent ...`), чтобы не ослаблять `tamper-proof oversight`.
  - Все файловые операции `ctx apply --bundle` выполняются чистым Go (`os`/`io`/`filepath`) с fail-closed проверкой границ worktree и отказом от symlinks.
  - JS в `internal/api/templates/ui/` обязан проходить `TestUIEnhanceJSBundleAssembly` (строго без `innerHTML`, детерминированная сборка, `< 1000` строк на модуль).
- **Ask First:**
  - Изменение HTTP-схем API, базы данных или прав `ctx hook` (не требуется).
- **Never:**
  - Не модифицировать файлы вне границ найденного worktree.
  - Не ломать существующее поведение `ctx apply` без `--bundle` (`make install-local` / `make reload-cp`).

## Non-Goals

- Изменение `ctx hook` / политики `tamper-proof oversight`.
- Изменение `.templ`-шаблонов (достаточно модулей `ui_enhance.js`, которые автоматически подхватываются с новым content-hash на всех SSR-страницах).
