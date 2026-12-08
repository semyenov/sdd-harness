# Capability: team-dx-notify-and-onboarding-ui

## ADDED Requirements

### Requirement: Нативные уведомления ОС в `ctx daemon` по SSE-событиям с дедупликацией
When `ctx daemon` получает SSE-событие `action_page.created` и включен `SDD_DESKTOP_NOTIFY`, `DesktopNotifier` SHALL отправлять нативное уведомление ОС ровно один раз на `page_id` в окне дедупликации и передавать текст строго через срез аргументов `os/exec` без shell-интерполяции.

#### Scenario: Повторное событие для одного `page_id` дедуплицируется, а спецсимволы очищаются
- **GIVEN** `DesktopNotifier` с тестовым `sendFn`
- **WHEN** `NotifyActionPage` вызывается дважды для одного `page_id` и один раз для нового `page_id`
- **THEN** `sendFn` вызывается ровно 2 раза (по одному на уникальный `page_id`), без управляющих символов

### Requirement: Заголовок `X-SDD-Version` и одноразовая команда онбординга в `/team`
When `ctx-serve` обрабатывает HTTP-запрос, ответ SHALL содержать заголовок `X-SDD-Version`; when администратор создает участника или ротирует токен на `/team`, одноразовый блок SHALL содержать готовую команду онбординга с `--token-stdin` и кнопкой копирования.

#### Scenario: `X-SDD-Version` присутствует в ответе, а `/team` рендерит команду онбординга
- **GIVEN** роутер `ctx-serve` с `Version = "v0.2.0"` и создание нового участника через `POST /team/actors`
- **WHEN** проверяются заголовки ответа и HTML-страница `/team`
- **THEN** заголовок `X-SDD-Version` равен `"v0.2.0"`, а одноразовый блок содержит `/install.sh` и `ctx setup --url` с `--token-stdin`
