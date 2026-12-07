## ADDED Requirements

### Requirement: Автозакрытие устаревших страниц `spec_approve` и понятный UX при устаревании ревизии спецификации
When a Git sync updates a baseline OpenSpec specification to a newer revision or SHA-256, the system SHALL automatically close any open `spec_approve` action pages bound to an older revision or SHA-256 of that specification slug; and when an operator views or submits an HTML response on an open or closed `spec_approve` page whose bound revision or SHA-256 no longer matches the latest specification, the system SHALL display a clear Russian notice with a direct link to `/s/{slug}` while preserving HTTP `409 Conflict` (`spec revision or sha256 mismatch`) for JSON API callers.

#### Scenario: Git sync автоматически закрывает устаревшую открытую страницу `spec_approve`
- **GIVEN** существует открытая страница `ActionPageKindSpecApprove` для спецификации `action-pages` на `rev 1`
- **WHEN** `gitsource.Sync` синхронизирует коммит с обновленным `openspec/specs/action-pages/spec.md` (`rev 2`, новый SHA-256)
- **THEN** старая страница `spec_approve` (`rev 1`) автоматически переводится в статус `closed` с причиной, содержащей `rev 2`, и перестает отображаться как открытая во Входящих

#### Scenario: Устаревшая страница `spec_approve` показывает русскоязычное предупреждение и ссылку на `/s/{slug}` при просмотре и отправке формы
- **GIVEN** открытая страница `ActionPageKindSpecApprove` привязана к `rev 1`, но в хранилище уже сохранена `rev 2` той же спецификации
- **WHEN** администратор открывает `GET /p/{id}` или отправляет HTML-форму `POST /p/{id}/respond` с выбором `approve`
- **THEN** HTML-страница показывает понятное русскоязычное сообщение об устаревании ревизии (без сырого `spec revision or sha256 mismatch`) и прямую ссылку на `/s/{slug}`, а при JSON-запросе (`Accept: application/json`) возвращается `409 Conflict` с `"spec revision or sha256 mismatch"`
