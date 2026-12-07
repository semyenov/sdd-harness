# Capability: action-pages

## ADDED Requirements

### Requirement: Отображение кэшированных L0/L1 обзоров и связанных решений в Web UI
When an authenticated user opens `GET /specs`, `GET /s/{slug}`, or `GET /t/{task_id}`, `control-plane` SHALL render cached `abstract_l0` on `/specs` without N+1 material queries, SHALL render a collapsible `<details>` L0/L1 overview and related decisions section on `/s/{slug}`, and SHALL render a collapsible `<details>` task context (L0/L1) block on `/t/{task_id}` in pure Go `html/template` with escaped Markdown and intact ACL checks.

#### Scenario: Карточки /specs без N+1 и блоки L0/L1 на /s/{slug} и /t/{task_id}
- **GIVEN** спецификация с кэшированными `abstract_l0`/`overview_l1`, связанным командным решением и задачей с закрепленными материалами
- **WHEN** авторизованный пользователь открывает `GET /specs`, `GET /s/{slug}` и `GET /t/{task_id}`
- **THEN** `/specs` отображает L0-описание, `/s/{slug}` отображает сворачиваемый блок L0/L1 и секцию связанных решений, `/t/{task_id}` отображает сворачиваемый блок «Контекст задачи (L0/L1)» с SHA-256, а неавторизованный доступ по-прежнему блокируется формой входа.
