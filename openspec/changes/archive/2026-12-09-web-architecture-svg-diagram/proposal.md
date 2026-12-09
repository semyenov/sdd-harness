---
wave: 1
depends_on: []
owned_paths:
  - internal/api/architecture_page.go
  - internal/api/architecture_svg.go
  - internal/api/architecture_svg_test.go
  - internal/api/templates/architecture.html
  - internal/api/templates/styles.css
---
# Proposal: Серверная SVG-диаграмма архитектуры C1/C2/C3 и графа сервисов на `/architecture` (web-architecture-svg-diagram)

## Why

Сейчас страница `/architecture` показывает только текстовые карточки репозиториев и свернутый исходник Mermaid в `<details>`. Пользователь не видит саму визуальную диаграмму архитектуры ни для межсервисного графа (Multi-repo), ни для внутренней C1/C2/C3 структуры репозитория (контейнеры, внешние акторы/системы, граф компонентов из `ArchitectureJSON`).

При этом архитектурный инвариант проекта запрещает сторонние JS-библиотеки, CDN и Node.js-рантаймы, а строгий CSP (`script-src 'self'`, `style-src 'self'`) запрещает inline `style="..."` и внешние ресурсы. Оптимальное решение — чистая серверная генерация адаптивного inline SVG на Go с тематизацией через CSS-классы и токены `styles.css`.

## What Changes

1. Добавить чистый Go SVG-рендерер (`internal/api/architecture_svg.go`), генерирующий безопасный, детерминированный и адаптивный к Light/Dark теме inline `<svg>` без inline `style="..."` и без нарушения C3-границ (`internal/api` не импортирует `internal/openspec`, декодируя `RepositoryRecord.ArchitectureJSON` в локальный DTO):
   - **Режим «Система и контейнеры (C1/C2)»** (когда у репозитория заполнен `ArchitectureJSON` с `c1`/`containers`): три колонки — внешние акторы слева, контур системы с контейнерами (`service`/`cli`) и кликабельными контрактами `/s/{slug}` в центре, внешние системы справа, со стрелками связей.
   - **Режим «Компоненты (C3)»** (когда в `ArchitectureJSON` есть `components`): слоистый DAG (топологическая глубина по `allowed_imports`) с карточками компонентов, бейджем `stdlib`, и плавными кубическими кривыми Безье.
   - **Режим «Сервисы (Multi-repo)»**: граф репозиториев и межсервисных контрактных связей (с кликабельными ссылками `/s/{contract_slug}` и красной пунктирной подсветкой устаревших контрактов `DRIFT`).
2. Добавить на `/architecture` (`internal/api/architecture_page.go`, `internal/api/templates/architecture.html`) секцию визуальной диаграммы с переключателем уровня (`?view=landscape|c2|c3`, умный дефолт: если `>1` репозиториев или есть межрепозиторные связи — `landscape`, если 1 репозиторий с C1/C2 манифестом — `c2`), сохраняя существующие фильтры `?stack=` / `?drifted=1`, карточки репозиториев и `<details>Экспорт диаграммы (Mermaid)</details>`.
3. Добавить CSS-классы SVG-диаграммы в `internal/api/templates/styles.css` с полной поддержкой светлой и темной тем (`var(--card)`, `var(--surface)`, `var(--border)`, `var(--text)`, `var(--muted)`, `var(--accent)`, `var(--danger)`).
4. Добавить автоматизированные тесты (`internal/api/architecture_svg_test.go`) на генерацию SVG (C1/C2, C3, Multi-repo, drift, XSS-экранирование, отсутствие inline `style=`, сохранение CSP и существующих контрактов `/architecture`).

## Impact

- На `/architecture` сразу отображается живая, читаемая SVG-диаграмма архитектуры (C1/C2, C3 и Multi-repo) в светлой и темной темах без единой внешней зависимости.
- Все существующие тесты (`TestArchitecturePage`, `TestSimplifyWebUI`) и `ctx agent arch check` сохраняются зелеными.
