---
wave: 1
depends_on: []
owned_paths:
  - cmd/ctx/
  - internal/ctxclient/
---

# Proposal: Изоляция тестов `cmd/ctx` и `internal/ctxclient` от живого `control-plane` (`isolate-cli-tests-from-live-cp`)

## Why

Сейчас при запуске `go test ./cmd/ctx` и `go test ./internal/ctxclient` тесты вроде `wave_checkpoint_cli_test.go` (`wave-c`, `wave-d`, `wave-e`) не изолируют `HOME`, `XDG_CONFIG_HOME` и `SDD_CONTROL_PLANE_URL`. Поскольку `DefaultControlPlaneURL` равен `http://127.0.0.1:8799`, а в `~/.config/sdd-harness/` лежат реальные настройки разработчика, каждый прогон тестов отправляет реальные HTTP-запросы в локальный `control-plane`, засоряя PostgreSQL пустыми задачами (`wave-c`, `wave-d`, `wave-e` и др.).

## What Changes

1. Добавить `cmd/ctx/testmain_test.go` и `internal/ctxclient/testmain_test.go` с `TestMain(m *testing.M)`:
   - Перенаправлять `HOME` и `XDG_CONFIG_HOME` во временный каталог (удаляется после тестов).
   - Сбрасывать `SDD_CONFIG_PATH`, `SDD_AUTH_TOKEN`, `SDD_TOKEN`, `SDD_API_KEY`, `SDD_ACTOR_ID`.
   - Устанавливать `SDD_CONTROL_PLANE_URL=http://127.0.0.1:1` (заведомо недоступный локальный порт с мгновенным `ECONNREFUSED`), чтобы ни один тест без явного `httptest.NewServer` не мог достучаться до живого `127.0.0.1:8799`.
2. Проверить и при необходимости скорректировать отдельные тесты, которые проверяют значение `DefaultControlPlaneURL` по умолчанию (явно сбрасывая `SDD_CONTROL_PLANE_URL` через `t.Setenv`), без ослабления проверок.
3. Добавить тест-регрессию, проверяющий, что дефолтная конфигурация в тестовой среде изолирована от `127.0.0.1:8799` и домашнего каталога пользователя.

## Boundaries & Constraints

- **Always:** гарантировать 100% изоляцию `go test ./cmd/ctx/... ./internal/ctxclient/...` от живого `control-plane` и `~/.config/sdd-harness/`; не менять production-поведение `DefaultControlPlaneURL`.
- **Ask First:** изменение production-кода конфигурации `ctxclient`.
- **Never:** не удалять и не ослаблять существующие тесты `cmd/ctx` и `internal/ctxclient`.

## Non-Goals

- Изменение схемы БД или API `control-plane`.
