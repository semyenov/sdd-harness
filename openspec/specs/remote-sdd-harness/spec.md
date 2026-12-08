# Capability: remote-sdd-harness

## Requirements

### Requirement: Быстрая обертка хуков только на stdlib и локальный IPC демона
Harness SHALL разделяться на долгоживущий демон (`harnessd`, слушающий `/run/harness/harnessd.sock`) и тонкий бинарный файл `harness-hook`, использующий только стандартную библиотеку Go, чтобы каждый вызов хука завершался с минимальной задержкой (<5 ms накладных расходов IPC) и нормализовал полезные нагрузки `pi-go`, `codex` и `agy` в единый канонический контракт.

#### Scenario: Архитектурный тест проверяет использование только stdlib-импортов в harness-hook
- **GIVEN** граф зависимостей Go-модуля для `cmd/harness-hook`
- **WHEN** `go test` запускает тест контроля зависимостей
- **THEN** любой внешний импорт не из stdlib в `cmd/harness-hook` приводит к провалу теста

#### Scenario: Нативные полезные нагрузки хуков агентов нормализуются идентично
- **GIVEN** эквивалентные полезные нагрузки `PreToolUse` от `pi-go`, `codex` (`snake_case`) и `agy` (`camelCase`), нацеленные на заблокированную команду
- **WHEN** `harness-hook` пересылает каждую полезную нагрузку в `harnessd`
- **THEN** `harnessd` применяет точно ту же политику, а `harness-hook` возвращает нативный `{"decision":"deny",...}` для `agy` и код выхода `2` с причиной в stderr для `codex` и `pi-go`

### Requirement: Привязка worktree и безопасная для песочницы материализация контекста
При `SessionStart`, а также всякий раз, когда `harnessd` получает `spec.updated` или `context.updated` по SSE, `harnessd` SHALL проверять, что сессия выполняется внутри выделенного `git worktree`, материализовать `.context/brief.md`, `.context/spec.md` и `.context/materials/` (разбивая Markdown >12 KiB на шарды по заголовкам `## `) и регистрировать `.context/` в файле `.git/info/exclude` этого worktree.

#### Scenario: Обновление командного контекста в реальном времени обновляет активный worktree без загрязнения Git
- **GIVEN** у разработчика A есть активная сессия агента в `/workspace/worktrees/task-1`
- **WHEN** разработчик B утверждает новое решение в `control-plane`, порождая событие `context.updated`
- **THEN** `harnessd` обновляет `.context/materials/` и `.context/brief.md` внутри `/workspace/worktrees/task-1`, `git status --porcelain` остается чистым, а следующий хук `before_turn` внедряет компактное (<1 KiB) уведомление об обновлении

#### Scenario: Фаза implement отклоняет неутвержденную или отсутствующую спецификацию
- **GIVEN** сессия настроена в SDD-фазе `implement` без утвержденных `spec_id` и `spec_sha256`
- **WHEN** запускается `SessionStart` или `before_turn`
- **THEN** `harnessd` блокирует выполнение с явной ошибкой, объясняющей, что требуется привязка к утвержденной спецификации

### Requirement: Применение политик SDD-фаз и границ на PreToolUse
`harnessd` MUST оценивать вызовы `PreToolUse` с помощью правил `cel-go` и проверок границ через `filepath.EvalSymlinks`, чтобы обеспечивать права доступа SDD-фаз (`spec`, `implement`, `review`), предотвращать выход за пределы worktree и блокировать деструктивные команды или команды чтения учетных данных.

#### Scenario: Фаза spec блокирует редактирование кода
- **GIVEN** сессия находится в SDD-фазе `spec`
- **WHEN** агент вызывает запись или редактирование файла, нацеленное на `internal/api/server.go`
- **THEN** `PreToolUse` отклоняет вызов инструмента и разрешает запись только в `openspec/`, `specs/` или `docs/`

#### Scenario: Фаза implement блокирует негласное редактирование замороженной утвержденной спецификации
- **GIVEN** сессия в SDD-фазе `implement` закреплена за утвержденной `openspec/specs/auth/spec.md`
- **WHEN** агент пытается напрямую изменить `openspec/specs/auth/spec.md`
- **THEN** `PreToolUse` отклоняет правку и предписывает агенту вместо этого оформить предложение spec-delta

#### Scenario: Обход пути по символической ссылке за пределы worktree запрещается
- **GIVEN** символическая ссылка внутри worktree указывает на `/etc/passwd` или другой репозиторий
- **WHEN** агент пытается записать или прочитать данные через эту символическую ссылку
- **THEN** `filepath.EvalSymlinks` обнаруживает выход за корень worktree, и `PreToolUse` отклоняет вызов

#### Scenario: Фаза review строго ограничивает инструменты режимом только чтения
- **GIVEN** сессия находится в SDD-фазе `review`
- **WHEN** агент вызывает `write`, `edit` или изменяющую состояние shell-команду
- **THEN** `PreToolUse` отклоняет вызов

### Requirement: Блокировка секретов в промпте на Before-Turn
На `before_turn` (`UserPromptSubmit` в `codex`, `PreInvocation` в `agy`, pre-turn в `pi-go`) `harnessd` MUST сканировать пользовательский промпт с помощью `gitleaks/v8/detect` и завершаться в режиме fail-closed при обнаружении секрета.

#### Scenario: Вставленный в промпт секрет блокируется до вызова модели
- **GIVEN** активная сессия для `agy` или `codex`
- **WHEN** промпт содержит секретный ключ AWS или приватный PEM-блок
- **THEN** `before_turn` блокирует вызов модели (`terminationBehavior: "terminate"` для `agy`, код выхода `2` для `codex`/`pi-go`) без логирования исходного секрета

### Requirement: Подтверждение SHA-256 записи файлов и редактированный аудит на PostToolUse
На `PostToolUse` `harnessd` SHALL вычислять ограниченный по размеру (<=32 MiB) хеш SHA-256 с флагом `O_NOFOLLOW` для файлов, записанных внутри worktree, и ставить в очередь редактированное событие аудита в `control-plane` (никогда не содержащее исходное содержимое файлов или промпты).

#### Scenario: Успешное редактирование файла формирует проверяемую запись аудита SHA-256
- **GIVEN** агент завершает редактирование `internal/harness/policy.go`
- **WHEN** выполняется `PostToolUse`
- **THEN** `harnessd` хеширует канонический файл с флагом `O_NOFOLLOW`, записывает `file_path` и `file_sha256` и отправляет редактированное событие аудита в `control-plane`

### Requirement: Детерминированный верификационный шлюз Stop и предохранитель
На `Stop` в фазе `implement` `harnessd` MUST проверять фактические `git status` и `git diff` (никогда не полагаясь на заявления модели), убеждаться в отсутствии неучтенного дрейфа спецификации, выполнять `.harness/checks.json`, принудительно продолжать выполнение при сбое в пределах ограниченного числа повторов, а при успешных проверках записывать `.context/admission.json` и отправлять `POST /api/v1/admissions`.

#### Scenario: Провалившийся модульный тест заставляет агента продолжить работу и исправить ошибку
- **GIVEN** измененный Go-код в worktree и `.harness/checks.json`, задающий `go test ./...`
- **WHEN** срабатывает `Stop` и `go test ./...` завершается ошибкой на попытке `1` (ниже лимита предохранителя `3`)
- **THEN** `harnessd` возвращает `continue` (`agy`) или код выхода `2` (`codex`/`pi-go`) с усеченным выводом провалившегося теста и увеличивает счетчик повторов текущего хода

#### Scenario: Предохранитель останавливает бесконечный цикл Stop-исправлений
- **GIVEN** `Stop` уже принудительно инициировал продолжение `3` раза в текущем ходе (`stop_retries >= max_stop_retries`)
- **WHEN** `Stop` срабатывает снова с проваленными проверками
- **THEN** `harnessd` разрешает завершение с явным статусом `checks_failed_limit_reached`, не записывает успешный `admission.json` и фиксирует состояние сбоя в `control-plane`

#### Scenario: Успешные проверки формируют неизменяемый admission, привязанный к SHA
- **GIVEN** чистое отслеживаемое состояние или закоммиченная ветка `HEAD = C1`, закрепленный утвержденный `spec_sha256 = S1` без дрейфа и все команды `.harness/checks.json` пройдены успешно
- **WHEN** выполняется `Stop`
- **THEN** `harnessd` записывает `.context/admission.json` с привязкой `(spec_id, spec_sha256=S1, commit_sha=C1, checks_passed=true)` и отправляет admission в `control-plane`

### Requirement: Надежная локальная очередь редактированного аудита
Демон SHALL сохранять каждое редактированное событие аудита со стабильными идентификаторами продюсера и события на надежном локальном томе состояния до того, как сообщить об успешном аудите, и удерживать его до получения полного совпадающего подтверждения `audit.v1`, идентифицирующего продюсера, пакет и каждый ID события и хеш полезной нагрузки. Он MUST сохранять пакет при общем HTTP-успехе, несовместимых, неполных, поврежденных или несовпадающих подтверждениях и повторять попытку при неизвестном исходе без тихой потери данных. Очередь (spool) SHALL иметь ограниченный доступ и MUST NOT содержать исходные промпты, учетные данные, PII или содержимое файлов.

#### Scenario: Аудит переживает сбой сети и перезапуск
- **GIVEN** событие аудита надежно сохранено в spool, а `control-plane` недоступен
- **WHEN** демон перезапускается и `control-plane` становится доступен
- **THEN** демон повторяет отправку с теми же идентификаторами продюсера и события и удаляет событие только после получения полного совпадающего подтверждения

#### Scenario: Неизвестное или несовместимое подтверждение аудита
- **GIVEN** пакет был принят, но его подтверждение потеряно, или более старый сервер возвращает общий успешный HTTP-ответ
- **WHEN** демон не получает совпадающего подтверждения `audit.v1`
- **THEN** он сохраняет весь пакет и повторяет отправку с теми же ID и полезными нагрузками без тихого понижения гарантий

### Requirement: Семантика хуков при сбое аудита
Перед разрешением действия, требующего пост-аудита, harness MUST надежно сохранить уникально скоррелированный маркер ожидающего действия; если сделать это невозможно, он MUST отклонить действие. Он SHALL атомарно закрывать маркер только после того, как итоговые доказательства аудита или явная сверка надежно сохранены. При запуске он MUST просканировать незакрытые маркеры до приема контролируемых действий или admissions и перейти в режим fail-closed для затронутых сессий либо для всех сессий, если их область действия невозможно определить. Если pre-action хук не может надежно поставить в очередь требуемые доказательства, harness MUST отклонить ожидающее действие. Если post-action хук не может поставить доказательства в очередь, harness MUST сообщить о сбое аудита, не утверждая, что завершенное действие отменено, заблокировать последующие контролируемые действия и успешный admission и потребовать явного восстановления и сверки пробела аудита. Если маркер пробела не удается сохранить, перезапуск MUST оставаться в режиме fail-closed до восстановления оператором.

#### Scenario: Сбой spool перед действием
- **GIVEN** spool переполнен или недоступен для записи перед контролируемым действием
- **WHEN** его pre-action хук требует записи события аудита
- **THEN** хук отклоняет ожидающее действие с явной очищенной от чувствительных данных ошибкой аудита

#### Scenario: Сбой spool после действия
- **GIVEN** действие уже завершилось, а spool недоступен для записи
- **WHEN** его post-action хук не может записать доказательства
- **THEN** harness сообщает, что аудит завершился сбоем, не утверждая, что действие было предотвращено, блокирует дальнейшие контролируемые действия и успешный admission и требует явного восстановления пробела

#### Scenario: Аварийное завершение до пост-аудита
- **GIVEN** pre-action маркер надежно сохранен, и действие могло завершиться
- **WHEN** демон аварийно завершается до того, как post-action хук надежно записал доказательства, и перезапускается
- **THEN** незакрытый маркер блокирует контролируемые действия и admission этой сессии до явной сверки оператором, фиксирующей исход или пробел аудита

#### Scenario: Хранилище маркеров недоступно при запуске
- **GIVEN** хранилище маркеров невозможно прочитать и затронутые сессии невозможно определить
- **WHEN** демон запускается
- **THEN** он блокирует все контролируемые действия и admissions до восстановления хранилища и сверки незакрытых маркеров

### Requirement: Надежный курсор обработки SSE
Демон SHALL обрабатывать события SSE по порядку и сохранять привязанные к `control-plane` эпоху потока и курсор только после того, как обязательные эффекты контекста и дрейфа, включая отложенную работу для недоступных сессий, надежно сохранены. Эффекты MUST быть идемпотентными при повторном воспроизведении. Демон SHALL использовать явный серверный протокол пробелов хранения и сброса потока, а не предполагать непрерывность числовых последовательностей. Сбои сохранения курсора, разбора, упорядочивания, несовместимости протокола и явных пробелов воспроизведения SHALL явно отображаться и MUST NOT молча продвигать курсор. Восстановление SHALL использовать все страницы одного авторизованного снимка `recovery.v1` и его ограниченную аренду (lease), атомарно устанавливать его полное состояние и привязанный к снимку курсор и переходить к воспроизведению, пока аренда действительна. Истекшая или недействительная аренда, смешанный снимок или сбой установки MUST оставлять прежний курсор без продвижения и требовать новой попытки восстановления.

#### Scenario: Аварийное завершение между применением эффектов и сохранением контрольной точки
- **GIVEN** эффекты события надежно сохранены, но контрольная точка курсора еще не записана
- **WHEN** демон перезапускается и переподключается с прежними `Last-Event-ID` и эпохой потока
- **THEN** событие безопасно воспроизводится повторно без потери и дублирования логических эффектов, а курсор продвигается после успешной обработки

#### Scenario: Сбой материализации или записи контрольной точки
- **GIVEN** событие требует обновления контекста или пометки дрейфа
- **WHEN** требуемый эффект или запись курсора завершается ошибкой
- **THEN** демон сообщает о сбое и не продвигается дальше этого события, которое остается доступным для повторной обработки

#### Scenario: Явный пробел воспроизведения или сброс потока
- **GIVEN** сервер возвращает HTTP `409` с `replay_gap` или `stream_reset` для сохраненного курсора
- **WHEN** демон переподключается
- **THEN** он останавливает инкрементальную обработку, сообщает о необходимости восстановления и возобновляет работу только после полной авторитетной ресинхронизации и получения нового курсора, привязанного к снимку

#### Scenario: Истечение аренды восстановления во время пагинации
- **GIVEN** демон загрузил только часть страниц снимка восстановления
- **WHEN** аренда удержания истории истекает до перехода к воспроизведению
- **THEN** демон отбрасывает незавершенную попытку, не продвигает старый курсор и запрашивает новый снимок

#### Scenario: Аварийное завершение во время установки снимка
- **GIVEN** процесс восстановления загрузил все страницы снимка, но установка еще не завершилась надежно
- **WHEN** демон аварийно завершается и перезапускается
- **THEN** он не открывает доступ к частичному снимку и не продвигает курсор, а возобновляет работу только с действительным полным снимком и арендой либо через новое восстановление

#### Scenario: Числовой скачок последовательности
- **GIVEN** корректные возрастающие ID событий имеют числовой пропуск, но сервер подтверждает, что курсор находится в пределах сохраненной истории
- **WHEN** демон обрабатывает воспроизведение
- **THEN** он обрабатывает события по порядку, не рассматривая один лишь числовой пропуск как потерю истории

### Requirement: Живая проверка доступности сокета при автозапуске локального harnessd
При подготовке локального окружения агента с включенным автозапуском `ctx` MUST проверять доступность Unix-сокета подключением (`net.DialTimeout`), а не только наличием файла, чтобы битый сокет после падения демона инициировал перезапуск `harnessd` до срабатывания хуков.

#### Scenario: Битый файл сокета инициирует автоматический перезапуск harnessd
- **GIVEN** на диске существует файл сокета без слушающего процесса `harnessd`
- **WHEN** `ctx` подготавливает локальное окружение агента с `NoAutoStart=false`
- **THEN** `ctx` определяет недоступность сокета, запускает `harnessd` и дожидается приема подключений до возврата команды агента

### Requirement: Цель make agent обеспечивает доступность локального harnessd
При запуске агента через `make agent` в репозитории с локальной конфигурацией хуков (`.agents/hooks.json` или `.codex/hooks.json`) и собранным `./bin/harnessd` цель `make agent` SHALL обеспечивать запуск `harnessd` на целевом сокете перед выполнением CLI агента, тогда как `make agent-status` MUST оставаться строго read-only и не запускать процессы.

#### Scenario: make agent запускает harnessd при наличии хуков и отсутствии сокета
- **GIVEN** в репозитории есть `.agents/hooks.json`, собран `./bin/harnessd`, а `/tmp/sdd-harnessd.sock` не слушает
- **WHEN** разработчик запускает `make agent`
- **THEN** `harnessd` запускается и начинает слушать `/tmp/sdd-harnessd.sock` до запуска агента, а `make agent-status` не запускает сервисы

### Requirement: Сохранение материализованных материалов контекста при смене фазы на той же спецификации
`harness.MaterializeContext` SHALL поддерживать сохранение существующих файлов `.context/materials/` и их индекса `## Materialized Context Files` в `.context/brief.md` при повторной материализации той же спецификации без передачи нового списка материалов.

#### Scenario: Переключение фазы на той же спецификации сохраняет материалы
- **GIVEN** в worktree заполнены `.context/materials/` и их индекс в `.context/brief.md` для `spec_slug="demo"`
- **WHEN** вызывается `MaterializeContext` с `PreserveMaterials=true` и пустым `Materials` для `spec_slug="demo"`
- **THEN** файлы в `.context/materials/` сохраняются на диске, а `.context/brief.md` сохраняет их записи вместо `(none)`

### Requirement: Сохранение существующих MCP-заголовков авторизации при пустых переменных токенов
При перезаписи конфигурации MCP (`WriteWorktreeMCP`) для `agy` или `pigo` с пустыми `cpToken` или `ovAPIKey` система MUST сохранять уже настроенные заголовки `Authorization` и `X-API-Key` для того же URL сервера вместо их удаления.

#### Scenario: Запуск pigo через ctx без переменных токенов сохраняет существующие MCP-заголовки
- **GIVEN** в `.pi-go/config.json` для `sdd-control-plane` задан заголовок `Authorization`, а для `openviking` -- заголовок `X-API-Key`
- **WHEN** `WriteWorktreeMCP` выполняется для `pigo` с пустыми `cpToken` и `ovAPIKey` для тех же URL
- **THEN** оба заголовка `Authorization` и `X-API-Key` сохраняются в `.pi-go/config.json`

### Requirement: Детерминированный SDD-контракт ведения и обязательный вывод данных на SessionStart и BeforeTurn
`harnessd` MUST формировать и инжектировать в модель ограниченный по размеру (<= 1800 байт) блок состояния и инструкций маршрута на `SessionStart` и на `BeforeTurn` при первом ходе сессии или при любом изменении фазы, закрепленной спецификации или активного набора изменений. Блок SHALL содержать worktree, ветку/чистоту Git, фазу SDD, статус закрепленной спецификации, активные изменения OpenSpec, число материалов в `.context/materials/`, рекомендуемый следующий шаг и явное требование выводить пользователю наблюдаемый статус и фактические результаты проверок.

#### Scenario: BeforeTurn инжектирует полный SDD-контракт при отсутствии предшествующего SessionStart или при смене фазы
- **GIVEN** сессия `harnessd` в worktree с активным изменением OpenSpec не получала `SessionStart` (или сменила фазу на диске с `spec` на `implement`)
- **WHEN** поступает событие `before_turn` с валидным промптом без секретов
- **THEN** `harnessd` возвращает `DecisionAllow` и непустой `InjectContext`, содержащий текущую фазу, статус спецификации, рекомендуемый следующий шаг и требование вывода наблюдаемых данных

#### Scenario: Повторный ход без смены состояния инжектирует компактный якорь без раздувания контекста
- **GIVEN** `harnessd` уже передал полный SDD-контракт для текущего отпечатка состояния сессии
- **WHEN** поступает следующий `before_turn` без смены фазы, спецификации, дрейфа или дельты
- **THEN** `harnessd` возвращает компактный однострочный якорь текущей фазы и следующего шага вместо повторного дублирования полного блока

### Requirement: Направляющие сообщения при отказах PreToolUse
Когда `PolicyEngine` отклоняет вызов инструмента на `PreToolUse` из-за нарушения правил фазы SDD (`spec`, `implement`, `review`), причина отказа (`Reason`) SHALL содержать точную корректирующую команду `ctx` или разрешенный шаг возврата на правильный маршрут.

#### Scenario: Попытка изменить код в фазе spec возвращает отказ с командой перехода через ctx
- **GIVEN** сессия находится в фазе `spec`
- **WHEN** агент пытается записать файл в `internal/app.go`
- **THEN** `harnessd` возвращает `DecisionDeny` с причиной, объясняющей ограничение фазы `spec` и указывающей путь через `ctx spec validate` и `ctx worktree phase implement`

### Requirement: Паритет хука before_turn для pi-go
Патч `deploy/docker/patches/pigo-enforcing-hooks.patch`, шаблон `deploy/docker/configs/pigo-config.json` и `WriteWorktreeHooks` для `pigo` SHALL подключать событие `before_turn`, обеспечивая fail-closed блокировку при коде возврата `2` и передачу stdout хука в системный контекст модели при коде возврата `0`.

#### Scenario: Конфигурация хуков worktree для pigo включает before_turn
- **GIVEN** `ctx` записывает конфигурацию хуков worktree для агента `pigo`
- **WHEN** вызывается `WriteWorktreeHooks(workDir, "pigo", hookBin, sockPath)`
- **THEN** `.pi-go/config.json` содержит запись хука `before_turn` с вызовом `harness-hook --agent=pigo --event=before_turn` наряду с `before_tool`, `after_tool` и `turn_complete`

### Requirement: FIFO-корреляция параллельных pre-action маркеров без tool_call_id
`Engine` MUST хранить очередь ожидающих `action_id` по ключу `(session_id, tool_name)`, чтобы несколько параллельных вызовов одного инструмента без `tool_call_id` (например, в `pi-go`) не перезаписывали друг друга и полностью закрывали все маркеры при поступлении соответствующих `post_tool` событий.

#### Scenario: Параллельные вызовы одного инструмента без tool_call_id закрывают все маркеры
- **GIVEN** `Engine` подключен к надежному `AuditSpool` и получает три подряд события `pre_tool` для инструмента `bash` без `tool_call_id`
- **WHEN** затем поступают три события `post_tool` для инструмента `bash` без `tool_call_id`
- **THEN** все три файла маркеров удаляются из `audit_spool/markers/` и последующий перезапуск `AuditSpool` не блокирует сессию

### Requirement: Операторская сверка пробелов аудита через CLI ctx audit
CLI `ctx` SHALL предоставлять команды `ctx audit status` и `ctx audit reconcile`, выполняющие операторскую сверку через `AuditSpool.ReconcileAuditGap`, причем запущенный `harnessd` MUST подхватывать зафиксированную сверку на диске без обязательного перезапуска.

#### Scenario: Оператор снимает fail-closed блокировку сессии командой ctx audit reconcile
- **GIVEN** сессия заблокирована из-за неразрешенного маркера аудита после перезапуска `AuditSpool`
- **WHEN** оператор выполняет `ctx audit reconcile --session <id> --reason "verified" --state-dir <dir>`
- **THEN** в буфер записывается событие `audit.reconcile`, маркер удаляется и запущенный `AuditSpool.CheckGateBlocked(<id>)` снимает блокировку

### Requirement: Приоритет ближайшего .context/session.json для вложенных worktree
При разрешении SDD-сессии `Engine` MUST выбирать ближайший каталог с `.context/session.json` вверх от рабочего каталога (а для `PreToolUse`/`PostToolUse` -- от целевого пути внутри границ `cwd`), чтобы вложенный worktree `.worktrees/<name>` никогда не перехватывался сессией родительского репозитория и корректно применял правила своей фазы.

#### Scenario: Запись в openspec/ вложенного worktree из корня родительского репозитория разрешена в фазе spec
- **GIVEN** родительский репозиторий зарегистрирован в `Engine`, а в `.worktrees/feat-demo` существует `.context/session.json` с `phase="spec"`
- **WHEN** агент с `CWD=<repo>` вызывает `write_file` для `<repo>/.worktrees/feat-demo/openspec/changes/demo/proposal.md`
- **THEN** `Engine` разрешает сессию `.worktrees/feat-demo` и возвращает `DecisionAllow`

#### Scenario: Запись в production-код вложенного worktree в фазе spec по-прежнему отклоняется
- **GIVEN** в `.worktrees/feat-demo` существует `.context/session.json` с `phase="spec"`
- **WHEN** агент с `CWD=<repo>` вызывает `write_file` для `<repo>/.worktrees/feat-demo/internal/app.go`
- **THEN** `Engine` разрешает сессию `.worktrees/feat-demo` и возвращает `DecisionDeny` по правилу фазы `spec`

### Requirement: Обнаружение локального изменения активной спецификации в фазе implement
В фазе `implement`, когда сессия закреплена за локальным изменением OpenSpec (`SpecID == ""`, непустые `SpecSlug` и `SpecSHA256`), `harnessd` MUST сравнивать актуальный SHA-256 файлов `openspec/changes/<slug>/specs/*/spec.md` с закрепленным `SpecSHA256`. При расхождении или ошибке валидации локальной спецификации `BeforeTurn` SHALL внедрять предупреждение `LOCAL SPEC CHANGED` с инструкцией переутвердить и переприкрепить спецификацию через `ctx spec repin`, а `Stop` MUST блокировать выпуск `admission` со статусом `local_spec_changed_blocks_admission`.

#### Scenario: Правка активной спецификации в фазе implement отражается на BeforeTurn и блокирует admission на Stop
- **GIVEN** сессия находится в фазе `implement` с закрепленным локальным изменением `demo` и его исходным `SpecSHA256`
- **WHEN** агент обновляет `openspec/changes/demo/specs/demo/spec.md` вслед за изменением реализации без переприкрепления
- **THEN** `BeforeTurn` внедряет предупреждение `LOCAL SPEC CHANGED` с командой `ctx spec repin`, а `Stop` возвращает статус `local_spec_changed_blocks_admission` и не записывает `admission.json`

#### Scenario: После переприкрепления обновленной спецификации Stop-шлюз снова выпускает admission
- **GIVEN** агент обновил `openspec/changes/demo/specs/demo/spec.md`, а пользователь подтвердил обновление командой `ctx spec repin`
- **WHEN** выполняется `Stop` в фазе `implement` с проходящими проверками
- **THEN** `harnessd` подтверждает совпадение `SpecSHA256` и возвращает статус `admitted`

### Requirement: Закрытие вложенных маркеров аудита и разрешение shell-команд вложенных worktree
При обработке `PostToolUse` без целевого пути в аргументах `Engine` MUST искать соответствующий ожидающий маркер не только в текущей сессии, но и в зарегистрированных вложенных сессиях worktree под `sess.WorktreeRoot`, чтобы клиенты без `path` в `after_tool` не оставляли неразрешенные маркеры. Патч `pi-go` SHALL передавать аргументы инструмента (`args`) вместе с `result` в `after_tool`. При обработке `PreToolUse` для shell-команд вида `cd <nested-wt> && ...` или `git -C <nested-wt> ...` без переходов `..` `Engine` SHALL разрешать сессию указанного вложенного worktree, если в нем существует `.context/session.json`.

#### Scenario: PostToolUse без пути закрывает маркер вложенной сессии worktree
- **GIVEN** `Engine` с `AuditSpool` принял `PreToolUse` для `read` по файлу внутри `.worktrees/feat-demo` из корневого `CWD`
- **WHEN** поступает `PostToolUse` для `read` с корневым `CWD` и пустыми `ToolArgs`
- **THEN** `Engine` находит и закрывает маркер вложенной сессии, и `AuditSpool.UnresolvedMarkers()` становится пустым

#### Scenario: Shell-команда git -C во вложенном worktree оценивается по фазе вложенной сессии
- **GIVEN** корневой репозиторий находится в фазе `spec`, а `.worktrees/feat-demo` находится в фазе `implement`
- **WHEN** агент с `CWD=<repo>` вызывает `bash` с командой `git -C .worktrees/feat-demo commit -m "feat: demo"`
- **THEN** `Engine` разрешает сессию `.worktrees/feat-demo` (`phase=implement`) и возвращает `DecisionAllow`

### Requirement: Запрет обхода человеческого утверждения в PolicyEngine
`PolicyEngine` MUST отклонять shell-команды агента, пытающиеся выполнить операции человеческого утверждения или сверки аудита (`ctx spec approve`, `ctx proposal approve`, `ctx proposal reject`, `ctx audit reconcile`), во всех фазах SDD.

#### Scenario: Попытка агента вызвать ctx spec approve или ctx audit reconcile отклоняется
- **GIVEN** активная сессия агента в любой фазе SDD (`spec`, `implement` или `review`)
- **WHEN** агент вызывает shell-инструмент с командой `ctx spec approve demo --sha abc --rev 1` или `ctx audit reconcile --reason auto`
- **THEN** `PreToolUse` возвращает `DecisionDeny` с явным указанием, что команда требует ручного выполнения оператором

### Requirement: Стартовый обзор связанных worktree и задач в guidance-блоке harnessd
`buildGuidanceBlock` SHALL включать компактную сводку обнаруженных связанных worktree (`git worktree list --porcelain`: ветка, фаза, активное изменение OpenSpec и прогресс задач `done/total`) в пределах общего бюджета `<= 1800` байт, чтобы агент на первом ходе мог сразу показать пользователю активные задачи и бриф.

#### Scenario: SessionStart в корневом репозитории показывает связанный feature worktree и прогресс его задач
- **GIVEN** в репозитории существует связанный worktree `.worktrees/feat-demo` с активным изменением `demo` и `tasks.md` (1 выполненная и 2 открытые задачи)
- **WHEN** срабатывает `SessionStart` в корневом репозитории
- **THEN** `InjectContext` в пределах `<= 1800` байт содержит сводку по связанному worktree `feat/demo`, изменению `demo` и прогрессу задач `1/3`

### Requirement: Детерминированная маршрутизация микрофайла шага навыка sdd-harness
`harnessd` SHALL детерминированно определять текущий микрофайл шага навыка `sdd-harness` (`step-01-brief-and-route.md`, `step-02-spec.md`, `step-03-implement.md`, `step-04-review.md`) по фазе SDD, числу активных изменений, числу открытых задач `tasks.md` и состоянию `LOCAL SPEC CHANGED`, и включать его в `buildGuidanceBlock` (`Skill step: <file>`, в пределах `<= 1800` байт) и в компактный якорь повторного `BeforeTurn` (`step=<file>`).

#### Scenario: Фаза spec с одним активным изменением направляет на step-02-spec.md
- **GIVEN** worktree в фазе `spec` с одним активным изменением в `openspec/changes/`
- **WHEN** `harnessd` формирует `SessionStart` или полный `BeforeTurn`
- **THEN** `InjectContext` (в пределах `<= 1800` байт) содержит `Skill step: step-02-spec.md`

#### Scenario: Фаза implement с открытыми задачами направляет на step-03-implement.md, а при всех закрытых задачах -- на step-04-review.md
- **GIVEN** worktree в фазе `implement` с закрепленным локальным изменением
- **WHEN** в `tasks.md` есть открытые пункты `- [ ]`, а затем все пункты отмечены `- [x]` без `LOCAL SPEC CHANGED`
- **THEN** `harnessd` сначала указывает `Skill step: step-03-implement.md`, а после закрытия всех задач -- `Skill step: step-04-review.md`

#### Scenario: Повторный BeforeTurn включает компактный якорь step=<file>
- **GIVEN** `harnessd` уже выдал полный guidance-блок для текущего состояния сессии
- **WHEN** поступает следующий `BeforeTurn` без смены состояния
- **THEN** компактный однострочный якорь содержит `step=<file>`

### Requirement: Исключение оркестрационных вызовов subagent из fail-closed маркеров и восстановление корреляции после рестарта
`Engine` MUST NOT создавать crash-блокирующий `PendingActionMarker` для чистых оркестрационных инструментов (`subagent`, `invoke_subagent`), сохраняя при этом оценку `PolicyEngine` и надежную запись `AuditEvent` в `AuditSpool`. Для контролируемых инструментов `PendingActionMarker` SHALL сохранять `tool_call_id`, а при поступлении `PostToolUse` после перезапуска `harnessd` (когда in-memory карта очищена) `Engine` и `AuditSpool` SHALL восстанавливать совпадение маркера с диска (по `tool_call_id` или FIFO по `tool_name`), надежно записывать `PostToolUse`, удалять маркер и снимать стартовую блокировку сессии, если для нее не осталось неразрешенных маркеров и не было сбоя записи пост-аудита.

#### Scenario: Оркестрационный вызов subagent записывается в аудит без создания блокирующего маркера
- **GIVEN** `Engine` подключен к `AuditSpool`
- **WHEN** поступает `PreToolUse` для инструмента `subagent` без последующего `PostToolUse`
- **THEN** событие аудита попадает в `AuditSpool`, каталог маркеров остается пустым и перезапуск `AuditSpool` не блокирует сессию

#### Scenario: PostToolUse после перезапуска harnessd закрывает маркер на диске и снимает стартовую блокировку
- **GIVEN** `PreToolUse` для `run_command` с `tool_call_id="call-42"` записал маркер на диск, после чего `AuditSpool` и `Engine` были перезапущены
- **WHEN** до `PostToolUse` приходит новый `PreToolUse`, он отклоняется fail-closed; затем приходит `PostToolUse` для `run_command` с `tool_call_id="call-42"`
- **THEN** `AuditSpool` надежно сохраняет пост-аудит, удаляет маркер `call-42` с диска и автоматически снимает стартовую блокировку сессии

### Requirement: Запрет интерактивных TTY-команд `ctx` для агентов и корректное обновление очищенной сессии
`PolicyEngine` MUST отклонять shell-вызовы агента для интерактивных TTY-команд (`ctx tui`, `ctx go`, `ctx chat`, `ctx start ... --open`). `isOrchestrationTool` SHALL исключать интерактивные UI и мультиагентные оркестрационные инструменты (`subagent`, `invoke_subagent`, `send_message`, `manage_subagents`, `define_subagent`, `ask_question`, `update_steps`, `manage_task`, `schedule`, `run_workflow`) из создания crash-маркеров и из fail-closed блокировки `CheckGateBlocked` на `PreToolUse`, сохраняя их обязательную запись в аудит и оставляя все файловые, shell-инструменты и `Stop` строго fail-closed. `refreshSessionFromDisk` MUST очищать `SpecSlug`, `SpecID`, `SpecSHA256` и `PinnedSpecPath` в памяти `Engine`, когда они очищены в `.context/session.json` на диске.

#### Scenario: Оркестрационные инструменты субагентов не создают crash-маркеры и доступны при блокировке аудита
- **GIVEN** в сессии имеется неразрешенный pre-action маркер аудита, блокирующий сессию fail-closed
- **WHEN** агент вызывает `PreToolUse` для `send_message` или `manage_subagents`, а затем `PreToolUse` для `run_command` или `edit_file`
- **THEN** `send_message` и `manage_subagents` получают `DecisionAllow` без создания новых crash-маркеров на диске и с записью события в `AuditSpool`, тогда как `run_command` и `edit_file` по-прежнему отклоняются с `DecisionDeny` (`audit_unavailable`)

### Requirement: Policy Blocking of Simplified Human Governance and UI Shortcuts
`harnessd` `PolicyEngine` SHALL block agents from invoking the simplified human governance commands (`ctx approve`, `ctx reject`) and human interactive shortcuts (`ctx web`, `ctx start ... -o`).

#### Scenario: Agent attempts ctx approve or ctx reject
- **WHEN** an agent invokes a shell tool with `ctx approve ...` or `ctx reject ...`
- **THEN** `PolicyEngine` SHALL deny the tool call as a human-only governance bypass

#### Scenario: Agent attempts ctx web or ctx start -o
- **WHEN** an agent invokes a shell tool with `ctx web` or `ctx start feat-x -o`
- **THEN** `PolicyEngine` SHALL deny the tool call and direct the agent to use `ctx agent ...`

### Requirement: Codex CLI Native PascalCase hookEventName in Hook Responses
The Codex CLI hook adapter (`internal/adapters/codex`) SHALL emit native Codex PascalCase `hookEventName` values (`SessionStart`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `Stop`) inside `hookSpecificOutput` JSON responses rather than internal snake_case `hookwire` event identifiers.

#### Scenario: Codex SessionStart and UserPromptSubmit context injection
- **WHEN** `codex.FormatResponse` formats an `allow` verdict with `InjectContext` for `EventSessionStart` or `EventBeforeTurn`
- **THEN** stdout SHALL be valid JSON with `hookSpecificOutput.hookEventName` equal to `"SessionStart"` or `"UserPromptSubmit"` respectively and `hookSpecificOutput.additionalContext` set to `InjectContext`

### Requirement: Lightweight Control-Plane Check on Every BeforeTurn with On-Demand Agent Material Pull
`harnessd` SHALL NOT auto-materialize `.context/materials/` via `/api/v1/context/pack` on `SessionStart` or `BeforeTurn`; instead, `BeforeTurn` SHALL perform a lightweight, fast check against `control-plane` metadata (`specs` and `approved proposals`), remaining silent when nothing changed and injecting a concise delta notice only when new or updated specs or approved decisions appear.

#### Scenario: BeforeTurn stays silent when server has no new updates
- **WHEN** `BeforeTurn` polls `OnCheckHubUpdates` and the server snapshot matches the previously seen specs and approved proposals
- **THEN** `harnessd` SHALL allow the turn without adding hub-update noise or materializing `.context/materials/`

#### Scenario: BeforeTurn notifies agent when a new approved decision or updated spec appears
- **WHEN** `BeforeTurn` polls `OnCheckHubUpdates` and detects a newly approved proposal or a newer spec revision on the server
- **THEN** `harnessd` SHALL inject a concise `Team hub updated:` notice directing the agent to pull details via `ctx agent`, and SHALL flag `SPEC DRIFT` if the pinned remote spec SHA changed

#### Scenario: Offline control-plane does not block BeforeTurn
- **WHEN** `OnCheckHubUpdates` returns a network or timeout error on `BeforeTurn`
- **THEN** `harnessd` SHALL still allow the turn using local worktree state

### Requirement: Compact .ctx Worktree State Directory with Legacy Fallback
Local worktree state (`session.json`, `admission.json`, and explicit materialized artifacts) SHALL be written under `.ctx/` and excluded from Git via `.git/info/exclude` and `.gitignore`, while read paths SHALL transparently fall back to legacy `.context/` when `.ctx/` does not yet exist.

#### Scenario: New session binding writes to .ctx/session.json
- **WHEN** `ctxclient.SaveSessionBinding` saves a worktree session
- **THEN** it SHALL write `<worktree>/.ctx/session.json`, exclude `.ctx/` in `.git/info/exclude`, and `harnessd` SHALL resolve it on subsequent hook events

#### Scenario: Existing legacy .context/session.json continues to resolve
- **WHEN** a worktree still contains `.context/session.json` and has no `.ctx/session.json`
- **THEN** `harnessd` and `ctxclient.LoadSessionBinding` SHALL read the legacy `.context/session.json` without failing

### Requirement: Policy Blocking of ctx unlock for AI Agents
`harnessd` `PolicyEngine` SHALL deny shell tool calls invoking `ctx unlock` so agents cannot self-reconcile fail-closed audit markers.

#### Scenario: Agent attempts ctx unlock
- **WHEN** an agent invokes a shell tool with `ctx unlock` or `ctx unlock -y`
- **THEN** `PolicyEngine` SHALL deny the call as a manual operator governance action

### Requirement: Non-Bypassing Unlock Draft Note in AuditSpool
`AuditSpool` SHALL persist optional agent-drafted unlock notes bound to the current unresolved marker IDs and clear them automatically upon operator reconciliation, without weakening fail-closed marker enforcement.

#### Scenario: Saving an unlock note keeps session blocked until operator reconciles
- **WHEN** `AuditSpool.SaveUnlockNote` stores a draft explanation for active markers
- **THEN** `AuditSpool.UnresolvedMarkers` SHALL still report the markers and fail-closed blocking SHALL remain active until `ReconcileAuditGap` is invoked by the operator

### Requirement: Unconditional Availability of Pure ctx agent Commands Without Confirmation
`harnessd` SHALL allow single, unchained `ctx agent ...` shell commands across all SDD phases (`spec`, `implement`, `review`) and even when a session has an unresolved audit marker (without creating new crash markers, while still recording audit events), while strictly rejecting chained or redirected shell commands attempting to smuggle non-agent operations.

#### Scenario: Pure ctx agent command passes in review phase and during audit block
- **WHEN** an agent invokes a shell tool with `ctx agent audit explain "git commit checked"` or `ctx agent brief` while in `phase=review` or while an unresolved pre-action audit marker blocks the session
- **THEN** `harnessd` SHALL allow the command without creating a new pending marker and still enqueue the audit event

#### Scenario: Chained shell command smuggling after ctx agent is still denied
- **WHEN** an agent invokes `ctx agent brief && rm -rf /` or `ctx agent brief && git commit -m hack` in `phase=spec`
- **THEN** `isPureCtxAgentCommand` SHALL return false and `PolicyEngine` SHALL enforce all phase and destructive command blocks

### Requirement: Доставка уведомлений об ответах страниц действий и решений в BeforeTurn через SSE
When `harnessd` receives `action_page.responded` or `workflow.decision_recorded` from the `control-plane` `recovery.v1` SSE stream, `harnessd` SHALL queue a bounded metadata-only notice on active sessions without overwriting unread `PendingDelta` context updates and inject that notice on the next `BeforeTurn` hook invocation.

#### Scenario: Уведомление об ответе на странице доставляется в BeforeTurn без потери PendingDelta
- **GIVEN** активная сессия worktree в `harnessd`, у которой уже есть непрочитанное обновление контекста `PendingDelta`
- **WHEN** через SSE поступает событие `action_page.responded` для страницы `<id>` и затем вызывается `BeforeTurn`
- **THEN** `BeforeTurn` возвращает в `InjectContext` и исходное обновление контекста, и уведомление об ответе по странице `<id>` с подсказкой `ctx agent page get --id <id>`, после чего очищает очередь уведомлений.

### Requirement: Адресная доставка почтовых уведомлений SSE в `harnessd` без пробуждения от обычных реплик
When `harnessd` receives `task_message.posted` or `action_page.responded` events from the `recovery.v1` SSE stream, it SHALL route `BeforeTurn` notices only to local sessions whose `ActorID` matches the event's addressed actor(s) (falling back to broadcast only when no actor targeting metadata is present), and SHALL NOT inject wakeup notices for plain `reply` messages to unrelated agents.

#### Scenario: Адресное уведомление доставляется только адресату, а обычная reply не будит чужого агента
- **GIVEN** в `harnessd` зарегистрированы две локальные сессии: `dev-1` и `dev-2`
- **WHEN** приходит событие `task_message.posted` с `kind=question` для `recipient_actor_id=dev-1`, затем событие `task_message.posted` с `kind=reply` от `dev-1` для `dev-2`, и затем `action_page.responded` по странице, созданной `dev-1`
- **THEN** `dev-1` получает уведомление о вопросе и об ответе на свою страницу, `dev-2` не получает чужие уведомления и не получает пробуждающее уведомление от обычной `reply`, а сами уведомления содержат только метаданные без сырого текста переписки.

### Requirement: Harnessd MUST Auto-Resolve Single Active Nested Worktree Across Lifecycle Hooks
Когда агент работает из корневого репозитория в холостом состоянии (`phase=spec`, `spec_slug=""`) и в `.worktrees/` присутствует ровно один worktree с файлом сессии `.ctx/session.json` (или `.context/session.json`), находящийся в активной фазе `implement` или `review` с привязанной спецификацией, `harnessd` MUST автоматически резолвить `SessionStart`, `BeforeTurn` и `Stop` на этот worktree (при `phase=spec` корень продолжает показывать сводку `Linked worktrees/tasks`).

#### Scenario: Single active nested worktree is resolved on BeforeTurn and Stop
- **GIVEN** корневой репозиторий находится в `phase=spec` без спецификации, а в `.worktrees/feat-demo/` существует единственный активный worktree в `phase=implement` с утвержденной спецификацией
- **WHEN** `harnessd` обрабатывает `SessionStart`, `BeforeTurn` или `Stop` с `CWD`, равным корню репозитория
- **THEN** движок использует сессию `.worktrees/feat-demo/` (выводит ее фазу, спецификацию и запускает ее проверки на `Stop`)

#### Scenario: Multiple active nested worktrees remain ambiguous and do not hijack root
- **GIVEN** в `.worktrees/` присутствуют два активных worktree с файлами сессий
- **WHEN** `harnessd` обрабатывает `BeforeTurn` с `CWD`, равным корню репозитория
- **THEN** движок оставляет корневую сессию без самовольного переключения на случайный worktree

### Requirement: Harnessd MUST Resolve Real ActorID From Control Plane
При запуске `harnessd` с заданными `ControlPlaneURL` и `Token` (и отсутствующим либо дефолтным `ActorID` равным `"agent-host"`) демон MUST запрашивать реальный `actor_id` через `GET /api/v1/me` и подставлять его вместо placeholder-значений (`dev`, `agent-host`, `unknown`), чтобы целевые SSE-уведомления доставлялись в `BeforeTurn`.

#### Scenario: SSE notice reaches session with resolved real actor ID
- **GIVEN** `control-plane` возвращает `actor.id = "dev-1"` на `GET /api/v1/me`, а локальный `.ctx/session.json` содержит placeholder `actor_id = "dev"`
- **WHEN** `harnessd` получает целевое SSE-уведомление для `dev-1`
- **THEN** `BroadcastNoticeForActors` доставляет уведомление в `PendingNotices` активной сессии

### Requirement: OpenSpec Archive MUST Perform Structural Delta Merge Into Baseline Specs
Функция `ArchiveChange` (`mergeDeltaIntoBaseline`) MUST выполнять структурное слияние секций `## ADDED Requirements`, `## MODIFIED Requirements` и `## REMOVED Requirements` по имени блока `### Requirement: <name>` в единую секцию `## Requirements` базового файла `openspec/specs/<cap>/spec.md`, не оставляя сырых delta-заголовков и дубликатов.

#### Scenario: MODIFIED replaces and REMOVED deletes existing baseline requirement
- **GIVEN** базовая спецификация `openspec/specs/demo/spec.md` содержит `### Requirement: Alpha` и `### Requirement: Beta`
- **WHEN** архивируется изменение с `## MODIFIED Requirements` для `Alpha`, `## REMOVED Requirements` для `Beta` и `## ADDED Requirements` для `Gamma`
- **THEN** итоговый `openspec/specs/demo/spec.md` содержит ровно одну секцию `## Requirements` с обновленным `Alpha` и новым `Gamma`, без `Beta` и без заголовков `## ADDED/MODIFIED/REMOVED Requirements`

### Requirement: SessionBinding MUST Persist Server TaskID and Local Drift Detection MUST Work Alongside SpecID
Файл локальной сессии `.ctx/session.json` (`harness.SessionBinding`) MUST сохранять `task_id` серверной задачи `control-plane`, а детектор локальных изменений `detectLocalSpecChange` MUST проверять `openspec/changes/<SpecSlug>/specs/*/spec.md` всегда при непустом `SpecSlug`, даже если одновременно задан `SpecID`.

#### Scenario: Local spec drift is detected even when SpecID is also set
- **GIVEN** worktree в `phase=implement` имеет и `SpecSlug="demo"`, и `SpecID="spec-1"` с закрепленным `SpecSHA256`
- **WHEN** локальный файл `openspec/changes/demo/specs/team-context-hub/spec.md` изменяется
- **THEN** `harnessd` фиксирует `LOCAL SPEC CHANGED` без взаимного исключения между `SpecID` и `SpecSlug`

### Requirement: Harnessd Guidance MUST Use Canonical DeriveSkillStep and Agent-Safe CLI Hints
`harnessd` и `ctxclient` MUST использовать единую функцию `harness.DeriveSkillStep` для маршрутизации шагов навыка, а подсказки `Next step:` и список `CLI (ctx agent):` в `harnessd` MUST рекомендовать только команды `ctx agent ...` (включая `mail`).

#### Scenario: Guidance lists mail and recommends ctx agent commands
- **GIVEN** worktree находится в `phase=spec` с активным изменением `demo`
- **WHEN** `harnessd` формирует guidance-блок на `BeforeTurn`
- **THEN** подсказка содержит `ctx agent spec validate`, `ctx agent phase implement` и подкоманду `mail` в списке `CLI (ctx agent):`

### Requirement: Неблокирующий Push-Wakeup клиентов из `harnessd` по событиям SSE (`WakeRouter` + `WakeDriver`)
When `harnessd` receives `action_page.responded`, `task_message.posted` (`question` or `handoff`), or `workflow.decision_recorded` over `recovery.v1` SSE, `harnessd` SHALL match active local sessions by `(actor_id, task_id)` (using hook-captured `AgentKind` and `SessionID`/`ConversationID`), deduplicate by `(target, event.Seq)`, rate-limit per session, and asynchronously invoke a configured `WakeDriver` (`AgyHTTPWakeDriver`, opt-in `CodexResumeWakeDriver` via `os/exec` without shell interpolation, or opt-in `CommandWakeDriver`) using a strictly metadata-only `WakeSignal` without blocking SSE cursor commits.

#### Scenario: Пробуждение agy-сессии без PII с дедупликацией по event.Seq
- **GIVEN** в `harnessd` зарегистрирована сессия `AgentAgy` с `SessionID="conv-123"` и `ActorID="dev-1"`, и настроен `AgyHTTPWakeDriver` на loopback endpoint
- **WHEN** приходит событие `action_page.responded` (`seq=42`, `created_by="dev-1"`, `selected_ids=["A"]`), а затем при переподключении SSE приходит повтор того же `seq=42`
- **THEN** `AgyHTTPWakeDriver` вызывается ровно один раз с метаданными `event_seq=42`, `entity_id`, `selected_ids=["A"]` и без сырых комментариев или токенов, а курсор `recovery.v1` продвигается независимо от доступности драйвера.

#### Scenario: Opt-in пробуждение idle-сессии Codex через `codex exec resume`
- **GIVEN** в `harnessd` включен `CodexResumeWakeDriver` и активна idle-сессия `AgentCodex` (`IsBusy=false`, `SessionID="codex-sess-7"`)
- **WHEN** приходит событие `action_page.responded` для этого актора
- **THEN** драйвер запускает настроенный бинарник `codex` с явным срезом аргументов `["exec", "resume", "codex-sess-7", <hint>]` в каталоге worktree без shell-интерполяции; если сессия занята (`IsBusy=true`), повторный `exec resume` не запускается и уведомление доставляется штатно через `PendingNotices` на следующем `BeforeTurn`.

### Requirement: Защита от воскрешения удаленных worktree при синхронизации SSE в `harnessd`
When `harnessd` processes `EventSpecUpdated` or `EventContextUpdated` in `ApplyEventEffectsDurably`, `harnessd` SHALL verify that each cached `SessionBinding.WorktreeRoot` still exists as an active worktree (`.git` or `.ctx/session.json` present) before calling `MaterializeContext`, and SHALL evict deleted worktrees from `Engine` without recreating `.ctx/` directories on disk.

#### Scenario: Удаленный worktree не воскрешается после `POST /api/v1/sources/sync`
- **GIVEN** в памяти `harnessd` зарегистрирована сессия для `.worktrees/feat-old`, а сам каталог worktree удален с диска после `ctx agent finish --cleanup`
- **WHEN** приходит SSE-событие `EventContextUpdated`
- **THEN** `harnessd` удаляет сессию из памяти (`EvictSession`), не вызывает `MaterializeContext` и каталог `.worktrees/feat-old/.ctx/` не создается повторно.

### Requirement: Прицельное пробуждение и уведомление конкретной сессии агента при параллельной работе
When `action_page.responded` includes metadata `created_by_session`, `harnessd` SHALL match registered sessions by exact session identifier (`SessionID`, `AgentConversationID`, or `LastHookSessionID`) inside `FindWakeTargets` and `BroadcastNoticeForActors`, routing both wakeups and `PendingNotices` exclusively to the matching session when present, and falling back to `(actor_id, task_id)` only when no exact session match exists.

#### Scenario: Ответ на страницу одной из параллельных сессий будит только эту сессию
- **GIVEN** в `harnessd` одновременно зарегистрированы две параллельные сессии одного актора `dev-1`: `sess-1` (задача `T1`) и `sess-2` (задача `T2`)
- **WHEN** приходит событие `action_page.responded` с `created_by=dev-1` и `created_by_session=sess-2`
- **THEN** `harnessd` отправляет wakeup и добавляет `PendingNotice` исключительно в `sess-2`, не пробуждая и не засоряя `sess-1`.

### Requirement: Мульти-worktree маршрутизация, in-memory защита от lease-конфликта и асинхронный fail-open heartbeat в harnessd
When multiple active worktrees exist under `.worktrees/`, `harnessd` SHALL route `SessionStart`, `BeforeTurn`, and `Stop` by matching `req.SessionID` against registered sessions without allowing another session to overwrite an active worktree owner, SHALL deny mutating `PreToolUse` calls (`isWriteTool` or mutating shell excluding pure `ctx agent ...`) with `status=lease_conflict` strictly from in-memory local/cached remote lease state when another active session holds the worktree, and SHALL synchronize heartbeats and remote leases asynchronously in a fail-open background `leaseLoop` without adding synchronous network latency to hooks.

#### Scenario: Второй параллельный агент блокируется при попытке мутации чужого занятого worktree
- **GIVEN** в одном репозитории одновременно открыты два worktree (`feat-a` занят `agy`/`sess-a` и `feat-b` занят `codex`/`sess-b`)
- **WHEN** `codex`/`sess-b` запускает `BeforeTurn` из корня репозитория (маршрутизируется в свой `feat-b`), а затем пытается выполнить `edit_file` внутри `feat-a` либо выполнить `ctx agent lease takeover --dir feat-a`
- **THEN** `BeforeTurn` маршрутизируется в `feat-b` без захвата `feat-a`, `edit_file` в `feat-a` отклоняется с `DecisionDeny` (`status=lease_conflict`) без сетевых вызовов в хуке, а чистая команда `ctx agent lease takeover` разрешается.

### Requirement: Цикл совместного редактирования с человеком (Human Co-Editing Loop) в harnessd
`harnessd` MUST отслеживать SHA-256 файлов, записанных агентом на `PostToolUse` (`AgentWrittenHashes`), и на `SessionStart` / `BeforeTurn` сравнивать текущее состояние измененных файлов worktree (`ObservedFileHashes`), чтобы отличать правки агента от ручных правок человека в редакторе, инжектировать отдельное уведомление `HUMAN EDITS DETECTED: <files>` (не путая с `LOCAL SPEC CHANGED` или `SPEC DRIFT`) и не дублировать уведомление на следующих ходах при отсутствии новых правок человека.

#### Scenario: Различение правок агента и ручных правок человека без ложных повторов
- GIVEN агент в `phase=implement` записал файл `internal/app.go` и `harnessd` зафиксировал его SHA-256 на `PostToolUse`
- WHEN происходит следующий `BeforeTurn` без внешних изменений, а затем человек вручную изменяет `internal/app.go` и создает/правит `docs/note.md` в редакторе
- THEN на первом `BeforeTurn` уведомление `HUMAN EDITS DETECTED` отсутствует; на `BeforeTurn` после ручных правок в `InjectContext` появляется `HUMAN EDITS DETECTED` с перечислением измененных человеком файлов (`internal/app.go`, `docs/note.md`); на последующем `BeforeTurn` без новых правок человека уведомление не повторяется

### Requirement: Локальное неблокирующее L0 уведомление о продвижении main для соседних worktree
`harnessd` MUST отслеживать локальный SHA основной ветки (`main`/`master`) для активных feature-worktree без запуска тяжелых подпроцессов и при ее продвижении инжектировать однократное неблокирующее L0-уведомление `L0 MAIN ADVANCED` на следующем `BeforeTurn`.

#### Scenario: Уведомление feature-worktree при продвижении ветки main
- GIVEN активный feature-worktree `feat/wave-b` уже наблюдал базовый коммит ветки `main` на предыдущем ходе
- WHEN в репозитории ветка `main` продвигается на новый коммит (например, после слияния параллельной волны)
- THEN следующий `BeforeTurn` в `feat/wave-b` инжектирует неблокирующее уведомление `L0 MAIN ADVANCED` с рекомендацией проверить конфликты через `ctx agent brief --dir .` и не повторяет его до следующего продвижения `main`

### Requirement: Обработка SSE-событий handoff, consult и draft_answer в harnessd
The system SHALL subscribe `harnessd` to metadata-only `task_handoff_updated` and extended `task_message_posted` (`consult`, `draft_answer`) SSE events, format concise non-sensitive notices without leaking raw message bodies, and trigger targeted wakeup (`dispatchWake`) for the recipient actor or session.

#### Scenario: harnessd доставляет компактное уведомление и пробуждает целевого участника при handoff и consult
- **GIVEN** запущен `harnessd` с подключенным SSE-потоком и зарегистрированной сессией целевого участника
- **WHEN** приходит SSE-событие `task_handoff_updated` (`status=open`) или `task_message_posted` (`kind=consult`, `hop_count=1`)
- **THEN** `harnessd` формирует метаданное уведомление (`HANDOFF` или `CONSULT (hop 1/2)`) без сырого текста тела и вызывает `dispatchWake` для целевого получателя

### Requirement: Парсинг и валидация DAG параллельных волн (owned_paths и depends_on) в OpenSpec
The system SHALL parse optional YAML frontmatter (`wave`, `owned_paths`, `depends_on`) in `openspec/changes/<slug>/proposal.md`, validate path hygiene and reject self-dependencies and dependency cycles during `openspec` validation, and compute independent-wave `owned_paths` overlaps and `blocked_by` readiness across active and archived changes.

#### Scenario: Анализатор волн выявляет пересечение owned_paths и блокирует циклические зависимости
- **GIVEN** в `openspec/changes/` одновременно активны изменения `wave-a` (`owned_paths: ["internal/api/"]`) и `wave-b` (`owned_paths: ["internal/api/handoffs.go"]`) без взаимной зависимости, а также тестовый набор с циклом `wave-x -> wave-y -> wave-x`
- **WHEN** выполняются `AnalyzeActiveWaves` и `ValidateAllActive`
- **THEN** `AnalyzeActiveWaves` сообщает о пересечении путей между `wave-a` и `wave-b` и учитывает архивные зависимости как выполненные, а `ValidateAllActive` отклоняет циклические зависимости с явным путем цикла

### Requirement: Изоляция сессии и маркеров аудита для shell-команд во вложенных worktree
`harnessd` `Engine` SHALL привязывать shell-вызовы (`PreToolUse`/`PostToolUse`) к вложенной сессии `.worktrees/<name>`, если команда однозначно ссылается ровно на один каталог `.worktrees/<name>` (включая многострочные команды с переменными/переходом `cd` и флаги `--dir`) без сегментов `..`. Если команда содержит `..` или упоминает два разных вложенных worktree, `extractNestedWorktreeFromShell` MUST возвращать пустой результат без угадывания целевой сессии.

#### Scenario: Многострочная shell-команда субагента привязывается к вложенному worktree
- **GIVEN** корневой репозиторий в `phase=spec` и вложенный worktree `.worktrees/feat-demo` с собственной `.ctx/session.json` в `phase=implement`
- **WHEN** агент вызывает shell-инструмент с многострочной командой, задающей переменную пути `.worktrees/feat-demo` и выполняющей `go test`, либо с флагом `--dir /repo/.worktrees/feat-demo`
- **THEN** `Engine` разрешает вызов в сессию `.worktrees/feat-demo`, а не в корневую сессию репозитория

#### Scenario: Неоднозначная shell-команда с двумя worktree не угадывает целевую сессию
- **GIVEN** два вложенных worktree `.worktrees/feat-a` и `.worktrees/feat-b`
- **WHEN** shell-команда упоминает оба пути `.worktrees/feat-a` и `.worktrees/feat-b`
- **THEN** `extractNestedWorktreeFromShell` возвращает пустой путь и не переключает сессию на произвольный worktree

### Requirement: Policy Blocking of `ctx apply` for AI Agents
`harnessd` `PolicyEngine` SHALL deny shell tool calls invoking `ctx apply` so AI agents cannot autonomously rebuild host binaries, restart `harnessd`, or reload local Docker services.

#### Scenario: Агент пытается выполнить `ctx apply`
- **WHEN** агент вызывает shell-инструмент с `ctx apply` или `./bin/ctx apply --force`
- **THEN** `PolicyEngine` отклоняет вызов (`DecisionDeny`) как ручную операторскую операцию хоста

### Requirement: Изоляция read-only инструментов и read-only shell-команд от crash-блокирующих маркеров аудита
`harnessd` `Engine` MUST NOT создавать crash-блокирующий `PendingActionMarker` на диске для строго read-only инструментов (`read_file`, `view_file`, `list_dir`, `find_by_name`, `grep_search`, `grep`, `glob`, `list_resources`, `read_resource` и read-only MCP-инструментов) и для консервативно классифицированных read-only shell-команд без перенаправлений вывода, подстановок команд и мутирующих флагов (включая `docker ps|images|logs|inspect`, `git status|diff|log|show|rev-parse|merge-tree|worktree list`, `ls`, `cat`, `head`, `tail`, `grep`, `rg`, `find` без `-delete`/`-exec`, `wc`, `stat`). Для таких read-only вызовов `Engine` SHALL продолжать выполнять полную оценку `PolicyEngine` и надежную запись `AuditEvent` в `AuditSpool` на `PreToolUse` и `PostToolUse`. Все мутирующие файловые/shell-вызовы и любые неклассифицированные shell-команды MUST сохранять создание и проверку `PendingActionMarker` в режиме fail-closed.

#### Scenario: Отмена или сбой read-only вызова не создает блокирующий маркер аудита
- **GIVEN** `Engine` подключен к `AuditSpool`
- **WHEN** поступают разрешенные `PreToolUse` для `read_file` (внутри worktree или для разрешенного файла схемы MCP вне worktree) и `run_command` с `docker ps` и `git status`, после чего `PostToolUse` не приходит и `AuditSpool` перезапускается
- **THEN** события аудита записаны в `AuditSpool`, каталог `markers/` остается пустым и сессия не блокируется ошибкой `unresolved pre-action audit marker`

#### Scenario: Мутирующие и неклассифицированные shell-команды сохраняют fail-closed маркеры аудита
- **GIVEN** `Engine` подключен к `AuditSpool`
- **WHEN** поступает разрешенный `PreToolUse` для `edit_file`, `run_command` с `go test ./...`, `docker ps > out.txt` или `echo $(id)` без последующего `PostToolUse`, после чего `AuditSpool` перезапускается
- **THEN** на диске присутствует неразрешенный `PendingActionMarker` и последующий контролируемый `PreToolUse` отклоняется с `DecisionDeny` (`status=audit_unavailable`)

### Requirement: Автозахват освобожденного worktree lease на мутирующем PreToolUse
When a worktree has no active local owner (for example, immediately after a claim-ready `ctx agent lease takeover` or `lease release`), `harnessd` `Engine` SHALL allow a mutating `PreToolUse` from a valid agent session (`req.Agent` and `req.SessionID`) and SHALL immediately bind local ownership (`LastAgentKind`, `LastHookSessionID`, `LeaseReleased=false`, `IsBusy=true`) to that calling session and signal `OnLeaseDirty` so subsequent heartbeats propagate the real session ID to `control-plane` and protect the worktree from concurrent sessions.

#### Scenario: Вызывающая агентская сессия закрепляет lease на первом мутирующем вызове без самоблокировки
- **GIVEN** локальный владелец worktree очищен после `ctx agent lease takeover` без `SDD_SESSION_ID`
- **WHEN** сессия `agy`/`sess-real-1` выполняет `PreToolUse` для `edit_file`, а затем параллельная сессия `codex`/`sess-other-2` пытается выполнить `edit_file` в том же worktree
- **THEN** вызов `agy`/`sess-real-1` получает `DecisionAllow` и становится владельцем worktree, а вызов `codex`/`sess-other-2` отклоняется с `DecisionDeny` (`status=lease_conflict`)

### Requirement: Точечное разрешение правки конфликтующих файлов при активном MERGE_HEAD в не-main worktree
When a worktree is on a non-`main`/`master` branch, its SDD phase is not `review`, and Git `MERGE_HEAD` is active in that worktree, `harnessd` `PolicyEngine` SHALL allow write tools (`isWriteTool`) strictly for paths currently listed as unmerged conflict files in Git (`MergeConflictPaths`), while continuing to enforce worktree path boundaries, sensitive-file blocks, and normal SDD phase rules for all non-conflicting files. In `main`/`master` worktrees or in `phase=review`, `MERGE_HEAD` MUST NOT relax any write restrictions.

#### Scenario: Разрешение правки только unmerged-файла в feat-worktree после архивации в phase=spec
- **GIVEN** worktree на ветке `feat/demo` находится в `phase=spec` (после архивации изменения) и имеет активный `MERGE_HEAD` с конфликтом в файле `internal/app.go`
- **WHEN** агент вызывает `edit_file` для `internal/app.go`, а затем `edit_file` для неконфликтующего `internal/other.go`
- **THEN** `edit_file` для `internal/app.go` получает `DecisionAllow`, а `edit_file` для `internal/other.go` отклоняется с `DecisionDeny` правилом `spec-only-spec-paths`

#### Scenario: Ветка main и фаза review никогда не ослабляют запрет записи при MERGE_HEAD
- **GIVEN** worktree находится на ветке `main` (либо в `phase=review` на ветке `feat/demo`) и содержит активный `MERGE_HEAD` с unmerged-файлом `internal/app.go`
- **WHEN** агент вызывает `edit_file` для `internal/app.go`
- **THEN** `PolicyEngine` отклоняет вызов с `DecisionDeny`

### Requirement: Семантический 3-way merge базовых спецификаций OpenSpec по блокам требований
`internal/openspec` SHALL provide deterministic 3-way semantic merging (`MergeBaselineSpec3Way`) for `openspec/specs/<capability>/spec.md` keyed by normalized `### Requirement:` headings. Independent `ADDED` requirements from both branches, non-overlapping `MODIFIED`/`REMOVED` requirements, and identical concurrent additions SHALL merge cleanly into canonical baseline format passing `ValidateSpecMarkdown`. Conflicting modifications to the same `### Requirement:`, modify-vs-remove conflicts on the same requirement, or divergent heading/preamble edits MUST fail closed by returning `Clean=false` with the exact conflicting requirement titles.

#### Scenario: Независимые ADDED требования из двух параллельных веток объединяются без конфликта
- **GIVEN** общая база `openspec/specs/tui-cli/spec.md` содержит `### Requirement: Base Req`, ветка `ours` добавила `### Requirement: Feature A`, а ветка `theirs` добавила `### Requirement: Feature B`
- **WHEN** вызывается `MergeBaselineSpec3Way(base, ours, theirs, "tui-cli")`
- **THEN** возвращается `Clean=true` и канонический документ, содержащий `Base Req`, `Feature A` и `Feature B`, проходящий `ValidateSpecMarkdown`

#### Scenario: Конфликтующие правки одного и того же требования останавливаются fail-closed
- **GIVEN** обе ветки `ours` и `theirs` по-разному изменили текст требования `### Requirement: Shared Req` относительно `base`
- **WHEN** вызывается `MergeBaselineSpec3Way(base, ours, theirs, "tui-cli")`
- **THEN** возвращается `Clean=false` и список конфликтов содержит `Shared Req`

### Requirement: Актуальный список подкоманд `ctx agent` и чекпоинтов в inline-контракте `harnessd`
When `harnessd` builds the `SessionStart` or full `BeforeTurn` guidance block (`buildGuidanceBlock`), it SHALL remain strictly within `<= 1800` bytes and SHALL list the current `ctx agent` command surface (`brief`, `start`, `phase`, `task (checklist)`, `team-task`, `log (note)`, `propose`, `checkpoint`, `page`, `mail`, `spec`, `pack`, `search`, `proposal`, `check`, `diff`, `wave`, `finish`, `sync`, `lease`, `handoff`, `maintainers`, `audit`) together with concise reminders to record L0 progress via `ctx agent log`, share discoveries via `ctx agent propose`, and publish full-document checkpoints via `ctx agent checkpoint create`.

#### Scenario: `buildGuidanceBlock` включает новые подкоманды `ctx agent` и соблюдает лимит 1800 байт
- **GIVEN** сессия `harnessd` в worktree с активным изменением OpenSpec
- **WHEN** поступает первый `before_turn` (или `SessionStart`)
- **THEN** `InjectContext` содержит `log (note)`, `propose`, `checkpoint`, `checklist`, `wave`, рекомендацию использовать `ctx agent checkpoint create` и имеет длину `<= 1800` байт, а повторный ход без смены состояния по-прежнему возвращает компактный однострочный якорь без `CLI (ctx agent):`.

### Requirement: Кросс-worktree защита от параллельного редактирования одного файла (`file_overlap_conflict`) и peer-to-peer координация в `harnessd`
`harnessd` `Engine` SHALL maintain an in-memory map of touched relative file paths and peer metadata (`task_id`, `agent_kind`, `session_id`) per active feature worktree (updated immediately on write `PostToolUse` and refreshed asynchronously from git state in the background lease loop without adding I/O to the hot `PreToolUse` path). When an agent invokes a write tool (`PreToolUse`) targeting a repository file `relPath` (excluding isolated per-change paths under `openspec/changes/`, `.ctx/`, `.context/`, `.agents/`, `.codex/`, `.pi-go/`) that is already touched by another active feature worktree of the same repository, `Engine` SHALL deny the call with `status="file_overlap_conflict"` and a sanitized reason naming the conflicting logical `worktree_key` without leaking host filesystem paths; when the peer worktree has a bound `task_id`, the denial reason SHALL include the peer `task_id` and a `ctx agent mail send --task-id <peer_task_id> --kind consult` coordination hint. Furthermore, `SessionStart`/`BeforeTurn` guidance (`Linked worktrees/tasks:`) SHALL compactly surface peer `task_id` and up to 3 in-memory touched files per linked feature worktree within the 1800-byte guidance budget.

#### Scenario: Вторая сессия блокируется при попытке редактировать файл соседа и получает команду связи по `task_id`
- **GIVEN** в одном репозитории активны два связанных worktree `.worktrees/feat-a` (привязанный к `task_id`) и `.worktrees/feat-b` в `phase=implement`, и в `.worktrees/feat-a` уже изменен `internal/api/inbox_page.go`
- **WHEN** агент в `.worktrees/feat-b` вызывает `PreToolUse` `edit_file` для `internal/api/inbox_page.go`, а затем для непересекающегося `internal/api/team_page.go` и `openspec/changes/b/tasks.md`
- **THEN** редактирование `internal/api/inbox_page.go` отклоняется с `DecisionDeny` (`status="file_overlap_conflict"`) с указанием логического ключа `feat/a`, `task_id` соседа и команды `ctx agent mail send --task-id <peer_task_id> --kind consult` без утечки абсолютного пути хоста, а редактирование `internal/api/team_page.go` и `openspec/changes/b/tasks.md` разрешается (`DecisionAllow`)

#### Scenario: Очистка блокировки после удаления или очистки первого worktree и показ файлов соседа в `Linked worktrees/tasks`
- **GIVEN** `.worktrees/feat-a` ранее изменил `internal/api/inbox_page.go`
- **WHEN** выполняется фоновое обновление `RefreshTouchedFiles`, затем вызывается `SessionStart` в `.worktrees/feat-b`, после чего `.worktrees/feat-a` очищается или удаляется и снова вызывается `RefreshTouchedFiles`
- **THEN** до очистки `SessionStart` в `.worktrees/feat-b` показывает `internal/api/inbox_page.go` в `Linked worktrees/tasks:`, а после очистки/удаления `.worktrees/feat-a` устаревшая запись очищается и редактирование `internal/api/inbox_page.go` в `.worktrees/feat-b` разрешается (`DecisionAllow`)

### Requirement: Безопасная телеметрия живой активности и прогресса tasks.md в agent_leases и harnessd heartbeat
`harnessd` SHALL record a safe in-memory `LastActivitySummary` on each allowed `EventPreTool` and successful `EventPostTool` call containing ONLY the sanitized tool name plus either the worktree-relative POSIX file path for file tools (omitting paths outside `worktreeRoot`) or the safe binary name and at most one safe subcommand token for shell tools (`run_command`, `bash`), MUST NEVER include raw tool arguments, flag values, tokens, prompts, or host absolute paths, and SHALL asynchronously send `activity_summary` (max 160 runes, control characters stripped) and `task_progress` (max 32 runes, `N/M` from `tasks.md` via `countChangeTasks`) in `POST /api/v1/leases/heartbeat`. `control-plane` SHALL persist `activity_summary` and `task_progress` in `agent_leases` (both `PGStore` and `MemoryStore`), validate and scan them fail-closed for secrets/PII, preserve existing values for backward compatibility when an older client omits them on a same-owner heartbeat, and clear them on lease release or takeover by a new owner.

#### Scenario: Безопасное формирование activity_summary без утечки аргументов, секретов и путей хоста
- **GIVEN** активная сессия `harnessd` в worktree `feat-agent-live-activity-ui` получает разрешенные вызовы `edit_file` с путем внутри worktree (`internal/api/agent_leases.go`), `read_file` с абсолютным путем вне worktree (`/etc/passwd`) и `run_command` с командой `go test -v -run TestFoo ./internal/api --flag=redacted-value`
- **WHEN** `Engine` обрабатывает эти события `EventPreTool` / `EventPostTool`
- **THEN** для `edit_file` сохраняется `edit_file internal/api/agent_leases.go`, для `read_file` вне worktree сохраняется только `read_file` без пути хоста, а для `run_command` сохраняется `run_command go test` без флагов, аргументов и секрета.

#### Scenario: Асинхронная передача activity_summary и task_progress и обратная совместимость со старыми клиентами
- **GIVEN** в worktree существует `openspec/changes/demo/tasks.md` с 2 выполненными и 4 невыполненными задачами (`2/6`), а `SessionBinding.LastActivitySummary` равно `edit_file internal/api/server.go`
- **WHEN** `harnessd` выполняет `syncLeasesOnce`, отправляя `POST /api/v1/leases/heartbeat`, а затем старый клиент того же владельца (`actor_id` + `session_id`) отправляет heartbeat без полей `activity_summary` и `task_progress`
- **THEN** первый heartbeat сохраняет в `agent_leases` `activity_summary="edit_file internal/api/server.go"` и `task_progress="2/6"`, второй heartbeat от старого клиента возвращает `200 OK` и сохраняет прежние значения, а `POST /api/v1/leases/release` очищает оба поля.

#### Scenario: Fail-closed отклонение секретов, PII и невалидного task_progress в heartbeat
- **GIVEN** авторизованный агент отправляет `POST /api/v1/leases/heartbeat` с секретным токеном или email/PII в `activity_summary`, либо с невалидным `task_progress` (например, `invalid` или `7/3`)
- **WHEN** `control-plane` обрабатывает запрос
- **THEN** запрос отклоняется fail-closed со статусом `422 Unprocessable Entity` (или `503 Service Unavailable`, если сканер недоступен), и данные в `agent_leases` не изменяются.

### Requirement: Диагностика ошибок запуска Stop-проверок и PATH в локальном лаунчере harnessd
Функция `harness.RunChecks` SHALL сохранять текст ошибки `err.Error()` в `CheckResult.Output`, если команда проверки завершилась с ошибкой при пустом stdout/stderr (например, при отсутствии бинарника в `PATH`), а скрипт `scripts/launch-harnessd-local.sh` SHALL дополнять `PATH` стандартными каталогами Go и Homebrew перед запуском `harnessd`.

#### Scenario: Отсутствующий бинарник в RunChecks не теряет текст ошибки
- **GIVEN** конфигурация Stop-проверки с несуществующей командой
- **WHEN** вызывается `harness.RunChecks`
- **THEN** результат содержит `Passed=false`, `ExitCode=1` и непустой `Output` с диагностикой ошибки запуска

#### Scenario: Локальный лаунчер harnessd включает каталоги тулчейна в PATH
- **GIVEN** запуск `scripts/launch-harnessd-local.sh` из macOS LaunchAgent с минимальным `PATH=/usr/bin:/bin:/usr/sbin:/sbin`
- **WHEN** скрипт подготавливает окружение перед `exec "$HARNESSD_BIN"`
- **THEN** существующие каталоги `/opt/homebrew/bin`, `/usr/local/go/bin`, `/usr/local/bin`, `$HOME/go/bin`, `$HOME/.local/bin` добавляются в `PATH` и экспортируются

### Requirement: Исключение нетронутых шаблонных заглушек при архивации OpenSpec
Функция `openspec.ArchiveChange` SHALL определять нетронутые шаблонные дельта-спецификации, созданные `ScaffoldOpenSpecChange`, и при наличии в изменении хотя бы одной реальной дельта-спецификации SHALL пропускать шаблонные заглушки при слиянии в `openspec/specs/`.

#### Scenario: Изменение с реальной дельтой и нетронутой заглушкой не создает пустую capability
- **GIVEN** изменение в `openspec/changes/<slug>/` содержит шаблонный `specs/<slug>/spec.md` и реальную дельту `specs/real-cap/spec.md`
- **WHEN** выполняется `openspec.ArchiveChange`
- **THEN** `openspec/specs/real-cap/spec.md` обновляется, а `openspec/specs/<slug>/spec.md` не создается

#### Scenario: Спецификация с добавленными реальными требованиями не считается заглушкой
- **GIVEN** дельта-спецификация содержит более одного `### Requirement:` (включая реальное требование)
- **WHEN** проверяется `IsScaffoldSpecPlaceholder` и выполняется `ArchiveChange`
- **THEN** файл не трактуется как нетронутая заглушка и корректно архивируется в `openspec/specs/`
