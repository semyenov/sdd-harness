# Design: team-page-editorial-redesign

## Architectural Decisions

1. **View-модель (`internal/api/team_page.go`):**
   - В `teamActorRowView` добавляются:
     - `Initials string` (1-2 заглавных символа из имени или ID для монограммы `.tg-team-avatar`);
     - `RoleLabel string` (`Админ`, `Участник`, `Наблюдатель`);
     - `CreatedDate string` (`2006-01-02`, при сохранении полного `CreatedAt` для `title`);
     - `IsLastActiveAdmin bool` (`a.Active && a.Role == contracts.RoleAdmin && adminCount == 1`).
   - В `teamPageView` / `teamPageFlash` добавляется `OpenCreateForm bool` (автоматически `true` при ошибке валидации в `handlePostTeamCreateActorHTML`, чтобы форма оставалась открытой).
2. **Разметка (`internal/api/templates/team.html`):**
   - Верхняя компактная панель `.tg-team-toolbar`: слева спокойные метрики (`Активных`, `Админов`, при наличии `Деактивированных`), справа для администратора `<details class="tg-team-add">` с кнопкой `+ Добавить участника` и компактной 3-колоночной формой создания внутри.
   - Таблица `.tg-team-table` с шапкой `.tg-team-head` и строками `.tg-team-row` (класс `.is-inactive` для деактивированных; для не-админа 4-колоночная сетка `.tg-team-table-ro` без колонки `Управление`).
   - В колонке `Управление` каждой строки: `<details class="tg-team-menu">` -> `<summary class="tg-team-menu-trigger">Управлять</summary>` + поповер `.tg-team-menu-panel` с компактным селектом роли + `Сохранить`, кнопкой `Ротировать токен` и кнопкой `Деактивировать` / `Активировать` (с `disabled` и пояснением при `IsLastActiveAdmin`).
   - Сохраняются `#one-time-token-banner`, `hx-history="false"`, `action="/team/actors"`, `csrf_token`, `Деактивирован`.
3. **Стили (`internal/api/templates/styles.css`):**
   - Выделенный блок `.tg-team-*` в общей теплой редакционной палитре (`--surface`, `--surface-subtle`, `--border`, `--text-muted`, `--accent`, `--danger`) с темной темой и адаптацией под мобильные экраны (`@media (max-width: 720px)`).
   - Никаких `overflow: hidden` на контейнере таблицы, чтобы поповер `.tg-team-menu-panel` не обрезался на последней строке.

## Verification Strategy

- Обновить/дополнить `TestTeamPageSSRDirectoryCSRFAndOneTimeToken` в `internal/api/actor_access_lifecycle_test.go`: проверить наличие `.tg-team-table`, `.tg-team-menu`, `.tg-team-add`, `data-copy-text`, локализованных ролей, сохранение `#one-time-token-banner` + `hx-history="false"` и `actionPageCSP`.
- Прогнать `go vet ./...`, `go test -race -count=1 ./internal/api -run "TestActor|TestTeamPage"`, `ctx agent spec validate`.

## Review Pass 1

- Проверено отсутствие `overflow: hidden` на `.tg-team-table` (поповер `.tg-team-menu-panel` не обрезается на последней строке), отсутствие декоративных unicode-символов в CSS (чистый CSS-треугольник через `border`), отсутствие инлайн `<script>` (строго по `actionPageCSP`).
- Проверены светлая и темная темы через стандартные CSS-токены (`--card`, `--surface`, `--bg`, `--border`, `--accent-soft`, `--danger-bg`, `--shadow-md`) и мобильный breakpoint `@media (max-width: 720px)`.
- Верификация: `openspec validation OK`, `go vet ./...` PASS, `go test -race -count=1 ./internal/api -run "TestActor|TestTeamPage"` PASS (7/7).
