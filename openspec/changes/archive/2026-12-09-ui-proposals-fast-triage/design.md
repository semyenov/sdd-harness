# Design: ui-proposals-fast-triage

## Архитектурные решения

### 1. Прямой маршрут заголовка в `/proposals`

В `proposalOverviewItemView` добавляется поле `PrimaryHref string`:
- если `IsPending` и `DecisionPagePath != ""` -> `PrimaryHref = DecisionPagePath` (`/pages/{id}`);
- если `IsPending` и `DecisionPagePath == ""` -> `PrimaryHref = "/proposals/" + url.PathEscape(pr.ID) + "#decision"`;
- иначе (`approved` / `rejected`) -> `PrimaryHref = "/proposals/" + url.PathEscape(pr.ID)`.

В `internal/api/templates/proposals.html` заголовок карточки использует `href="{{.PrimaryHref}}"`, а ссылка «Открыть» в футере карточки сохраняет `href="/proposals/{{.ID}}"` для прямого перехода в паспорт.

### 2. Права на inline-утверждение (`CanApprove`)

`approveProposalCore` и `rejectProposalCore` требуют `actor.Role == contracts.RoleAdmin`. Поэтому в `proposalsOverviewPageView` и `proposalDetailPageView` добавляется поле:
```go
CanApprove: res.AuthMode == "cookie" && res.Session != nil && res.Actor.Role == contracts.RoleAdmin
```
Кнопки быстрого утверждения/отклонения рендерятся только при `IsPending && CanApprove` и при наличии `FullSHA`.

### 3. HTML POST-обработчики

В `registerProposalHTMLRoutes` добавляются:
- `POST /proposals/{id}/approve` -> `handleApproveProposalHTML`
- `POST /proposals/{id}/reject` -> `handleRejectProposalHTML`

Оба обработчика:
1. Проверяют cookie-сессию (`res.AuthMode == "cookie" && res.Session != nil`), иначе `403 Forbidden`.
2. Ограничивают тело через `http.MaxBytesReader` (`maxActionPageBodyBytes`) и парсят форму.
3. Проверяют `csrf_token` через `constantTimeEqual`, иначе `403 Forbidden`.
4. Вызывают `approveProposalCore` / `rejectProposalCore` с `blob_sha256` (и `reason` для reject). При статусе != 200 возвращают `http.Error(w, msg, status)` (включая `409 Conflict` при несовпадении SHA-256 и `422 Unprocessable Entity` при обнаружении секрета).
5. Выполняют `303 See Other` на безопасный локальный `return_to` (`/proposals` или `/proposals/{id}`), по умолчанию `/proposals/{id}`.

### 4. Шаблоны и CSP

- В `internal/api/templates/proposal_detail.html` в сайдбаре паспорта добавляется блок `id="decision"` с формами «Утвердить» и «Отклонить» (с полем причины).
- В `internal/api/templates/proposals.html` в футере карточки для `pending` + `$.CanApprove` добавляется компактная форма «Утвердить» с `return_to=/proposals`.
- Используются только существующие классы дизайн-системы из `styles.css`, без inline `style="..."` и без `http://`.
