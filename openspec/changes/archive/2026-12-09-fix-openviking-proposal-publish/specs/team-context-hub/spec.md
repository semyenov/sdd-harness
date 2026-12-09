# Capability: team-context-hub

## ADDED Requirements

### Requirement: Прозрачная обработка ошибок публикации предложения в OpenViking и zero-PII логирование
При сбое `deps.OV.PutResource` в `approveProposalCore` (`POST /api/v1/proposals/{id}/approve`) `control-plane` SHALL записывать структурированный лог `slog.WarnContext` с `proposal_id`, `viking_uri` и санитизированной ошибкой `err` (без сырого заголовка, тела предложения, PII, токенов или секретов). Если ошибка оборачивает `openviking.ErrPathBusy` или `openviking.ErrUnavailable`, `control-plane` SHALL возвращать `HTTP 503 Service Unavailable` с понятным retryable-сообщением; для прочих ошибок публикации `control-plane` SHALL возвращать `HTTP 502 Bad Gateway`. В обоих случаях активный материал в PostgreSQL MUST NOT создаваться до успешной публикации, а предложение SHALL оставаться в восстанавливаемом состоянии `ProposalPublishing` для идемпотентного повторного утверждения по тому же `expected_sha256`.

#### Scenario: Временная занятость или недоступность OpenViking возвращает 503 Service Unavailable с zero-PII логом
- **GIVEN** существует ожидающее предложение `P1` с `blob_sha256 = H1`, содержащее чувствительный текст в теле, а `deps.OV.PutResource` возвращает ошибку, оборачивающую `openviking.ErrPathBusy` или `openviking.ErrUnavailable`
- **WHEN** `admin` вызывает `POST /api/v1/proposals/P1/approve` с `expected_sha256 = H1`
- **THEN** `control-plane` возвращает `HTTP 503 Service Unavailable` с retryable-сообщением, пишет `slog.WarnContext` с `proposal_id = P1`, `viking_uri` и санитизированной ошибкой без текста предложения или PII, и не создает активный материал в PostgreSQL

#### Scenario: Прочие ошибки OpenViking возвращают 502 Bad Gateway с zero-PII логом
- **GIVEN** существует ожидающее предложение `P1` с `blob_sha256 = H1`, а `deps.OV.PutResource` возвращает не-retryable ошибку (не `ErrPathBusy` и не `ErrUnavailable`)
- **WHEN** `admin` вызывает `POST /api/v1/proposals/P1/approve` с `expected_sha256 = H1`
- **THEN** `control-plane` возвращает `HTTP 502 Bad Gateway` с сообщением `publish to openviking failed`, пишет `slog.WarnContext` с `proposal_id = P1`, `viking_uri` и санитизированной ошибкой без текста предложения или PII, и не создает активный материал в PostgreSQL

#### Scenario: Повторное утверждение после временной ошибки 503 идемпотентно завершает публикацию
- **GIVEN** первая попытка `POST /api/v1/proposals/P1/approve` с `expected_sha256 = H1` завершилась `HTTP 503` из-за `ErrPathBusy`, оставив предложение в статусе `ProposalPublishing`
- **WHEN** OpenViking освобождает блокировку и `admin` повторно вызывает `POST /api/v1/proposals/P1/approve` с тем же `expected_sha256 = H1`
- **THEN** `control-plane` успешно публикует ресурс в OpenViking, фиксирует активный материал в PostgreSQL и переводит предложение `P1` в статус `approved` с ответом `HTTP 200 OK`
