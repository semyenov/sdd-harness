# Tasks: web-maintainers-ux

- [x] 1. Обновить `internal/api/page_templates.go` и `internal/api/inbox_page.go`: добавить `MaintainerActorID`/`MaintainerName` в `specOverviewItemView` и отсортированный список `CapabilityRows` (объединение slug спецификаций и `capability_maintainers`) в `handleGetSpecsHTML`.
- [x] 2. Обновить `internal/api/templates/specs.html`: добавить бейдж мейнтейнера на карточки спецификаций, компактную таблицу `CapabilityRows` с inline `<select>` + «Сохранить»/«Снять» для админа и компактную однострочную форму добавления с `<datalist id="maint-capabilities-list">`.
- [x] 3. Добавить компактные и адаптивные стили `.tg-maint-table`, `.tg-maint-row`, `.tg-maint-inline-form`, `.tg-maint-add-row` в `internal/api/templates/styles.css`.
- [x] 4. Добавить автотесты в `internal/api/editorial_ui_test.go` (проверка inline-назначения по существующим capabilities, предвыбранного `<option selected>`, `<datalist>`, бейджа на карточке и скрытия форм от non-admin) и прогнать `go test -race ./internal/api/...`.
