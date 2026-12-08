# Proposal: fix-topnav-single-row-layout

## Why

После добавления 7-го пункта верхнего меню `Агенты` (`#tg-nav-agents`) навигационная панель `.tg-topnav` (текущие стили: `max-width: 1080px; flex-wrap: wrap;`) перестала помещаться в одну строку на десктопных экранах (`1200-1440px` и средних ширинах `>= 960px`). В результате правый блок действий `.tg-topnav-right` (кнопка быстрого перехода `Переход Ctrl+K` и кнопка профиля `Team Admin`) переносится на вторую строку, увеличивая высоту липкой шапки `.tg-topbar-wrap` и визуально ломая компактность editorial-интерфейса на всех Go SSR-страницах.

## What Changes

- Обновляется спецификация capability `action-pages` (`specs/action-pages/spec.md`): добавляется требование однострочной десктопной раскладки `.tg-topnav` (`>= 960px`) и аккуратной адаптивной раскладки на узких экранах (`< 960px` и `<= 640px`).
- В `internal/api/templates/styles.css` расширяется контейнер `.tg-topnav` (до `max-width: 1240px`), включается однострочный режим (`flex-wrap: nowrap`) на десктопе, уплотняются `padding` и `gap` ссылок `.tg-topnav a` с `white-space: nowrap`, добавляются компактные стили для триггера палитры команд `.tg-cmdk-trigger` (включая скрытие текстовой метки `.tg-cmdk-label` на средних ширинах `960px-1160px` с сохранением `Ctrl+K` и `aria-label`) и усечение длинного имени профиля `.tg-prefs-btn` / `.tg-prefs-label` через `text-overflow: ellipsis`.
- В `internal/api/page_templates.go` (`hubTopNavHTML`) добавляются минимальные семантические классы и обертки (`.tg-cmdk-trigger`, `.tg-cmdk-label`, `.tg-prefs-btn`, `.tg-prefs-label`, `title` с полным именем пользователя) без inline `style="..."` и без изменения существующих ID, ссылок и `data-*`-атрибутов.
- В `internal/api/editorial_ui_test.go` добавляются автоматизированные проверки CSS-контракта и HTML-разметки `.tg-topnav` для всех сценариев OpenSpec.

## Scope & Cross-Change Check

- Затронутая capability: `action-pages`.
- Проверка пересечений в `openspec/changes/`: активных конкурирующих изменений для `action-pages` нет.
- Изменение полностью локализовано в pure-Go SSR-шаблонах (`internal/api/page_templates.go`, `internal/api/templates/styles.css`) и тестах (`internal/api/editorial_ui_test.go`).

## Boundaries & Constraints

- **Always:** Сохранять pure-Go SSR без Node.js/JS-сборщиков, без inline `style="..."`, без внешних URL и без `<img>`/`data:image/`. Сохранять строгий `Content-Security-Policy`, существующие ID (`#tg-nav-inbox`, `#tg-nav-agents`, `#tg-nav-proposals`, `#tg-prefs-popover`), `data-open-cmdk`, `popovertarget`, живые бейджи `data-count` и `data-agents-state`, а также мобильный контракт `<= 640px` (включая `.tg-topnav-right .tg-kbd { display: none; }`).
- **Ask First:** Изменение состава пунктов меню, маршрутов, публичных HTTP API или политики CSP требует отдельного согласования.
- **Never:** Не обходить гейты SDD, не ослаблять ACL-проверки счетчиков шапки и не скрывать функциональные элементы навигации на десктопе.

## Non-Goals

- Изменение перечня 7 разделов навигации или их текстов.
- Переработка палитры команд `<dialog id="tg-cmdk">`, поповера `#tg-prefs-popover` или JavaScript-логики в `ui_enhance.js`.
- Изменение ширины основного контента страниц (`main.tg-shell`, `main.tg-article`).

## Approval Status

- Ожидает утверждения спецификации перед переходом в фазу `implement`.
