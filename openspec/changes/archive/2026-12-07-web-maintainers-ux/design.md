# Design: web-maintainers-ux

## Architecture

1. **View-модель (`internal/api/page_templates.go`, `internal/api/inbox_page.go`)**:
   - В `specOverviewItemView` добавляются поля `MaintainerActorID string` и `MaintainerName string`.
   - В `specsOverviewPageView` добавляется поле `CapabilityRows []capabilityMaintainerRowView` (объединение всех `spec.Slug` и записей `capability_maintainers`, отсортированное по `Capability ASC`, с флагом `Assigned bool`, `ReviewerActorID`, `ReviewerName`, `UpdatedAt`).
   - В `handleGetSpecsHTML` строится map `maintByCap` из уже загруженного `ListCapabilityMaintainers` (0 дополнительных SQL-запросов) для заполнения бейджа на каждой карточке `.Items` и списка `CapabilityRows`.
2. **Шаблон (`internal/api/templates/specs.html`) и стили (`internal/api/templates/styles.css`)**:
   - В `.tg-card-footer-left` каждой карточки спецификации показывается метрика `Мейнтейнер: <strong>{{.MaintainerName}}</strong>` (если назначен).
   - В секции «Мейнтейнеры возможностей (MAINTAINERS)» рендерится компактный список `.tg-maint-table` по `.CapabilityRows`: слева pill `{{.Capability}}`, справа для `$.IsAdmin` inline-форма (`<select name="reviewer_actor_id">` с `selected` на текущем мейнтейнере + кнопка `Сохранить`, плюс при `.Assigned` кнопка `Снять`), для не-админов -- текст текущего мейнтейнера.
   - Ниже для `.IsAdmin` рендерится компактная 1-строчная форма добавления произвольной capability с `<input list="maint-capabilities-list" ...>` и `<datalist id="maint-capabilities-list">`.

## Code Map

- `internal/api/page_templates.go` -- поля `MaintainerActorID`/`MaintainerName` в `specOverviewItemView` и `CapabilityRows` в `specsOverviewPageView`.
- `internal/api/inbox_page.go` -- заполнение `MaintainerName` на карточках и сборка `CapabilityRows` в `handleGetSpecsHTML`.
- `internal/api/templates/specs.html` -- бейдж мейнтейнера на карточках, компактная таблица `CapabilityRows` с inline-выбором и однострочная форма с `<datalist>`.
- `internal/api/templates/styles.css` -- стили `.tg-maint-table`, `.tg-maint-row`, `.tg-maint-inline-form`, `.tg-maint-add-row`.
- `internal/api/editorial_ui_test.go` -- тесты рендера `CapabilityRows`, предвыбранного мейнтейнера, `<datalist>`, бейджа на карточках и скрытия форм от не-администратора.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

<!-- Append-only -->

## Verification Strategy

- `go test -race ./internal/api -run "TestEditorial|TestMaintainer"` -- проверка SSR `/specs` для admin и non-admin, inline-форм, `<datalist>` и CSRF.
- `ctx agent spec validate --dir <wt> --change web-maintainers-ux`.
