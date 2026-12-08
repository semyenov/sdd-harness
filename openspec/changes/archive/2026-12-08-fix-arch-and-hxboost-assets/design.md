# Design: `fix-arch-and-hxboost-assets`

## Architecture

1. **`openspec/architecture.yaml`**:
   - В C3-компоненте `harness` добавить `gitops` в `allowed_imports`.

2. **Автоперезагрузка при смене ассетов в `ui_enhance.js`**:
   - На событии `document.body.addEventListener("htmx:beforeSwap", ...)`:
     - Проверяем, что запрос boosted (`evt.detail && evt.detail.boosted`) и получен полный HTML-ответ (`xhr.responseText`).
     - Извлекаем текущий `href` из `document.querySelector('link[rel="stylesheet"][href^="/assets/styles."]')` и сопоставляем с регулярным выражением `/assets/styles\.[a-f0-9]+\.css` из `xhr.responseText` (аналогично для `/assets/ui_enhance\.[a-f0-9]+\.js`).
     - Если хотя бы один хэш изменился, выставляем `evt.detail.shouldSwap = false` и вызываем `window.location.assign(targetURL)` (из `xhr.responseURL` или `evt.detail.pathInfo.requestPath`).

## Verification Strategy

- `go test -race -count=1 ./internal/openspec/...`
- `go test -count=1 ./internal/api/...`
- `ctx agent spec validate --dir <wt> --change fix-arch-and-hxboost-assets`
