# Tasks: Модернизация генератора GitHub Pages (`scripts/gen_pages.go`)

## Вертикальные срезы реализации

- [x] 1. **Выделение тестируемого ядра генератора, включение `ROADMAP.md` и `docs/adr/ADR-*.md`, удаление `docs/site/index.html`:**
  - Создать пакет `scripts/pagesgen` (`pagesgen.go`, `templates.go`) и перевести `scripts/gen_pages.go` на вызов `pagesgen.Generate(...)` с сохранением флага `-out`.
  - Добавить `docs/ROADMAP.md` в `docsList`, реализовать динамическое сканирование `docs/adr/ADR-*.md` (с безопасной обработкой отсутствия `docs/adr/`), отдельную группу ADR в сайдбаре и на главной, динамический счетчик разделов (`len(Docs)`).
  - Удалить устаревший файл `docs/site/index.html`.
- [x] 2. **Пайплайн Markdown: `WithAutoHeadingID`, YAML frontmatter бейджи, GitHub Alerts, таблицы и переписывание ссылок:**
  - Включить `parser.WithAutoHeadingID()` в Goldmark.
  - Реализовать `splitFrontmatter` с парсингом `title`/`status`/`scope`/`affects_c4`, рендером бейджей для ADR и отказоустойчивой обработкой файлов без frontmatter или с битым YAML frontmatter.
  - Реализовать преобразование GitHub Alerts (`[!NOTE]`, `[!TIP]`, `[!IMPORTANT]`, `[!WARNING]`, `[!CAUTION]`) и обертку таблиц `<div class="table-wrap">` с `overflow-x: auto`.
  - Реализовать переписывание относительных ссылок с поддержкой поддиректорий (`adr/ADR-*.md`, `../README.md`) и преобразование ссылок вне `docs/` (`../openspec/...`) в GitHub blob URL.
- [x] 3. **Навигация, поиск `Cmd+K` (`_site/search-index.json`), копирование кода, мобильное меню и переключатель темы:**
  - Извлекать `h2`/`h3` в правое липкое оглавление (TOC "На этой странице") и добавить нижнюю навигацию "Предыдущий / Следующий раздел".
  - Генерировать `_site/search-index.json` и встроить zero-dependency клиентский поиск (`Cmd+K` / `/`) с безопасной обработкой пустого запроса и экранированием HTML (защита от XSS).
  - Добавить кнопки "Копировать" на все `<pre><code>` (кроме Mermaid), сворачиваемое мобильное меню (`<= 860px`) и переключатель темы `Light / Dark / System` в `localStorage` с синхронизацией Mermaid.
- [x] 4. **Герметичные автоматизированные тесты и финальная верификация:**
  - Написать unit и интеграционные тесты в `scripts/pagesgen/pagesgen_test.go` на базе `t.TempDir()` (без обращения к хостовому `~/.ctx` или `.worktrees/`), покрывающие каждый `Scenario:` спецификации.
  - Прогнать `go run ./scripts/gen_pages.go -out "$(mktemp -d)"`, `go test -race ./scripts/pagesgen/...`, `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.

## Scenario -> Test Mapping

| OpenSpec Scenario | Тест / Проверка (`scripts/pagesgen/pagesgen_test.go`) | Что проверяется |
| --- | --- | --- |
| Включение ROADMAP, группы ADR и динамического счетчика разделов | `TestGenerateSite_IncludesRoadmapADRsAndDynamicCounter` | Наличие `_site/docs/roadmap.html`, `_site/docs/adr/ADR-*.html`, отдельной группы ADR в сайдбаре и `index.html`, динамического счетчика `len(Docs)`, отсутствие `docs/site/index.html` в репозитории |
| Отсутствие каталога docs/adr не приводит к падению генератора | `TestGenerateSite_MissingADRDirSucceeds` | Успешная генерация во временном каталоге `t.TempDir()` без `docs/adr/`, отсутствие пустой/битой секции ADR |
| Авто-якоря заголовков, бейджи frontmatter ADR и GitHub Alerts | `TestRenderMarkdown_AutoHeadingIDFrontmatterAndAlerts` | Атрибуты `id` у `h2`/`h3`, вырезание YAML frontmatter и рендер бейджей `status`/`scope`, трансформация всех 5 GitHub Alerts (`NOTE`, `TIP`, `IMPORTANT`, `WARNING`, `CAUTION`) без сырых `[!...]` |
| Файл без frontmatter и с некорректным frontmatter обрабатываются без падения | `TestSplitFrontmatter_MissingAndMalformedYAML` | Корректный рендер документа без frontmatter, с незакрытым `---` и с синтаксически неверным YAML без паники и без ошибки генерации |
| Переписывание ссылок на поддиректории docs/adr и файлы вне docs | `TestRewriteLinks_SubdirectoriesAndRepoBlobURLs` | Переписывание `./adr/ADR-0001-...md` -> `adr/ADR-0001-....html`, `../architecture.md` (из ADR) -> `../architecture.html`, `../openspec/architecture.yaml` -> `https://github.com/semyenov/sdd-harness/blob/main/openspec/architecture.yaml`; отсутствие битых локальных `.md` ссылок в `_site` |
| Правое оглавление TOC, кнопки перехода, копирование кода, таблицы, мобильное меню и тема | `TestGenerateSite_NavigationUXControlsAndThemeSync` | Наличие правого TOC (`h2`/`h3`), ссылок Prev/Next, `.table-wrap` вокруг `<table>`, скрипта кнопок "Копировать", мобильного drawer (`<= 860px`) и переключателя темы `Light / Dark / System` (`localStorage` + Mermaid) |
| Клиентский поиск Cmd+K по search-index.json и пустой запрос | `TestGenerateSite_SearchIndexAndEmptyQueryHandling` | Валидный `_site/search-index.json` со всеми `docs` и `adr`, наличие обработчиков `Cmd+K` / `/`, корректная обработка пустого запроса без JS-ошибок |
| Защита от XSS при рендере результатов поиска | `TestGenerateSite_SearchXSSEscaping` | Экранирование HTML-тегов (`<script>`, `<img onerror=...>`) в `search-index.json` / клиентском рендере (использование `escapeHTML` / `textContent`, отсутствие сырой вставки пользовательского ввода через `innerHTML`) |

## Команды верификации

```bash
go test -race -v ./scripts/pagesgen/...
OUT_TMP=$(mktemp -d) && go run ./scripts/gen_pages.go -out "$OUT_TMP" && test -f "$OUT_TMP/search-index.json" && test -f "$OUT_TMP/docs/roadmap.html" && rm -rf "$OUT_TMP"
make check
ctx agent spec validate --dir . --change improve-git-pages-docs
ctx agent arch check --dir .
```
