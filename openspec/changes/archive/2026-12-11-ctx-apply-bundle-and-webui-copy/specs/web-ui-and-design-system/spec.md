# Capability: web-ui-and-design-system

## ADDED Requirements

### Requirement: Единое надежное копирование блоков кода и inline-команд в Web UI
Модули клиентского улучшения UI (`internal/api/templates/ui/00_core.js` и `internal/api/templates/ui/60_doc_ui.js`) SHALL обеспечивать надежное копирование в 1 клик без дублирующихся кнопок и с поддержкой plain HTTP (`fallbackCopy`):
- `initCodeCopyButtons()` не добавляет вторую кнопку «Копировать» внутрь `<pre>`, если блок уже находится внутри `.ctx-codeblock` с кнопкой `[data-copy-code]`;
- standalone-блоки `<pre>` используют общую функцию `copyText()` с `fallbackCopy` и toast-подтверждением;
- обработчик `[data-copy-code]` обрезает завершающий перевод строки (`\r?\n$`), предотвращая автозапуск скопированных команд при вставке в терминал;
- inline-элементы `<code>` вне `<pre>`, содержащие однострочные CLI-команды (`ctx `, `make `, `git `, `sh `, `bash `, `go `, `rsync `, `docker `), дополняются кнопкой копирования `[data-copy-text]` без использования `innerHTML`.

#### Scenario: Отсутствие дублирующихся кнопок, обрезка перевода строки и копирование inline-команд
- **GIVEN** собранный ассет `ui_enhance.js` и SSR-страницы `/tasks/{id}` и `/pages/{id}` с fenced code blocks и inline CLI-командами
- **WHEN** браузер инициализирует `initCodeCopyButtons()` и пользователь нажимает «Копировать»
- **THEN** блоки `.ctx-codeblock` сохраняют ровно одну кнопку `[data-copy-code]` с обрезкой хвостового `\n`, standalone `<pre>` и inline-команды `<code>` копируются через единый `copyText` (с `fallbackCopy` для HTTP)
- **AND** сборка `ui_enhance.js` не содержит `innerHTML` и остается детерминированной
