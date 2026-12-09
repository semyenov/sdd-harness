# Specification: local-personal-sources-owa-achat

## ADDED Requirements

### Requirement: Приоритетный выбор вкладки achat24.ru в CDP /json/list
При выборе CDP-таргета в `internal/sources/achat` клиент MUST в первую очередь выбирать вкладку `type == "page"`, чей `url` содержит `URLFilter` (по умолчанию `achat24.ru`, переопределяется `ACHAT_URL_FILTER`), и MUST сохранять fallback на первую вкладку `type == "page"` для совместимости с десктопным приложением `А-Чат.app`.

#### Scenario: Выбор вкладки achat24.ru среди нескольких вкладок браузера
- WHEN CDP `/json/list` возвращает несколько вкладок `type == "page"`, где первой идет посторонняя страница, а второй — `https://achat24.ru/#/`
- THEN клиент выбирает `webSocketDebuggerUrl` вкладки `https://achat24.ru/#/`
