# Design: Поддержка веб-вкладки achat24.ru в CDP-клиенте

- В `achat.Config` добавляется `URLFilter string` (заполняется в `ConfigFromEnv()` из `ACHAT_URL_FILTER`, по умолчанию `"achat24.ru"`).
- В `discoverPageWS()` структура таргета дополняется полем `URL string` (`json:"url"`).
- Проход по `targets`:
  1. Первый таргет `type == "page"` с непустым `webSocketDebuggerUrl`, у которого `strings.Contains(strings.ToLower(t.URL), filter)` -> возвращается сразу.
  2. Иначе возвращается первый таргет `type == "page"` с непустым `webSocketDebuggerUrl` (fallback для Electron `А-Чат.app`).
- Unit-тест: `/json/list` возвращает вкладку `https://example.com/` первой и `https://achat24.ru/#/` второй — клиент подключается именно к WebSocket вкладки `achat24.ru`.
