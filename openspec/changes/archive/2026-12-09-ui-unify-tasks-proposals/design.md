# Design: ui-unify-tasks-proposals

- `internal/api/views/tasks.templ`: `taskTabClass` uses `h-8 px-2.5`, clear-search uses `h-8 px-2.5`, and all 4 status tabs include `data-tooltip`.
- `internal/api/templates/proposals.html`: replace `border-dashed` empty block with `py-16 px-6 text-center max-w-md mx-auto` + `w-10 h-10 rounded-xl bg-surface border border-border`.
- `internal/api/templates/proposal_detail.html`: keep clean `<h1>` + author/timestamp meta row without repeating `← Все предложения` breadcrumb.
- `internal/api/templates/thread.html`: align `Сводка задачи` header divider to `pb-2.5 mb-2.5 border-b border-border` and add `Скопировать ссылку` (`data-copy-url`) button in sidebar actions.
