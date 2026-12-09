# web-ui-and-design-system Specification Delta

## ADDED Requirements

### Requirement: Unified High-Contrast Tooltip System With Keyboard Hints
The CTX Hub Web UI MUST provide a single floating tooltip layer (`#tg-tooltip`) with high-contrast light/dark styling, a directional pointer arrow, optional keyboard shortcut pills (`data-tooltip-kbd`), hover-delay smoothing, and automatic promotion of native `title` attributes so tooltips are consistent and never clipped by `overflow: hidden` containers.

#### Scenario: Interactive controls render custom tooltip attributes
- GIVEN an authenticated user loads `/inbox`, `/tasks`, `/agents`, or `/architecture`
- WHEN the SSR HTML and `ui_enhance.js` are served
- THEN header controls, sidebar actions, and C4 zoom controls MUST include `data-tooltip` attributes and `ui_enhance.js` MUST support `data-tooltip-kbd` rendering and `data-placement` flipping without inline event handlers.
