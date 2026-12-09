---
wave: 1
depends_on: []
owned_paths:
  - internal/sources/achat/client.go
  - internal/sources/achat/client_test.go
---
# Proposal: Поддержка веб-вкладки achat24.ru при поиске CDP-таргета (achat-web-tab-discovery)

## Why

В `internal/sources/achat/client.go` функция `discoverPageWS` сейчас берет первую попавшуюся вкладку `type == "page"` из CDP `/json/list`. В десктопном Electron-приложении `А-Чат.app` такая вкладка одна, но при использовании веб-версии `https://achat24.ru/#/` в браузере Chrome с несколькими открытыми вкладками клиент может подключиться к посторонней вкладке.

## What Changes

- Добавить в `achat.Config` поле `URLFilter` (из env `ACHAT_URL_FILTER`, по умолчанию `achat24.ru`).
- В `discoverPageWS` сначала искать вкладку `type == "page"`, у которой `url` содержит `URLFilter` (без учета регистра); если такая вкладка не найдена — сохранять fallback на первую вкладку `type == "page"` (обратная совместимость с десктопным `А-Чат.app`).
- Добавить unit-тест в `internal/sources/achat/client_test.go`, проверяющий выбор вкладки `https://achat24.ru/#/` среди нескольких вкладок браузера.

## Impact

- Работают оба сценария без дополнительной настройки: веб-версия `https://achat24.ru/#/` в Chrome и десктопный `А-Чат.app`.
