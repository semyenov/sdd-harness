# Tasks: Унификация всех страниц Web UI (`unify-web-ui-pages`)

- [x] 1. Добавить недостающие UTC timestamp поля (`UpdatedAtUTC` / `CreatedAtUTC`) во view-модели списков `inbox`, `proposals`, `specs`, `events` в `internal/api/*.go`.
- [x] 2. Унифицировать списковые шаблоны (`internal/api/templates/inbox.html`, `proposals.html`, `specs.html`, `events.html`, `architecture.html`, `team.html`): добавить `tg-kicker`, `<time class="tg-card-time" data-utc="...">`, единый текст `Сбросить` и `hx-boost` в empty-states, `#architecture-region` в `architecture.html`, `tg-banner error` в `team.html`.
- [x] 3. Унифицировать `internal/api/views/agents.templ` (`tg-banner error` вместо `tg-banner danger`) и перегенерировать `agents_templ.go`.
- [x] 4. Добавить недостающие CSS-классы в `internal/api/templates/styles.css` (`.tg-detail-head` и утилиты/компоненты взамен инлайн-стилей детальных страниц).
- [x] 5. Унифицировать детальные шаблоны (`internal/api/templates/action_page.html`, `review_page.html`, `spec_detail.html`, `thread.html`): `<header class="tg-page-head tg-detail-head">`, `<title>... — CTX</title>`, `topNavShell "inbox" .Shell` + `&larr; Входящие`, `&rarr;` вместо `->`, `tg-banner neutral` в `review_page.html`, `tg-tab-count` в `thread.html`, удалить все инлайн `style="..."`.
- [x] 6. Добавить/обновить автоматизированные тесты в `internal/api/` для всех сценариев спецификации и прогнать `make check` и `ctx agent arch check --dir .`.
