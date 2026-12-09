## ADDED Requirements

### Requirement: Унифицированный Avatar, тумблеры Switch и группа «Действия» в палитре Cmd+K
Веб-интерфейс CTX Hub MUST использовать единую визуальную грамматику аватаров (`data-avatar-variant`) в `nav.templ`, `team.html`, `thread.html` и `action_page.html`: вариант `human` (инициалы, Neutral `bg-surface text-text-strong border-border`), вариант `agent` (`AI`, Terracotta `bg-accent-soft text-accent border-accent-border`) и вариант `system` (`L0`, Neutral `bg-surface text-muted border-border`). Переключатель фоновых уведомлений в центре уведомлений (`#tg-notif-push-toggle`) и переключатель «Уведомить» в форме ответа треда (`#reply-kind`) MUST рендериться как доступные тумблеры (`role="switch"`) на классах Tailwind v4 без inline-атрибутов `style=""` и внешних `http://` ссылок. Палитра `Cmd+K` в `ui_enhance.js` MUST отображать группу «Действия» (при пустом запросе и при фильтрации по русским и английским ключевым словам) с быстрыми командами: «Сменить тему (светлая / тёмная / система)» (циклическое переключение темы), «Открыть Таймлайн» (`/timeline`), «Открыть Входящие» (`/inbox`) и «Открыть Предложения» (`/proposals`).

#### Scenario: Унифицированный Avatar рендерится в вариантах human, agent и system без inline-стилей
- **GIVEN** SSR-представления `nav.templ`, `team.html`, `thread.html` и `action_page.html`
- **WHEN** рендерятся аватары человека, агента и системного сообщения `L0`
- **THEN** `human` использует `bg-surface text-text-strong border-border` с инициалами, `agent` использует `bg-accent-soft text-accent border-accent-border` с подписью `AI`, `system` использует `bg-surface text-muted border-border` с подписью `L0`, а HTML не содержит inline `style=""` или `http://`.

#### Scenario: Переключатели Push и Уведомить рендерятся как доступные тумблеры Switch
- **GIVEN** авторизованная страница с центром уведомлений (`nav.templ`) и страница треда задачи с формой ответа (`thread.html`)
- **WHEN** рендерятся элементы `#tg-notif-push-toggle` и `#reply-kind`
- **THEN** оба элемента имеют `role="switch"`, используют классы Tailwind v4 без inline `style=""`, а `ui_enhance.js` синхронизирует `aria-checked` для `#tg-notif-push-toggle`.

#### Scenario: Палитра Cmd+K содержит группу «Действия» с быстрыми командами и двуязычной фильтрацией
- **GIVEN** встроенный скрипт `internal/api/templates/ui_enhance.js`
- **WHEN** пользователь открывает палитру `Cmd+K` с пустым запросом или вводит ключевые слова на русском/английском языке
- **THEN** отображается группа «Действия» с командами «Сменить тему (светлая / тёмная / система)», «Открыть Таймлайн» (`/timeline`), «Открыть Входящие» (`/inbox`) и «Открыть Предложения» (`/proposals`).
