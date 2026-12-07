# Capability Delta: action-pages

## ADDED Requirements

### Requirement: Фильтрация L0-заметок во вкладке «Вся почта» (`/inbox?scope=all&gate=L0`) и при поиске `q`
When an authenticated user requests `GET /inbox?scope=all&gate=L0` or `GET /api/v1/inbox?scope=all&gate=L0` (with or without search query `q`), `control-plane` SHALL select each ACL-visible thread containing at least one `status_note` or `decision_note` message, anchor the inbox item to the newest matching L0 message even when newer non-L0 messages exist in the same thread, and preserve strict `team` vs `restricted` audience ACL.

#### Scenario: Тред со status_note и более поздним вопросом отображается в `/inbox?scope=all&gate=L0`
- **GIVEN** в задаче `T1` сначала опубликована командная заметка `status_note` (`L0`), а затем более позднее сообщение `question` (`L1`), и в задаче `T2` есть приватная `restricted` заметка `status_note`, недоступная `dev-2`
- **WHEN** `dev-1` и `dev-2` запрашивают `GET /api/v1/inbox?scope=all&gate=L0` и `GET /inbox?scope=all&gate=L0`
- **THEN** `dev-1` и `dev-2` видят тред `T1` с якорем на `status_note` и `gate_level=L0`, а `dev-2` не видит приватную заметку задачи `T2`.

#### Scenario: Поиск `q` с фильтром `gate=L0` сопоставляет только L0-сообщения
- **GIVEN** в задаче `T1` есть `status_note` с текстом `"проверки пройдены"` и более поздняя реплика `reply` с текстом `"проверки пройдены повторно"`
- **WHEN** участник запрашивает `GET /api/v1/inbox?scope=all&gate=L0&q=проверки`
- **THEN** выдача возвращает тред `T1` с якорем на `status_note` (`gate_level=L0`), не теряя его из-за совпадения в `reply`.
