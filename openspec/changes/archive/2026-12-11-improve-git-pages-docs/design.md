# Design: Модернизация генератора GitHub Pages (`scripts/gen_pages.go`)

## 1. Обзор и архитектурные границы

`scripts/gen_pages.go` является автономным генератором статического сайта документации на чистом Go (`go 1.26+`, единый `go.mod`), запускаемым в CI командой `go run ./scripts/gen_pages.go -out _site` (см. `.github/workflows/pages.yml`).

- **Влияние на C4 (`openspec/architecture.yaml`):** `scripts/` находится вне C3-пакетов `cmd/` и `internal/`; изменение не добавляет новых зависимостей в `go.mod` (используются только stdlib, `github.com/yuin/goldmark` и `gopkg.in/yaml.v3`, уже присутствующие в `go.mod`), не нарушает границы `stdlib_only` и не влияет на два основных бинарника `cmd/ctx` и `cmd/ctx-serve`.
- **Граница OpenViking AGPL-3.0:** генератор не взаимодействует с OpenViking, PostgreSQL 17 или локальным `~/.ctx/` -- он читает только статические файлы репозитория (`docs/`, `scripts/install.sh`, `scripts/install.ps1`) и записывает статический артефакт в `-out`.
- **Удаление устаревшего артефакта:** статическая страница `docs/site/index.html` больше не используется и удаляется, чтобы исключить дублирование и дрейф относительно `_site/index.html`.

## 2. Структура данных и инвентаризация документов

Для поддержки `docs/ROADMAP.md` и динамической группы `docs/adr/ADR-*.md` вводится единая модель документа:

```go
type docFrontmatter struct {
	Title     string   `yaml:"title"`
	Status    string   `yaml:"status"`
	Scope     string   `yaml:"scope"`
	AffectsC4 []string `yaml:"affects_c4"`
}

type tocItem struct {
	Level int    // 2 или 3
	ID    string // авто-сгенерированный Goldmark id
	Text  string // очищенный текст заголовка
}

type docSpec struct {
	Src        string
	RelSrc     string // путь относительно docs/, например "architecture.md" или "adr/ADR-0001-....md"
	Slug       string // например "architecture" или "adr/ADR-0001-..."
	OutRelPath string // путь внутри _site/docs/, например "architecture.html" или "adr/ADR-0001-....html"
	Group      string // "docs" или "adr"
	Title      string
	Desc       string
	Icon       template.HTML
	Meta       docFrontmatter
}
```

### Обнаружение документов

1. **Основные разделы (`Group = "docs"`):** явный упорядоченный список `docsList` дополняется записью для `docs/ROADMAP.md` (slug `roadmap`, заголовок `"Дорожная карта"`).
2. **Группа ADR (`Group = "adr"`):** функция `discoverADRDocs(rootDir)` читает каталог `<rootDir>/docs/adr/` и собирает все обычные файлы, соответствующие шаблону `ADR-*.md`, в отсортированном лексикографическом порядке.
   - Если каталог `docs/adr/` отсутствует (`os.IsNotExist`) или не содержит файлов `ADR-*.md`, генератор НЕ завершается с ошибкой: группа ADR остается пустой и секция ADR в сайдбаре и на главной просто не рендерится.
   - Для каждого ADR извлекается YAML frontmatter (`title`, `status`, `scope`, `affects_c4`). Если `title` пуст, используется первый H1-заголовок документа или базовое имя файла без `.md`.
3. **Динамический счетчик разделов:** шаблон `index.html` выводит фактическое количество основных разделов из `len(Docs)` (с корректным склонением "раздел / раздела / разделов") и отдельный счетчик для группы ADR (`len(ADRDocs)`).

## 3. Пайплайн рендера Markdown и переписывания ссылок

### 3.1. Извлечение YAML frontmatter (Fail-safe)

До передачи в Goldmark функция `splitFrontmatter(raw []byte) (meta docFrontmatter, body []byte)`:

1. Проверяет, начинается ли файл с `---\n` или `---\r\n`.
2. Ищет закрывающий разделитель `\n---` (с последующим `\n`, `\r\n` или EOF).
3. Если закрывающий разделитель не найден -- возвращает пустой `meta` и исходный `raw` без падения.
4. Если блок найден, парсит YAML через `yaml.Unmarshal`.
   - При ошибке парсинга YAML логирует предупреждение в `stderr`, возвращает пустой `meta` и удаленный или исходный блок безопасно (без паники и без падения генератора; предпочтительно вернуть `raw` либо очищенный текст без поломки сборки, но с детерминированным поведением: не падать и валидно отрендерить остальной документ).
   - При успешном парсинге вырезает frontmatter из `body`, чтобы он не рендерился как `<hr>` и сырые строки, а `meta.Status`, `meta.Scope`, `meta.AffectsC4` рендерятся в шапке ADR в виде стилизованных бейджей (`data-adr-badges`).

### 3.2. Goldmark + `WithAutoHeadingID()`

Конфигурация Goldmark:

```go
md := goldmark.New(
	goldmark.WithExtensions(extension.GFM, extension.Typographer),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	goldmark.WithRendererOptions(html.WithUnsafe()),
)
```

- Каждый `h1`..`h6` получает детерминированный атрибут `id="..."`.
- Из отрендеренного HTML извлекаются все `<h2>` и `<h3>` с `id` в срез `[]tocItem` (с очисткой вложенных тегов и декодированием HTML-сущностей).

### 3.3. Преобразование GitHub Alerts

После рендера Goldmark функция `transformGitHubAlerts(rendered string) string` находит `<blockquote>`, начинающиеся с `<p>[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)]`:

- Поддерживаются все 5 типов: `NOTE`, `TIP`, `IMPORTANT`, `WARNING`, `CAUTION` (регистронезависимо, с `<br>` или переносом строки после тега).
- Преобразует блок в `<div class="callout callout-<type>" role="note"><div class="callout-title">...</div><div class="callout-body">...</div></div>`.
- Удаляет исходный сырой маркер `[!TYPE]`, сохраняя внутренний Markdown/HTML-контент (списки, код, ссылки).

### 3.4. Обертка таблиц (`overflow-x: auto`)

Функция `wrapTables(rendered string) string` оборачивает каждый верхнеуровневый `<table>...</table>` в `<div class="table-wrap"><table>...</table></div>` с CSS `overflow-x: auto; -webkit-overflow-scrolling: touch;`, предотвращая горизонтальный перелив верстки на узких экранах.

### 3.5. Переписывание ссылок (поддиректории и файлы репозитория)

Каждая ссылка `href="..."` (исключая `http://`, `https://`, `mailto:`, `#anchor`) разрешается относительно директории исходного документа (`filepath.Dir(d.Src)`):

1. Нормализуется путь (`path.Clean`) с сохранением `#fragment`.
2. Если нормализованный путь указывает на известный документ внутри `docs/` (включая `docs/README.md` -> `index.html`, `docs/ROADMAP.md` -> `docs/roadmap.html`, `docs/adr/ADR-0001-...md` -> `docs/adr/ADR-0001-....html`):
   - Вычисляется корректный относительный URL от текущей выходной страницы (`_site/docs/<slug>.html` или `_site/docs/adr/<slug>.html`), чтобы переходы работали как из `docs/*.html` в `docs/adr/*.html`, так и обратно из `docs/adr/*.html` в `docs/*.html` и `index.html`.
3. Если нормализованный путь указывает на существующий или репозиторийный файл вне `docs/` (например, `../openspec/architecture.yaml` -> `openspec/architecture.yaml`, `../scripts/...`, `../cmd/...`, `../internal/...`):
   - Ссылка переписывается в канонический GitHub blob URL: `https://github.com/semyenov/sdd-harness/blob/main/<repo-relative-path><fragment>` (с поддержкой конфигурируемого базового URL через опцию/флаг).
4. Ссылки на статические ассеты (`./assets/...` или `../assets/...`) корректно разрешаются относительно глубины выходного файла (`RootPrefix` = `../` для `docs/*.html` и `../../` для `docs/adr/*.html`).

## 4. Навигация, клиентский поиск и UX (Zero External Dependencies)

### 4.1. Трехколоночный адаптивный макет и мобильное меню (`<= 860px`)

- Десктоп (`> 1180px`): левый сайдбар (`260px`) + основная колонка (`minmax(0, 1fr)`) + правое липкое оглавление TOC (`220px`, показывается если `len(TOC) > 0`).
- Планшет (`861px..1180px`): левый сайдбар + основная колонка; TOC скрыт или свернут.
- Мобильный (`<= 860px`): фиксированная компактная верхняя панель с кнопкой открытия меню (`aria-expanded`, `aria-controls`) и кнопкой поиска; левый сайдбар превращается в сворачиваемую шторку (drawer) с затемнением фона и закрытием по `Esc` или клику вне панели.

### 4.2. Кнопки "Предыдущий / Следующий раздел"

Внизу каждой страницы документа (`main.prose`) рендерится блок `<nav class="doc-pager">` со ссылками на предыдущий и следующий документ в единой сквозной последовательности (`Docs` -> `ADRDocs`). Для первого документа кнопка "Предыдущий" отсутствует, для последнего -- "Следующий".

### 4.3. Клиентский поиск (`Cmd+K` / `/`) и `_site/search-index.json`

Генератор формирует файл `_site/search-index.json` со структурой:

```json
[
  {
    "title": "Архитектура",
    "slug": "architecture",
    "group": "docs",
    "url": "docs/architecture.html",
    "headings": [{"id": "1-topologiya", "text": "1. Топология..."}],
    "excerpt": "Краткий очищенный текст без HTML-тегов..."
  }
]
```

Клиентский поиск (встроенный vanilla JS, 0 внешних библиотек):
- Открывается по `Cmd+K` / `Ctrl+K`, клавише `/` (когда фокус не в `input`/`textarea`) или клику по кнопке поиска в сайдбаре/хедере; закрывается по `Esc` или клику по фону.
- Загружает `RootPrefix + "search-index.json"` лениво при первом открытии с кэшированием в памяти.
- **Пустой запрос:** при пустом/пробельном вводе отображает список разделов по умолчанию (или подсказку) без JS-ошибок и без попыток деления/пустого RegExp.
- **Защита от XSS:** рендер результатов использует либо строгое создание DOM-узлов (`document.createElement` + `.textContent`), либо обязательную функцию `escapeHTML(str)` (`&`, `<`, `>`, `"`, `'`) до любых вставок подсветки `<mark>`; ни один фрагмент `title`, `excerpt`, `heading` или пользовательского запроса не вставляется в DOM как сырой HTML.

### 4.4. Кнопка "Копировать" на блоках `<pre><code>`

Клиентский скрипт на страницах документации находит все `main pre > code` (исключая `.language-mermaid`), оборачивает `<pre>` в контейнер с кнопкой `<button type="button" class="code-copy-btn">Копировать</button>` и копирует `code.textContent` через `navigator.clipboard.writeText(...)` с кратковременным статусом `"Скопировано"`.

### 4.5. Переключатель темы (`Light / Dark / System`) и синхронизация Mermaid

- В сайдбаре размещается переключатель из 3 режимов: `System`, `Light`, `Dark` (хранится в `localStorage.getItem("ctx-docs-theme")`).
- Inline-скрипт в `<head>` (до рендера `<body>`, чтобы избежать вспышки неверной темы) выставляет `data-theme="light" | "dark"` на `<html>` (для `system` удаляет атрибут и использует `@media (prefers-color-scheme: light)`).
- При инициализации и смене темы Mermaid получает актуальный флаг `isDark` (исходный текст диаграмм сохраняется в `data-mermaid-src` до вызова `mermaid.run`, что позволяет перерендерить диаграммы при переключении темы без перезагрузки страницы).

## 5. Обработка ошибок и тестируемость

Для обеспечения автоматического тестирования (`go test -race ./...`) без нарушения запуска `go run ./scripts/gen_pages.go -out _site`:
- Логика генерации может быть вынесена в переиспользуемые функции внутри `scripts/` или `internal/pagesgen` (или тестироваться через отдельный пакет `scripts/pagesgen` + тонкий `scripts/gen_pages.go` с `//go:build ignore`, вызывающий `pagesgen.Generate(cfg)`).
- Важно: `scripts/gen_pages.go` сохраняет `//go:build ignore` (чтобы не конфликтовать с `go test ./...` в корне, если не нужен отдельный пакет), а вся тестируемая логика либо покрывается тестом, запускающим `gen_pages.go` / вызывающим пакет `internal/pagesgen` (при добавлении `internal/pagesgen` нужно обновить `openspec/architecture.yaml` или оставить пакет в `scripts/pagesgen`, чтобы не трогать `internal/` и C4-манифест!).
- **Предпочтительный чистый вариант без изменения `internal/` и `openspec/architecture.yaml`:** разместить тестируемый пакет в `scripts/pagesgen` (со своими `pagesgen.go` и `pagesgen_test.go`, автоматически подхватываемыми `go test -race ./...`) и сделать `scripts/gen_pages.go` тонким `main` (20 строк), вызывающим `pagesgen.Generate(pagesgen.Config{...})`. Это сохраняет 100% совместимость с `go run ./scripts/gen_pages.go -out _site` и гарантирует прохождение всех тестов внутри `make check` (`go vet ./...`, `go test -race ./...`) и `ctx agent arch check --dir .`!

### Поведение на граничных и ошибочных входах

| Сценарий | Ожидаемое поведение |
| --- | --- |
| Файл без YAML frontmatter | Корректный рендер Markdown без бейджей ADR, без ошибок |
| Файл с некорректным/незакрытым YAML frontmatter | Предупреждение в stderr/лог, без падения генератора; тело документа рендерится валидным HTML |
| Отсутствует каталог `docs/adr/` | Генератор успешно создает `_site`, секция ADR пропущена, `len(ADRDocs) == 0` |
| Пустой поисковый запрос в `Cmd+K` | Показывается дефолтный список разделов / подсказка, без JS-исключений |
| Строка с `<img src=x onerror=alert(1)>` в заголовке/теле/запросе поиска | Экранируется как текст (`&lt;img ...&gt;` или `.textContent`), произвольный HTML/JS не исполняется |
| Ссылка на `../openspec/architecture.yaml` | Переписывается в `https://github.com/semyenov/sdd-harness/blob/main/openspec/architecture.yaml` |
| Ссылка на `./adr/ADR-0001-...md` из `docs/*.md` и `../architecture.md` из `docs/adr/*.md` | Переписываются в рабочие относительные HTML-пути (`adr/ADR-0001-....html` и `../architecture.html`) |
