# Design: openspec-canonical-consolidation

## 1. Принцип консолидации

Вся переработка выполнена по актуальному исходному коду на `main` с распределением 11 доменов между 4 параллельными агентами без пересечения файлов:
- **Агент 1:** `ctx-cli-and-home`, `harness-daemon-and-hooks`, `security-and-audit`
- **Агент 2:** `team-hub-and-auth`, `tasks-and-agent-mail`, `action-pages`
- **Агент 3:** `web-ui-and-design-system`, `c4-architecture-and-multirepo`
- **Агент 4:** `openviking-and-context-pack`, `sources-and-personal-connectors`, `openspec-governance`, `openspec/config.yaml`, `openspec/architecture.yaml`

После верификации 106 устаревших micro-spec каталогов удалены из `openspec/specs/` (при этом полная история изменений остается в `openspec/changes/archive/`).

## 2. Инварианты совместимости

- Сохранен slug `action-pages`, на который ссылается `openspec/architecture.yaml` (`containers[].exposes`); второй контракт обновлен на `team-hub-and-auth`.
- Все 11 файлов `openspec/specs/<slug>/spec.md` проходят строгий валидатор `internal/openspec` (`# Capability:`, `## Requirements`, RFC 2119 глаголы, `#### Scenario:` с `GIVEN`/`WHEN`/`THEN`, обычная клавиатурная пунктуация).
- `openspec/architecture.yaml` сохраняет все 22 компонента, пакеты, `allowed_imports` и флаги `stdlib_only` (`ctx agent arch check`: 31 пакет, 0 нарушений).
- Проверено, что ни один тест в `cmd/` или `internal/` не зависит от имен удаленных micro-spec каталогов в `openspec/specs/`.
