# Proposal: Упрощённый быстрый триаж предложений (ui-proposals-fast-triage)

## Why

В текущем веб-интерфейсе `/proposals` для утверждения или отклонения `pending`-предложения ревьюеру требуется минимум три шага: открыть карточку `/proposals/{id}`, нажать «Открыть согласование» (создавая отдельную action-страницу `/pages/{id}`) и только там выполнить «Утвердить» или «Отклонить». Это создаёт лишнее трение при регулярном триаже очереди предложений.

## What Changes

- **Прямой переход из `/proposals` в согласование для `pending`-предложений:**
  - если у предложения уже открыта action-страница (`DecisionPagePath`), клик по заголовку ведёт сразу на `/pages/{id}`;
  - если открытой action-страницы нет, клик по заголовку ведёт на `/proposals/{id}#decision`, где сразу доступна форма решения;
  - для `approved` и `rejected` предложений клик по заголовку по-прежнему открывает `/proposals/{id}` с паспортом и итогом.
- **Встроенные действия «Утвердить» / «Отклонить» без промежуточного экрана:**
  - на `/proposals/{id}` в секции `#decision` для `pending`-предложений и ролей с правом утверждения (cookie-сессия администратора) отображаются встроенные формы «Утвердить» и «Отклонить» (с опциональной причиной отклонения);
  - в списке `/proposals` для `pending`-предложений и ролей с правом утверждения отображается компактная кнопка «Утвердить»;
  - добавляются HTML POST-маршруты `POST /proposals/{id}/approve` и `POST /proposals/{id}/reject` с проверкой cookie-сессии, CSRF-токена и `blob_sha256`, использующие `approveProposalCore` и `rejectProposalCore` и выполняющие редирект (`303 See Other`) обратно на `/proposals` или `/proposals/{id}`.

## Impact

- Затронутые файлы: `internal/api/decision_actions.go`, `internal/api/page_templates.go`, `internal/api/templates/proposals.html`, `internal/api/templates/proposal_detail.html`, `internal/api/proposal_detail_test.go`.
- Существующие REST API (`/api/v1/proposals/{id}/approve`, `/api/v1/proposals/{id}/reject`) и action-страницы (`/pages/{id}`) сохраняют полную обратную совместимость.
- Требования безопасности (fail-closed сканирование секретов, проверка `blob_sha256`, CSRF, строгий CSP без inline `style=`) полностью соблюдаются.
