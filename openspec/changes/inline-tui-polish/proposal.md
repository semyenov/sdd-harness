# Proposal: inline-tui-polish

## Why

Улучшить inline TUI (`internal/tui/inlinehelper`) по пяти направлениям:
1. Заменить холодную сине-циановую палитру на 5-цветную семантическую палитру CTX (Warm Stone + Terracotta + Emerald + Amber + Crimson) для светлой и темной тем.
2. Добавить нормализацию хоткеев русской раскладки для всех режимов навигации, не затрагивая текстовый ввод (`modeStart`, `modeSearch`).
3. Поддержать быстрый триаж (`a`/`r`) прямо из списка утверждений с возвратом фокуса в список (пока остаются элементы) и отображением канонических URL (`/proposals/{id}`, `/specs/{slug}`, `/tasks/{id}`, `/pages/{id}`, `/timeline`).
4. Добавить в шапку-снапшот компактную индикацию `discovery_state` (`needs_discovery`/`partial`), активных агентов и ожидающих чекпоинтов.
5. Упростить UX главного меню: убрать дублирующую статическую строку `Команды: ctx open ...` и ограничить главное меню максимум 9 пунктами под клавиши `1-9`.

## What Changes

- Обновить палитру стилей в `internal/tui/inlinehelper/theme.go` (Warm Stone, Terracotta, Emerald, Amber, Crimson).
- Добавить единый хелпер нормализации русской раскладки и хелпер канонических ссылок в `internal/tui/inlinehelper/helper.go`.
- Поддержать быстрый триаж `a`/`r` из `modeApproveList` с возвратом фокуса в список и вывод канонических URL в `modes.go`, `commands.go`, `update.go`, `view.go`.
- Расширить `renderHeader` индикаторами `discovery_state`, активных агентов и ожидающих чекпоинтов.
- Убрать статическую строку `Команды: ...` из `renderMenu` и гарантировать не более 9 пунктов в `menuActions()`.

## Boundaries & Constraints

- **Always:** Сохранять `AltScreen=false`, read-only поведение снапшота (без создания `audit_spool/`), отсутствие утечки токенов и секретов.
- **Ask First:** Изменение публичных CLI-флагов или API-контрактов control-plane.
- **Never:** Искажать текстовый ввод в `modeStart` и `modeSearch`, нарушать SDD-гейты.

## Non-Goals

- Изменения за пределами пакета `internal/tui/inlinehelper`.
