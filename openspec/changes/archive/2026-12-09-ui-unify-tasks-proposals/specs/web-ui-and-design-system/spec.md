# web-ui-and-design-system Specification Delta

## ADDED Requirements

### Requirement: Uniform Tasks and Proposals List and Detail Chrome
`/tasks`, `/proposals`, `/t/{id}`, and `/proposals/{id}` MUST share uniform `h-8` filter tab heights, centered zero-states without `border-dashed`, single top-bar breadcrumbs, and consistent right-sidebar passport dividers and copy-link actions.

#### Scenario: Tasks and proposals render uniform chrome
- GIVEN an authenticated user opens `/tasks`, `/proposals`, `/t/{id}`, or `/proposals/{id}`
- WHEN the SSR HTML is rendered
- THEN filter tabs MUST use `h-8`, empty states MUST use the centered zero-state without `border-dashed`, and detail sidebars MUST include the `Скопировать ссылку` action.
