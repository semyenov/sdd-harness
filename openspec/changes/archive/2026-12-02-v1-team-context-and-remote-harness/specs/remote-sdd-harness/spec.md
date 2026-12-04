# Capability: remote-sdd-harness

## ADDED Requirements

### Requirement: Быстрая прослойка хуков только на stdlib и локальный IPC с демоном
Harness SHALL разделяться на долгоживущий демон (`harnessd`, слушающий `/run/harness/harnessd.sock`) и тонкий бинарник `harness-hook`, использующий ТОЛЬКО стандартную библиотеку Go, чтобы каждый вызов хука завершался с минимальной задержкой (<5 ms накладных расходов IPC) и нормализовал полезные нагрузки `pi-go`, `codex` и `agy` в единый канонический контракт.

#### Scenario: Архитектурный тест гарантирует импорты только из stdlib в harness-hook
- **GIVEN** граф зависимостей Go-модуля `cmd/harness-hook`
- **WHEN** `go test` запускает тест контроля зависимостей
- **THEN** любой внешний импорт не из stdlib в `cmd/harness-hook` проваливает тест

#### Scenario: Нативные полезные нагрузки хуков агентов нормализуются идентично
- **GIVEN** эквивалентные полезные нагрузки `PreToolUse` от `pi-go`, `codex` (`snake_case`) и `agy` (`camelCase`), нацеленные на заблокированную команду
- **WHEN** `harness-hook` пересылает каждую полезную нагрузку в `harnessd`
- **THEN** `harnessd` оценивает точно ту же политику, а `harness-hook` возвращает нативный `{"decision":"deny",...}` для `agy` и код выхода `2` с причиной в stderr для `codex` и `pi-go`

### Requirement: Привязка к Worktree и безопасная для песочницы материализация контекста
При `SessionStart` и всякий раз, когда `harnessd` получает `spec.updated` или `context.updated` по SSE, `harnessd` SHALL проверять, что сессия выполняется внутри выделенного `git worktree`, и материализовать `.context/brief.md`, `.context/spec.md` и `.context/materials/` (разбивая Markdown >12 KiB по заголовкам `## `), регистрируя `.context/` в `.git/info/exclude` этого worktree.

#### Scenario: Живое обновление командного контекста обновляет активный worktree без загрязнения Git
- **GIVEN** у разработчика A есть активная сессия агента в `/workspace/worktrees/task-1`
- **WHEN** разработчик B утверждает новое решение в `control-plane`, порождая событие `context.updated`
- **THEN** `harnessd` обновляет `.context/materials/` и `.context/brief.md` внутри `/workspace/worktrees/task-1`, вывод `git status --porcelain` остается чистым, а следующий хук `before_turn` внедряет компактное (<1 KiB) уведомление об обновлении

#### Scenario: Фаза implement отклоняет неутвержденную или отсутствующую спецификацию
- **GIVEN** сессия, настроенная на SDD-фазу `implement` без утвержденных `spec_id` и `spec_sha256`
- **WHEN** запускается `SessionStart` или `before_turn`
- **THEN** `harnessd` блокирует выполнение с явной ошибкой, объясняющей необходимость привязки к утвержденной спецификации

### Requirement: Принуждение фаз SDD и границ политик на PreToolUse
`harnessd` MUST оценивать вызовы `PreToolUse` с использованием правил `cel-go` и проверок границ через `filepath.EvalSymlinks`, чтобы обеспечивать права фаз SDD (`spec`, `implement`, `review`), предотвращать выход путей за пределы worktree и блокировать разрушительные команды или команды чтения учетных данных.

#### Scenario: Фаза spec блокирует правки кода
- **GIVEN** сессия в SDD-фазе `spec`
- **WHEN** агент вызывает запись или редактирование файла `internal/api/server.go`
- **THEN** `PreToolUse` отклоняет вызов инструмента и разрешает запись только внутри `openspec/`, `specs/` или `docs/`

#### Scenario: Фаза implement блокирует скрытые правки замороженной утвержденной спецификации
- **GIVEN** сессия в SDD-фазе `implement`, привязанная к утвержденной спецификации `openspec/specs/auth/spec.md`
- **WHEN** агент пытается изменить `openspec/specs/auth/spec.md` напрямую
- **THEN** `PreToolUse` отклоняет правку и предписывает агенту вместо этого подать предложение `spec_delta`

#### Scenario: Обход пути через символическую ссылку за пределы worktree отклоняется
- **GIVEN** символическая ссылка внутри worktree, указывающая на `/etc/passwd` или другой репозиторий
- **WHEN** агент пытается записать или прочитать файл через эту символическую ссылку
- **THEN** `filepath.EvalSymlinks` обнаруживает выход за корень и `PreToolUse` отклоняет вызов

#### Scenario: Фаза review принуждает к строгому режиму только для чтения
- **GIVEN** сессия в SDD-фазе `review`
- **WHEN** агент вызывает `write`, `edit` или мутирующую команду оболочки
- **THEN** `PreToolUse` отклоняет вызов

### Requirement: Блокировка секретов в промптах на Before-Turn
На `before_turn` (`UserPromptSubmit` в `codex`, `PreInvocation` в `agy`, pre-turn в `pi-go`) `harnessd` MUST сканировать пользовательский промпт с помощью `gitleaks/v8/detect` и срабатывать по принципу fail-closed при наличии секрета.

#### Scenario: Секрет, вставленный в промпт, блокируется до вызова модели
- **GIVEN** активная сессия для `agy` или `codex`
- **WHEN** промпт содержит секретный ключ AWS или приватный PEM-блок
- **THEN** `before_turn` блокирует вызов модели (`terminationBehavior: "terminate"` для `agy`, код выхода `2` для `codex`/`pi-go`) без логирования сырого секрета

### Requirement: Доказательство SHA-256 записи файлов и отредактированный аудит на PostToolUse
На `PostToolUse` `harnessd` SHALL вычислять ограниченный (<=32 MiB) SHA-256 хеш файлов, записанных внутри worktree, с флагом `O_NOFOLLOW`, и ставить в очередь отредактированное событие аудита в `control-plane` (никогда не содержащее сырого содержимого файлов или промптов).

#### Scenario: Успешная правка файла порождает проверяемую запись аудита с SHA-256
- **GIVEN** агент завершает редактирование `internal/harness/policy.go`
- **WHEN** запускается `PostToolUse`
- **THEN** `harnessd` хеширует канонический файл с `O_NOFOLLOW`, записывает `file_path` и `file_sha256` и загружает отредактированное событие аудита в `control-plane`

### Requirement: Детерминированный шлюз верификации Stop и автоматический выключатель
На `Stop` в фазе `implement` `harnessd` MUST проверять фактические `git status` и `git diff` (никогда не полагаясь на заявления модели), убеждаться в отсутствии неподтвержденного дрейфа спецификации, выполнять `.harness/checks.json`, принуждать к продолжению при ошибке вплоть до ограниченного числа попыток и записывать `.context/admission.json` + отправлять `POST /api/v1/admissions` при успешных проверках.

#### Scenario: Падающий модульный тест заставляет агента продолжить и исправить ошибку
- **GIVEN** измененный Go-код в worktree и `.harness/checks.json`, определяющий `go test ./...`
- **WHEN** срабатывает `Stop` и `go test ./...` падает на попытке `1` (ниже лимита автоматического выключателя `3`)
- **THEN** `harnessd` возвращает `continue` (`agy`) или код выхода `2` (`codex`/`pi-go`) с усеченным выводом упавшего теста и увеличивает счетчик повторов хода

#### Scenario: Автоматический выключатель останавливает бесконечный цикл Stop-исправлений
- **GIVEN** `Stop` уже принудительно вызывал продолжение `3` раза в текущем ходе (`stop_retries >= max_stop_retries`)
- **WHEN** `Stop` срабатывает снова с падающими проверками
- **THEN** `harnessd` разрешает завершение с явным статусом `checks_failed_limit_reached`, не записывает успешный `admission.json` и фиксирует неуспешное состояние в `control-plane`

#### Scenario: Успешные проверки создают неизменяемый допуск с привязкой к SHA
- **GIVEN** чистое отслеживаемое состояние или закоммиченная ветка `HEAD = C1`, привязанный утвержденный `spec_sha256 = S1` без дрейфа и все команды `.harness/checks.json` успешно выполнены
- **WHEN** запускается `Stop`
- **THEN** `harnessd` записывает `.context/admission.json`, связывающий `(spec_id, spec_sha256=S1, commit_sha=C1, checks_passed=true)`, и отправляет admission в `control-plane`
