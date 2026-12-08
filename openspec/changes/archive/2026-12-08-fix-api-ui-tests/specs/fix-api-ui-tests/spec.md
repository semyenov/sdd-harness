# Capability: fix-api-ui-tests

## ADDED Requirements

### Requirement: Композер ответов и цитат треда в `ui_enhance.js`
When пользователь нажимает кнопку `reply` или `quote` (`[data-reply-action][data-parent]`) в треде `/t/{id}`, внешний скрипт `ui_enhance.js` SHALL устанавливать родительское сообщение, отображать `data-excerpt`, автопереключать `#reply-recipient` с сохранением `prevRecipient` / `recipientAutoSwitched` и восстанавливать прежнего получателя при отмене `#reply-parent-clear`, добавляя `data-quote` в поле текста только для действия `quote`.

#### Scenario: Кнопки ответа и цитирования восстанавливают получателя при отмене
- **GIVEN** страница треда `/t/{id}` с подключенным бандлом `uiAssets.uiEnhance.path`
- **WHEN** запрашиваются `GET /t/{id}` и `GET <uiAssets.uiEnhance.path>`
- **THEN** HTML содержит кнопки `[data-reply-action="reply"]` и `[data-reply-action="quote"]`, а JS-бандл содержит обработчик `[data-reply-action][data-parent]` с сохранением и восстановлением `recipientAutoSwitched`/`prevRecipient`

### Requirement: Проверка дедупликации ведущего H1 в теле спецификации `/s/{slug}`
When страница `/s/{slug}` отображает спецификацию с ведущим `# <Title>`, совпадающим с заголовком страницы, `stripDuplicateLeadingH1` SHALL исключать дублирующий H1 из основного тела спецификации внутри `.tg-spec-body-wrap`, независимо от наличия блока краткого обзора L0/L1.

#### Scenario: Тело спецификации внутри `.tg-spec-body-wrap` не содержит дублирующий H1
- **GIVEN** спецификация `same-h1`, начинающаяся с `# Capability: action-pages`
- **WHEN** выполняется `GET /s/same-h1`
- **THEN** блок `.tg-spec-body-wrap` не содержит `"Capability: action-pages"`, сохраняет разделы `Requirements` и `Content here.`, а исходный `BodyText` в хранилище остается неизменным
