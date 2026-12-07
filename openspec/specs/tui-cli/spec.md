# Capability: tui-cli

## Requirements

### Requirement: Многовкладочный терминальный интерфейс на Bubble Tea
Команда `ctx tui` SHALL запускать терминальный интерфейс на Bubble Tea (`github.com/charmbracelet/bubbletea`), подключающийся к `control-plane` и предоставляющий четыре представления с навигацией с клавиатуры: `Specs`, `Proposals`, `Search` и `Live`.

#### Scenario: Пользователь переключает вкладки и просматривает спецификации и предложения
- **GIVEN** `ctx tui` запущен и подключен к исправному `control-plane`
- **WHEN** пользователь нажимает клавиши `1`, `2`, `3` и `4` (или `Tab`)
- **THEN** TUI переключает активное представление без блокировки цикла UI и отрисовывает панели списка и деталей, адаптированные к текущему размеру терминала

### Requirement: Обнаружение локальных и worktree-спецификаций OpenSpec
Вкладка `Specs` SHALL обнаруживать и отображать локальные активные изменения OpenSpec (`openspec/changes/<name>/`) и базовые спецификации (`openspec/specs/<cap>/spec.md`) как в корне репозитория, так и во всех активных worktree под `.worktrees/*`, наряду со спецификациями, синхронизированными из `control-plane`, позволяя переключать файлы (`h`/`l`) и запускать чат напрямую в worktree этой спецификации.

#### Scenario: Незакоммиченная спецификация внутри worktree отображается на вкладке Specs
- **GIVEN** агент создал `openspec/changes/ctx-operator-tui/{proposal.md,tasks.md,specs/operator-tui/spec.md}` внутри `.worktrees/feat-next-change`
- **WHEN** `ctx tui` загружает или обновляет снимки
- **THEN** `[wt:feat-next-change] ctx-operator-tui` появляется вверху вкладки `Specs` со своим статусом валидации OpenSpec, вкладками переключения файлов (`proposal.md`, `tasks.md`, `specs/operator-tui/spec.md`), а `c`/`Enter` запускает чат внутри `.worktrees/feat-next-change`

### Requirement: Интерактивное утверждение по SHA-256 и создание предложений
TUI SHALL позволять роли `admin` утверждать выбранную спецификацию или ожидающее предложение по его точному загруженному SHA-256 (и ревизии для спецификаций), а также SHALL позволять роли `member` или `admin` отправлять новое предложение прямо из интерфейса.

#### Scenario: Admin утверждает ожидающее предложение на вкладке Proposals
- **GIVEN** на вкладке `Proposals` выбрано ожидающее предложение
- **WHEN** `admin` нажимает `a`
- **THEN** TUI вызывает `POST /api/v1/proposals/{id}/approve` с точным `blob_sha256` предложения, обновляет список и показывает статусное сообщение с подтверждением

#### Scenario: Member отправляет новое предложение прямо из интерфейса
- **GIVEN** пользователь открывает модальное окно предложения клавишей `n` на вкладке `Proposals`
- **WHEN** пользователь вводит заголовок и текст и отправляет форму
- **THEN** TUI вызывает `POST /api/v1/proposals` и обновляет список ожидающих предложений

### Requirement: Интерактивный поиск и поток SSE-событий в реальном времени
TUI SHALL выполнять запросы к `GET /api/v1/search` со вкладки `Search` и поддерживать фоновую SSE-подписку на `GET /api/v1/events`, обновляя вкладку `Live` и инициируя обновление состояния при получении `spec.updated` или `context.updated`.

#### Scenario: Входящее SSE-событие автоматически обновляет ленту Live
- **GIVEN** у `ctx tui` есть активная SSE-подписка на `control-plane`
- **WHEN** `control-plane` порождает событие `spec.updated` или `context.updated`
- **THEN** событие появляется вверху ленты `Live`, и TUI запускает фоновое обновление

### Requirement: Бесшовная передача управления в интерактивный чат агента
Нажатие `c` на worktree или спецификации SHALL приостанавливать Bubble Tea TUI через `tea.ExecProcess`, при необходимости автоматически запускать `harnessd`, настраивать исключенные из Git хуки для активного агента (`agy`, `codex` или `pigo`), запускать интерактивный CLI агента и корректно возобновлять TUI после завершения работы агента.

#### Scenario: Переключение целевого агента и запуск чата подготавливают ExecProcess
- **GIVEN** в TUI выбран обнаруженный worktree на вкладке `Live`
- **WHEN** пользователь переключает выбор агента клавишей `g` и нажимает `c`
- **THEN** TUI формирует команду интерактивного запуска выбранного агента с привязкой к этому worktree и передает управление TTY через `tea.ExecProcess`

# Capability: tui-cli

## MODIFIED Requirements

### Requirement: Многовкладочный терминальный интерфейс на Bubble Tea

Точка входа `ctx tui` SHALL запускать рабочее пространство задач, определенное в
`operator-tui`. Рабочее пространство и его палитра команд SHALL предоставлять доступ
к локальной работе, удаленному управлению (governance), поиску контекста и живым событиям. `ctx`
без аргументов SHALL открывать TUI в интерактивном терминале и печатать
краткую справку по использованию в неинтерактивном режиме.

#### Scenario: Оператор открывает живые события из задачи

- **GIVEN** `ctx` открыт интерактивно на выбранной задаче
- **WHEN** оператор выбирает Live Events в Commands и затем возвращается назад
- **THEN** открывается лента живых событий, а возврат восстанавливает исходное представление задачи

### Requirement: Обнаружение локальных и worktree-спецификаций OpenSpec

TUI SHALL обнаруживать локальные активные изменения и базовые спецификации в
репозитории и его связанных worktree. Он SHALL отображать локальные документы в
Spec & Tasks для их worktree и синхронизированные спецификации в Remote Specs.

#### Scenario: Незакоммиченная спецификация в worktree обнаруживается

- **GIVEN** активное изменение существует только в связанном worktree
- **WHEN** оператор обновляет данные и открывает представление Spec & Tasks этой задачи
- **THEN** отображаются его документы и состояние валидации, а Chat нацелен на тот же worktree

### Requirement: Интерактивное утверждение по SHA-256 и создание предложений

Proposals SHALL позволять ролям `member` и `admin` отправлять предложения, а `admin` --
подтверждать утверждение или отклонение по точному SHA-256. Remote Specs SHALL позволять
роли `admin` подтверждать утверждение по точному SHA-256 и ревизии.

#### Scenario: Оператор отправляет и рассматривает предложение

- **GIVEN** у `member` есть валидный черновик предложения
- **WHEN** `member` отправляет его, а `admin` позже подтверждает утверждение
- **THEN** предложение появляется в очереди, а запрос на утверждение использует точный хеш, просмотренный `admin`

### Requirement: Интерактивный поиск и поток SSE-событий в реальном времени

TUI SHALL выполнять удаленные запросы контекста из Context Search и поддерживать
фоновую SSE-подписку. Live Events SHALL показывать полученные события, а
соответствующие удаленные списки SHALL обновляться при получении обновлений без смещения фокуса задачи.

#### Scenario: Обновленная спецификация приходит, пока оператор работает с задачей

- **GIVEN** TUI подписан на события, а оператор просматривает задачу
- **WHEN** приходит событие `spec.updated` или `context.updated`
- **THEN** событие доступно в Live Events, а соответствующие удаленные данные обновляются без смены активного экрана

### Requirement: Бесшовная передача управления в интерактивный чат агента

Chat SHALL открывать встроенную сессию для выбранного worktree. Команда
Open External Agent Terminal SHALL поддерживать явную передачу управления через
`tea.ExecProcess` для `agy`, `codex` и `pigo`.

#### Scenario: Оператор явно открывает и завершает внешний агент

- **GIVEN** оператор выбрал worktree с настроенным агентом
- **WHEN** оператор выбирает Open External Agent Terminal и позже выходит из агента
- **THEN** TUI настраивает хуки для этого worktree, передает управление терминалом и возобновляется с обновленным состоянием для этого worktree

## MODIFIED Requirements

### Requirement: Обнаружение локальных и worktree-спецификаций OpenSpec
Go TUI SHALL обнаруживать локальные активные изменения и базовые спецификации в репозитории и связанных worktree, отображать документы и состояние валидации в worktree-владельце, а также поддерживать переключение доступных файлов изменения и явно обнаруживаемую передачу управления локальному клиенту для этого worktree. Синхронизированные спецификации остаются доступными через Remote Specs.

#### Scenario: Незакоммиченная спецификация в worktree обнаруживается
- **GIVEN** активное изменение существует только в связанном worktree
- **WHEN** оператор обновляет данные и открывает его документы
- **THEN** TUI отображает статус валидации и доступные файлы и предлагает передачу управления локальному клиенту, нацеленную на тот же worktree

### Requirement: Бесшовная передача управления в интерактивный чат агента
Go TUI SHALL предлагать выбор из доступных поддерживаемых локальных интерактивных клиентов для выбранного worktree задачи вместо встроенного чата. Он SHALL подготавливать существующие хуки и сервисы harness, передавать релевантный контекст задачи и изменения, приостанавливать владение терминалом на время работы клиента, восстанавливать его после выхода и обновлять исходный worktree. OpenTUI и его чат остаются без изменений.

#### Scenario: Выбор и выход из локального интерактивного клиента
- **GIVEN** оператор выбирает worktree и доступный поддерживаемый клиент
- **WHEN** оператор запускает клиент и тот завершает работу
- **THEN** TUI подготавливает хуки, запускает клиент в этом worktree с контекстом задачи и изменения, восстанавливает управление терминалом и обновляет исходный worktree

## ADDED Requirements

### Requirement: Сохранение локального обнаружения и передачи управления агенту
Улучшенный Go TUI SHALL сохранять локальное и worktree-обнаружение OpenSpec и переключение между доступными файлами изменений. Он SHALL удалить встроенный чат только из Go TUI и вместо этого позволять оператору выбирать доступный поддерживаемый локальный интерактивный клиент. Он SHALL запускать этот клиент в выбранном worktree задачи с релевантным контекстом задачи и изменения при сохранении существующих SDD-хуков. Он SHALL восстанавливать управление терминалом и обновлять исходный worktree после штатного или неуспешного завершения клиента, не приписывая результат другой задаче. OpenTUI и его чат SHALL оставаться без изменений.

#### Scenario: Запуск и возврат к выбранному worktree
- **GIVEN** оператор выбирает локально обнаруженное изменение OpenSpec в связанном worktree
- **WHEN** оператор запускает поддерживаемого интерактивного агента и агент завершает работу
- **THEN** выбранный клиент получает контекст задачи и изменения в этом worktree с сохраненными SDD-хуками, управление терминалом возвращается в TUI, исходный worktree обновляется, и оператор по-прежнему может просматривать файлы изменения

#### Scenario: Локальный клиент недоступен или не удается запустить
- **GIVEN** оператор выбирает задачу, а поддерживаемый локальный клиент отсутствует или не запускается
- **WHEN** предпринимается попытка передачи управления
- **THEN** TUI восстанавливает управление терминалом и контекст выбранной задачи, сообщает понятную ошибку с рекомендацией и позволяет выбрать другой доступный клиент

#### Scenario: Клиент завершается с ошибкой
- **GIVEN** локальный клиент был запущен для worktree A
- **WHEN** он завершается с ошибкой после того, как выбранная задача сменилась
- **THEN** TUI восстанавливает управление терминалом, сообщает о сбое и обновляет A, не приписывая результат другому worktree

#### Scenario: Миграция сценариев встроенного чата
- **GIVEN** в Go TUI есть сценарии встроенного чата или сохраненные данные переписок
- **WHEN** миграция рассматривается перед реализацией в продакшен-коде
- **THEN** точки входа и SDD-хуки сопоставлены с передачей управления локальному клиенту, судьба данных и доступ оператора задокументированы без молчаливого удаления, а неразрешенные несовместимости блокируют реализацию

#### Scenario: Область изменений и утверждение перед реализацией
- **GIVEN** данное изменение предлагает удалить встроенный чат из Go TUI
- **WHEN** рассматривается реализация в продакшен-коде
- **THEN** существующее утверждение зафиксировано, неразрешенные ворота координации и миграции продолжают действовать, а OpenTUI и его чат остаются без изменений

### Requirement: Безопасные границы передачи управления локальному клиенту
Go TUI SHALL снимать снимок выбранного идентификатора задачи, абсолютного пути worktree и точного slug изменения в момент активации. Перед запуском он SHALL проверять, что задача и изменение принадлежат этому worktree и что существующая сессия явно привязана к той же задаче и точному slug изменения; выведенный из ветки/worktree или из наиболее свежего изменения fallback обнаружения недостаточен для авторизации. Если явная привязка отсутствует, не совпадает или неоднозначна, он SHALL блокировать запуск с предложением корректирующего действия вместо отката к другому изменению. Он SHALL использовать существующую сессию и материализованный контекст и SHALL NOT помещать промпты или секреты в аргументы, логи или новые файлы передачи. Он SHALL сохранять существующую подготовку harness и MCP, ворота фаз, элементы управления stop/check/admission и защиты конкурентности worktree.

Клиент доступен для передачи управления только тогда, когда его исполняемый файл присутствует, а его установленная интеграция проверена на вызов всех обратных вызовов (callbacks), требуемых активными политиками harness и доставки контекста. В частности, `pigo`/`pi-go` SHALL NOT предлагаться, когда требуется доставка `SessionStart` или `BeforeTurn`, если не поддерживается независимо проверенный эквивалент; одной лишь сгенерированной конфигурации недостаточно. Если ни один клиент не соответствует требованиям, необходимо объяснить недостающие предпосылки и оставить локальную работу доступной. Изменение SHALL NOT модифицировать OpenTUI, его хранилище переписок или общие потоковые API.

#### Scenario: Неоднозначное изменение блокирует передачу управления
- **GIVEN** несколько изменений разделяют один worktree, а его сессия не разрешается в выбранное изменение
- **WHEN** оператор запускает клиент
- **THEN** ни один клиент не запускается, а TUI объясняет, как выбрать или согласовать правильную сессию и изменение

#### Scenario: Отсутствующий обязательный callback блокирует клиент
- **GIVEN** установленный клиент не продемонстрировал callback, требуемый активной политикой harness
- **WHEN** оператор открывает выбор клиента
- **THEN** этот клиент недоступен с понятным объяснением, даже если его файл конфигурации был сгенерирован

### Requirement: Сохранение ссылок на переписки Go TUI
Отдельно поставляемый миграционный релиз SHALL сохранять встроенный чат и предлагать локальный управляемый оператором экспорт текущего черновика и транскрипта из памяти в выбранный пользователем приватный файл, предупреждать, что он может содержать секреты, и никогда не выполнять экспорт автоматически. Релиз с удалением SHALL NOT выходить до тех пор, пока миграционный релиз не станет доступен операторам, его экспорт и руководство не будут проверены, а операторы не получат уведомление и возможность воспользоваться им, пока их существующая сессия еще работает; единый релиз, одновременно добавляющий экспорт и удаляющий чат, не удовлетворяет этому требованию. Содержимое в памяти, утраченное до миграционного релиза, восстановлению не подлежит. Go TUI SHALL сохранять существующие идентификаторы переписок и владельцев в `.context/session.json`, включая ссылки без владельца, без их перезаписи или удаления в рамках миграции. Он SHALL документировать локальный доступ к этому приватному файлу и ссылке сессии, включая его чувствительность и то, что ссылка не является транскриптом. Он SHALL NOT автоматически возобновлять какую-либо старую ссылку; ручное возобновление, специфичное для клиента, MAY быть задокументировано только после проверки владения и фактической поддержки клиентом. Там, где проверенного возобновления не существует, необходимо явно указать, что восстановление истории не гарантируется. Уже утраченное содержимое в памяти SHALL NOT представляться как подлежащее восстановлению.

#### Scenario: Экспорт и сохранение существующих ссылок
- **GIVEN** у оператора есть транскрипт в памяти и существующая ссылка сессии с владельцем-задачей или без владельца
- **WHEN** оператор выбирает экспорт перед удалением
- **THEN** TUI предупреждает о секретах, записывает данные только в выбранный приватный локальный файл и оставляет существующую ссылку без изменений
- **AND** автоматическое возобновление или конвертация истории не заявляются

#### Scenario: Экспорт доступен до удаления чата
- **GIVEN** операторы используют версию Go TUI со встроенным чатом
- **WHEN** поставляется миграционный релиз
- **THEN** встроенный чат остается доступен с задокументированным действием экспорта, а операторы получают уведомление и возможность выполнить экспорт до последующего релиза с удалением
- **AND** релиз с удалением заблокирован до тех пор, пока не выполнены эта поставка, проверка и оповещение

#### Scenario: Fallback обнаружения не может авторизовать передачу управления
- **GIVEN** обнаружение выводит изменение по ветке или по наиболее недавно измененному изменению, но в сессии отсутствует явная совпадающая привязка задачи и изменения
- **WHEN** оператор пытается выполнить передачу управления клиенту
- **THEN** запуск блокируется с понятной инструкцией по исправлению привязки вместо того, чтобы трактовать вывод обнаружения как авторизацию

#### Scenario: Нет проверенного доступа к истории
- **GIVEN** сохраненная ссылка не имеет проверенного пути возобновления для конкретного клиента или не имеет владельца
- **WHEN** оператор просматривает руководство по миграции
- **THEN** руководство указывает на это ограничение, не раскрывая ссылку в логах и не привязывая ее автоматически к задаче или клиенту

# Capability: tui-cli

## ADDED Requirements

### Requirement: Локализация справки и человекочитаемого вывода CLI на русский язык
Интерфейс `ctx` CLI (`cmd/ctx`) и подсказки рабочего процесса (`internal/ctxclient/workflow.go`) SHALL выводить описания `--help`, заголовки и причины следующего шага workflow, а также человекочитаемые сообщения о статусе и действиях на русском языке, сохраняя имена подкоманд, флаги, технические идентификаторы и машиночитаемые `--json` схемы без изменений.

#### Scenario: Оператор запускает ctx next в человекочитаемом и JSON режимах
- **GIVEN** worktree репозитория проверяется командой `ctx next --dir .`
- **WHEN** оператор запускает `ctx next` без `--json` и с `--json`
- **THEN** человекочитаемый вывод показывает русскоязычные описания и метки при неизменных CLI-командах, а режим `--json` продолжает возвращать прежние имена JSON-полей и стабильные значения `id`

#### Scenario: Неинтерактивный вызов ctx выводит русскоязычную подсказку по использованию
- **GIVEN** стандартный ввод или вывод не подключен к TTY
- **WHEN** оператор запускает `ctx` или `ctx tui` в неинтерактивном режиме
- **THEN** CLI выводит краткую русскоязычную подсказку со ссылкой на неизменные англоязычные подкоманды `ctx`

# Возможность: tui-cli

## ADDED Requirements

### Requirement: Архивация очищает устаревшую привязку спецификации в сессии
После успешного выполнения `ctx spec archive <change>` команда SHALL проверять `.context/session.json` в целевом каталоге и, если `spec_slug` совпадает с архивированным изменением, очищать поля привязки спецификации, сбрасывать `phase` в `spec` и обновлять `.context/brief.md`.

#### Scenario: Архивация закрепленного изменения сбрасывает сессию в фазу spec
- **GIVEN** в worktree `.context/session.json` закрепляет `spec_slug="demo"` в фазе `implement`
- **WHEN** разработчик запускает `ctx spec archive demo --dir <worktree>`
- **THEN** `openspec/changes/demo` переносится в `openspec/changes/archive/`, в `.context/session.json` очищаются `spec_slug`/`spec_sha256`/`spec_approved` и устанавливается `phase="spec"`, а `.context/brief.md` отражает очищенную привязку

### Requirement: Безопасная перепривязка фазы worktree и явный выбор спецификации
`ctx worktree phase <phase>` SHALL поддерживать опциональный флаг `--spec <change>` для явного закрепления активного локального изменения OpenSpec. При переходе в `implement` без `--spec`, если текущий `spec_slug` соответствует архивному локальному изменению в `openspec/changes/archive/*-<slug>`, `ctx` MUST NOT оставлять worktree в `implement` с неподтвержденным архивным slug: при единственном валидном активном изменении оно привязывается автоматически, иначе возвращается ошибка со списком кандидатов без записи `implement`. Неархивные Hub-привязки MUST сохраняться без перезаписи.

#### Scenario: Переход в implement с архивным spec_slug автоматически перепривязывает единственное активное изменение
- **GIVEN** `.context/session.json` закрепляет архивное изменение `task-context-assembly` (`spec_approved=false`), а в `openspec/changes/` есть единственное валидное активное изменение `russian-localization`
- **WHEN** разработчик запускает `ctx worktree phase --dir . implement`
- **THEN** `ctx` привязывает `russian-localization` с SHA-256 и `spec_approved=true`, материализует `.context/spec.md` и `.context/brief.md` и устанавливает `phase=implement`

#### Scenario: Переход в implement с архивным spec_slug при нескольких активных изменениях завершается ошибкой fail-closed
- **GIVEN** `.context/session.json` закрепляет архивное изменение, а в `openspec/changes/` существуют два валидных активных изменения (`alpha`, `beta`)
- **WHEN** разработчик запускает `ctx worktree phase --dir . implement` без `--spec`
- **THEN** `ctx` возвращает ошибку со списком `alpha` и `beta` и подсказкой `--spec <change>`, не переводя сессию в неподтвержденный `implement`

#### Scenario: Явный флаг --spec закрепляет выбранное активное изменение
- **GIVEN** в `openspec/changes/` существуют два валидных активных изменения (`alpha`, `beta`)
- **WHEN** разработчик запускает `ctx worktree phase --dir . --spec beta implement`
- **THEN** `ctx` закрепляет `beta` с `spec_approved=true` и `phase=implement`

# Возможность: tui-cli

## ADDED Requirements

### Requirement: Переприкрепление обновленной локальной спецификации командой ctx spec repin
CLI `ctx` SHALL предоставлять команду `ctx spec repin [<change>] --dir <dir>`, которая валидирует обновленное активное изменение в `openspec/changes/<change>/`, пересчитывает его SHA-256, обновляет `.context/spec.md` и `.context/session.json` (`SpecSHA256`, `SpecApproved=true`, `SpecDrifted=false`), сохраняет `.context/materials/` и выводит прежний и новый SHA-256. При обнаружении локального расхождения в фазе `implement` `ctx next` SHALL предлагать шаг `repin_spec`.

#### Scenario: ctx spec repin обновляет закрепленный SHA-256 после правки спецификации от реализации
- **GIVEN** worktree в фазе `implement` закреплен за валидным изменением `demo`, чей файл `openspec/changes/demo/specs/demo/spec.md` был изменен после перехода в `implement`
- **WHEN** разработчик выполняет `ctx spec repin demo --dir <worktree>`
- **THEN** `.context/session.json` получает новый `SpecSHA256`, `.context/spec.md` обновляется, существующие `.context/materials/` сохраняются, а `ctx next` больше не сообщает о расхождении

### Requirement: Единая архивация с очисткой привязки и синхронизацией общего контекста
Все точки архивации (`ctx spec archive`, `ctx next --run` при `archive_change` и действие архивации в `ctx tui`) SHALL использовать единую операцию `ctxclient.ArchiveChange`, которая архивирует изменение OpenSpec, сбрасывает устаревшую привязку спецификации в `.context/session.json` с сохранением `.context/materials/` и инициирует синхронизацию источников `control-plane` (`POST /api/v1/sources/sync`), если не указан флаг `--no-sync`. Недоступность `control-plane` SHALL отображаться предупреждением без отмены выполненной локальной архивации.

#### Scenario: Архивация через ctx spec archive очищает привязку и вызывает синхронизацию control-plane
- **GIVEN** в worktree в фазе `implement` закреплено валидное изменение `demo`, а `control-plane` доступен
- **WHEN** выполняется `ctx spec archive demo --dir <worktree>`
- **THEN** изменение архивируется в `openspec/changes/archive/`, привязка в `.context/session.json` сбрасывается в `phase=spec` с сохранением `.context/materials/`, и отправляется запрос `POST /api/v1/sources/sync`

#### Scenario: Архивация через ctx next --run использует ту же очистку привязки и синхронизацию
- **GIVEN** в worktree проверки пройдены, рабочее дерево чистое и `ctx next` рекомендует `archive_change`
- **WHEN** выполняется `ctx next --dir <worktree> --run`
- **THEN** изменение архивируется через единую `ctxclient.ArchiveChange`, очищая привязку сессии и запуская синхронизацию `control-plane`

### Requirement: Команда явной синхронизации контекста worktree и автозапуск локального harnessd
CLI `ctx` SHALL предоставлять подкоманду `ctx worktree sync --dir <dir> [--spec <slug>]` для ручного обновления `.context/{brief.md,spec.md,materials/}` из `control-plane`. Цель `make install-local` на macOS SHALL устанавливать LaunchAgent `io.sdd-harness.harnessd`, запускающий `harnessd` через локальный скрипт-обертку без хранения секретов в plist-файле или Git.

#### Scenario: ctx worktree sync обновляет .context/brief.md и .context/materials/
- **GIVEN** worktree с `.context/session.json` и доступный `control-plane`, возвращающий пакет материалов
- **WHEN** разработчик запускает `ctx worktree sync --dir <worktree>`
- **THEN** `.context/materials/` и `.context/brief.md` обновляются без загрязнения `git status`

# Возможность: tui-cli

## ADDED Requirements

### Requirement: Единый read-only брифинг командой ctx brief
CLI `ctx` SHALL предоставлять команду `ctx brief [--dir .] [--json]`, которая за один read-only вызов без раскрытия секретов или сырого `.context/session.json` возвращает состояние текущего worktree (ветка, чистота, фаза SDD, закрепленная спецификация, флаги `SPEC DRIFT` и `LOCAL SPEC CHANGED`), активные изменения OpenSpec с прогрессом `tasks.md`, связанные worktree, список файлов `.context/materials/`, рекомендуемый шаг (`SkillStep` и `NextStep`) и состояние доступности `control-plane` и `OpenViking`.

#### Scenario: ctx brief собирает единую сводку worktree, связанных задач и здоровья control-plane
- **GIVEN** репозиторий с активным изменением OpenSpec, материализованным `.context/materials/` и доступным `control-plane`
- **WHEN** агент запускает `ctx brief --dir <repo> --json`
- **THEN** команда возвращает валидный JSON со сведениями о ветке, фазе, активных изменениях, материалах, следующем шаге и статусе `control_plane.reachable=true`

### Requirement: Полное покрытие операций контекста, предложений и проверок через CLI ctx
CLI `ctx` SHALL предоставлять команды `ctx pack <query> [--spec <slug>] [--limit N] [--full] [--json]` (вызывающую `POST /api/v1/context/pack`), `ctx spec get <slug> [--json]` (вызывающую `GET /api/v1/specs/{slug}`), `ctx proposal create --kind <note|decision|spec_delta> --title ... --body ... [--json]` (вызывающую `POST /api/v1/proposals`) и `ctx check [--dir .] [--json]` (выполняющую `.harness/checks.json`), чтобы агент мог проходить весь жизненный цикл без `curl` и без прямых вызовов MCP.

#### Scenario: Агент запрашивает пакет контекста, читает спецификацию, создает предложение и запускает проверки через ctx
- **GIVEN** доступный `control-plane` и worktree с `.harness/checks.json`
- **WHEN** выполняются `ctx pack`, `ctx spec get`, `ctx proposal create` и `ctx check`
- **THEN** каждая команда возвращает структурированный результат соответствующего API или шага проверки

### Requirement: Безопасное авторазрешение локального токена control-plane только для loopback
Когда `--token` и переменные окружения токена не заданы, `ctx` SHALL автоматически считывать локальный токен из ближайшего `deploy/docker/.env` исключительно при обращении к loopback-URL (`127.0.0.1`, `localhost`, `::1`), не записывая токен в `UserConfig`, не выводя его в stdout/stderr и MUST NOT отправляя его на не-loopback адреса.

#### Scenario: Локальный токен из deploy/docker/.env используется для 127.0.0.1 и не используется для удаленного URL
- **GIVEN** в `deploy/docker/.env` задан `AGENT_CONTROL_PLANE_TOKEN` и в окружении нет `CONTROL_PLANE_TOKEN`
- **WHEN** вызывается `ResolveLocalToken` для `http://127.0.0.1:8799` и для `https://cp.example.com`
- **THEN** для `http://127.0.0.1:8799` возвращается токен из `.env`, а для `https://cp.example.com` возвращается пустая строка

# Возможность: tui-cli

## ADDED Requirements

### Requirement: Структурированный каркас границ и журналов правок в ScaffoldOpenSpecChange
`ctxclient.ScaffoldOpenSpecChange` SHALL генерировать в `proposal.md` раздел `## Boundaries & Constraints` с тремя уровнями (`Always`, `Ask First`, `Never`), а в `design.md` -- разделы `## Code Map`, `## Spec Change Log` (append-only журнал инженерных правок с `KEEP`-инструкциями) и `## Review Triage Log`, сохраняя валидность OpenSpec и распознавание нетронутого шаблона функцией `IsScaffoldPlaceholder`.

#### Scenario: Новый каркас OpenSpec содержит границы и журналы правок и проходит валидацию
- **GIVEN** пустой репозиторий без активных изменений
- **WHEN** вызывается `ctxclient.ScaffoldOpenSpecChange(repo, "demo", "demo", "Demo", "Why")`
- **THEN** `proposal.md` содержит `## Boundaries & Constraints` (`Always`, `Ask First`, `Never`), `design.md` содержит `## Code Map`, `## Spec Change Log` и `## Review Triage Log`, `openspec.ValidateChange` возвращает `0` ошибок, а `IsScaffoldPlaceholder` возвращает `true`

# Возможность: tui-cli

## ADDED Requirements

### Requirement: Выделенный неймспейс команд агента `ctx agent`
CLI `ctx` SHALL предоставлять выделенное подпространство `ctx agent` для всех неинтерактивных операций ИИ-агента (`brief`, `start`, `phase`, `task`, `spec`, `pack`, `search`, `proposal`, `check`, `diff`, `finish`, `sync`, `audit`), физически исключая из него интерактивные TTY-команды (`tui`, `go`, `chat`, `--open`) и операторские команды утверждения/сверки (`spec approve`, `proposal approve/reject`, `audit reconcile`), при сохранении обратной совместимости корневых команд `ctx`. Команды чтения `ctx agent search`, `ctx agent spec list` и `ctx agent proposal list` SHALL возвращать компактный человекочитаемый вывод по умолчанию и полный JSON по флагу `--json`.

#### Scenario: Агент выполняет задачи, diff и компактный поиск через ctx agent
- **GIVEN** worktree с активным изменением OpenSpec, `tasks.md` и доступным `control-plane`
- **WHEN** выполняются `ctx agent brief`, `ctx agent task list`, `ctx agent task done 1`, `ctx agent diff`, `ctx agent search` и `ctx agent proposal list`
- **THEN** задача #1 отмечается `- [x]` в `tasks.md`, `ctx agent diff` исключает `.context/`, а `ctx agent search` и `ctx agent proposal list` возвращают компактный вывод без `"$schema"`

### Requirement: Единая финализация задачи командой `ctx agent finish`
Команда `ctx agent finish <slug> --dir <wt> [--merge] [--cleanup] [--no-sync]` SHALL проверять отсутствие неразрешенного `LOCAL SPEC CHANGED` (отклоняя финализацию до `ctx agent spec repin`), выполнять архивацию и валидацию OpenSpec, а при `--merge` -- безопасно сливать чистую ветку в чистый основной worktree, запускать `POST /api/v1/sources/sync` и обновление `.context/` основного worktree, и при `--cleanup` -- удалять чистый связанный worktree и слитую ветку.

#### Scenario: ctx agent finish блокируется при неразрешенном LOCAL SPEC CHANGED
- **GIVEN** worktree в фазе `implement`, где `openspec/changes/demo/specs/demo/spec.md` изменен относительно `SpecSHA256`
- **WHEN** запускается `ctx agent finish demo --dir <wt>`
- **THEN** команда завершается ошибкой с указанием `ctx agent spec repin`, не выполняя архивацию

#### Scenario: ctx agent finish --merge --cleanup сливает чистую ветку, синхронизирует контекст и убирает worktree
- **GIVEN** связанный worktree на ветке `feat/demo` с закоммиченным изменением, чистый основной worktree на `main` и доступный `control-plane`
- **WHEN** после архивации и коммита запускается `ctx agent finish` (или финализация с `--merge --cleanup`)
- **THEN** ветка сливается в `main`, вызывается `POST /api/v1/sources/sync`, а связанный worktree удаляется

# Capability: tui-cli

## ADDED Requirements

### Requirement: Simplified Human CLI Verbs and Clean Help Output
The `ctx` CLI SHALL present a concise set of everyday human commands (`go`, `start`, `status`, `next`, `done`/`finish`, `approve`, `reject`, `sync`, `search`, `web`) plus `agent` in `ctx --help`, while keeping legacy and plumbing commands (`brief`, `pack`, `check`, `spec`, `proposal`, `worktree`, `audit`, `chat`, `tui`) hidden from default help yet fully functional.

#### Scenario: Human runs ctx --help or non-TTY ctx
- **WHEN** a developer runs `ctx --help` or runs `ctx` without arguments outside a TTY
- **THEN** the output SHALL highlight the everyday human commands (`go`, `start`, `status`, `next`, `done`, `approve`, `sync`, `search`, `web`) and the `ctx agent` namespace without cluttering the screen with hidden plumbing commands

#### Scenario: Positional agent shortcut in ctx go
- **WHEN** a developer runs `ctx go codex` (or `ctx go agy` / `ctx go pigo`)
- **THEN** `ctx` SHALL select that agent without requiring the `--agent` flag, while continuing to accept `--agent` for backward compatibility

### Requirement: Human-Friendly Status, Unified Sync, Clean Search, and One-Step Done
The `ctx` CLI SHALL provide readable, low-friction defaults for human status inspection, context synchronization, search, and feature completion.

#### Scenario: Readable ctx status with Web Portal and pending count
- **WHEN** a developer runs `ctx status`
- **THEN** `ctx` SHALL display the worktree branch, phase, active tasks, linked worktrees, control-plane reachability, Web Portal URL, pending proposals count, and recommended next step (or JSON when `--json` is passed)

#### Scenario: Unified ctx sync refreshes both control-plane and local context
- **WHEN** a developer runs `ctx sync` in a worktree
- **THEN** `ctx` SHALL trigger control-plane source sync and refresh local `.context/` files in a single command

#### Scenario: Compact human ctx search
- **WHEN** a developer runs `ctx search <query>`
- **THEN** `ctx` SHALL print compact UTF-8-safe human-readable hits without `$schema` boilerplate (and full JSON when `--json` is passed)

#### Scenario: One-command ctx done with auto-detected change
- **WHEN** a developer runs `ctx done` (or `ctx finish`) inside a feature worktree without specifying a change name
- **THEN** `ctx` SHALL automatically resolve the active OpenSpec change, archive and validate it, and when `-m`/`--merge` is supplied, merge into `main`, trigger sync, and clean up the linked worktree and branch unless `--no-cleanup` is set

### Requirement: Frictionless Governance Approval and Web Portal Shortcut
The `ctx` CLI SHALL let humans approve or reject pending proposals and draft specs without manually copying 64-character SHA-256 hashes, and open the Web Portal directly.

#### Scenario: List pending governance items with ctx approve
- **WHEN** a developer runs `ctx approve` with no arguments
- **THEN** `ctx` SHALL list pending proposals and draft specifications with short IDs/slugs, titles, and short SHA-256 prefixes

#### Scenario: Approve a proposal or spec by ID prefix or slug
- **WHEN** a developer runs `ctx approve <id-or-slug>` and confirms `[y/N]` (or passes `-y`/`--yes`)
- **THEN** `ctx` SHALL fetch the current record, display its summary and short SHA-256, and submit the exact `expected_sha256` (and `expected_revision` for specs) to control-plane

#### Scenario: Reject a pending proposal with reason
- **WHEN** a developer runs `ctx reject <id> [reason]` and confirms `[y/N]` (or passes `-y`/`--yes`)
- **THEN** `ctx` SHALL submit `POST /api/v1/proposals/{id}/reject` using the exact fetched `blob_sha256`

#### Scenario: Print or open Web Portal URL with ctx web
- **WHEN** a developer runs `ctx web --print`
- **THEN** `ctx` SHALL output the effective control-plane Web Portal URL without launching a browser

# Capability: tui-cli

## ADDED Requirements

### Requirement: Default Inline Terminal Helper for Interactive ctx
When invoked with no arguments inside an interactive TTY, `ctx` SHALL launch a compact inline terminal helper (`AltScreen = false`) rather than a fullscreen alt-screen TUI, while preserving `ctx tui` for the legacy fullscreen workbench and concise usage output outside a TTY.

#### Scenario: Inline helper renders without alt-screen takeover
- **WHEN** the inline terminal helper renders its view
- **THEN** `tea.View.AltScreen` SHALL be `false` and the view SHALL display worktree status, control-plane status, and an interactive menu navigable via arrows, numbers, `Tab`, `Enter`, and `q`/`Esc`

#### Scenario: Quick actions return to refreshed inline menu
- **WHEN** a user runs a quick action (`sync`, `search`, `approve`, `reject`, `done`, or `web`) inside the inline terminal helper
- **THEN** the helper SHALL execute the action, display a concise result, refresh local/control-plane summary, and remain in the inline menu until the user exits with `q`/`Esc`

#### Scenario: Agent launch hands off the native TTY cleanly
- **WHEN** a user chooses to launch an agent (from the current worktree, a linked worktree, or after creating a new feature) in the inline terminal helper
- **THEN** the helper SHALL exit cleanly with a `LaunchAgent` result so `ctx` launches the selected agent (`agy`, `codex`, or `pigo`) directly on the native terminal without an embedded PTY

#### Scenario: Non-TTY invocation prints concise usage without hanging
- **WHEN** `ctx` is invoked with no arguments outside a TTY
- **THEN** `ctx` SHALL print the concise Russian usage summary and exit with code 0

# Capability: tui-cli

## ADDED Requirements

### Requirement: Idiomatic Charm v2 Inline Helper Ergonomics
The inline terminal helper (`internal/tui/inlinehelper`) SHALL adopt Bubble Tea v2 and Lip Gloss v2 inline conventions: reactive light/dark styling via `tea.BackgroundColorMsg` and `lipgloss.LightDark`, persistent scrollback output via `tea.Println`, animated spinner with terminal `ProgressBar`/`ProgramStatus`, real terminal cursor forwarding via `tea.View.Cursor`, Markdown preview via `glamour/v2` in a scrollable `viewport`, and adaptive `bubbles/v2/help` keybindings.

#### Scenario: Adaptive theme reacts to BackgroundColorMsg
- **WHEN** the inline helper receives `tea.BackgroundColorMsg`
- **THEN** it SHALL update its Light/Dark palette without blocking I/O and continue rendering with `AltScreen = false`

#### Scenario: Text inputs expose a real terminal cursor
- **WHEN** the inline helper enters `modeStart` or `modeSearch`
- **THEN** `tea.View.Cursor` SHALL be non-nil and positioned at the active text input coordinates

#### Scenario: Busy operations animate spinner and report terminal progress
- **WHEN** an async action (`sync`, `search`, `approve`, `done`, `check`) is running in the inline helper
- **THEN** the view SHALL render an animated spinner and set `View.ProgressBar` and `View.ProgramStatus` to working state, and emit a `tea.Println` scrollback summary upon completion

#### Scenario: Approval preview renders Markdown in a scrollable viewport
- **WHEN** a user opens a pending proposal or draft specification in `modeApproveDetail`
- **THEN** the helper SHALL render its Markdown body via `glamour/v2` inside a scrollable `viewport`

### Requirement: Interactive Huh v2 Inline Forms for Direct Human Approve/Reject
When `ctx approve` or `ctx reject` is run in an interactive TTY without `--json` or `-y`, `ctx` SHALL present inline `charm.land/huh/v2` selection and confirmation forms (with Markdown preview) while preserving non-interactive output outside a TTY.

#### Scenario: Direct ctx approve in non-TTY preserves scriptable output
- **WHEN** `ctx approve` is run outside a TTY or with `--json` or `-y`
- **THEN** `ctx` SHALL bypass interactive `huh/v2` forms and keep deterministic non-interactive behavior

# Capability: tui-cli

## ADDED Requirements

### Requirement: Simple Human Audit Unlock Command and Inline Helper Action
The `ctx` CLI SHALL provide a single-word human command `ctx unlock [reason]` (with optional reason and interactive `huh/v2` confirmation in a TTY) and an inline helper action when unresolved audit markers exist, while keeping `ctx audit reconcile` working for compatibility.

#### Scenario: Human runs ctx unlock when markers exist
- **WHEN** a developer runs `ctx unlock -y` (or confirms interactively in a TTY) with unresolved audit markers present
- **THEN** `ctx` SHALL reconcile the audit gap with a default or provided reason and clear the unresolved markers

#### Scenario: Inline helper surfaces unresolved audit markers
- **WHEN** unresolved audit markers exist in the local `AuditSpool`
- **THEN** `internal/tui/inlinehelper` SHALL display the blocked marker count and offer an interactive unlock action that reconciles the markers and returns to the refreshed menu

# Capability: tui-cli

## ADDED Requirements

### Requirement: Agent-Drafted Unlock Explanation for Human Confirmation
The `ctx agent` namespace SHALL provide `ctx agent audit explain "<explanation>"` so a local agent can draft a human-readable explanation for unresolved audit markers without unlocking them, and `ctx unlock` plus the inline helper SHALL display and pre-fill that explanation (or a clear marker-based summary) for one-step human confirmation.

#### Scenario: Agent drafts unlock explanation and human confirms with ctx unlock
- **WHEN** an agent runs `ctx agent audit explain "Проверен git status, изменений нет"` and the developer runs `ctx unlock -y`
- **THEN** `ctx agent audit explain` SHALL NOT remove the unresolved markers, and `ctx unlock` SHALL display the drafted explanation, record it in the reconciliation event, clear the markers, and remove the draft note

# Capability: tui-cli

## ADDED Requirements

### Requirement: Codex Auto-Allow Rules for ctx agent Namespace
`ctx` worktree setup (`WriteWorktreeHooks` for `codex`) and local installation (`make install-local`) SHALL install a dedicated `sdd-harness.rules` file with `prefix_rule(..., decision="allow")` entries for `ctx agent` invocations so Codex CLI executes all `ctx agent ...` commands without prompting the user for confirmation.

#### Scenario: Preparing Codex hooks writes git-excluded sdd-harness.rules
- **WHEN** `ctxclient.WriteWorktreeHooks` configures Codex for a worktree
- **THEN** it SHALL write `.codex/rules/sdd-harness.rules` containing `prefix_rule(pattern=["ctx", "agent"], decision="allow")` and exclude `.codex/rules/` in `.git/info/exclude`

# Возможность: tui-cli

## MODIFIED Requirements

### Requirement: Единая финализация задачи командой `ctx agent finish`
Команда `ctx agent finish <slug> --dir <wt> [--commit "<сообщение>"] [--path <путь>...] [--merge] [--cleanup] [--no-sync]` SHALL проверять отсутствие неразрешенного `LOCAL SPEC CHANGED` в фазах `implement` и `review` (отклоняя финализацию до `ctx agent spec repin`), выполнять архивацию и валидацию OpenSpec (если изменение еще не заархивировано), при `--commit` безопасно индексировать проверенные пути без `git add -A` и создавать коммит в ветке фичи, а при `--merge` -- безопасно сливать чистую ветку в чистый основной worktree, запускать `POST /api/v1/sources/sync` и обновление `.context/` основного worktree, и при `--cleanup` -- удалять чистый связанный worktree и слитую ветку.

#### Scenario: ctx agent finish блокируется при неразрешенном LOCAL SPEC CHANGED в implement и review
- **GIVEN** worktree в фазе `implement` или `review`, где `openspec/changes/demo/specs/demo/spec.md` изменен относительно `SpecSHA256`
- **WHEN** запускается `ctx agent finish demo --dir <wt>`
- **THEN** команда завершается ошибкой с указанием `ctx agent spec repin`, не выполняя архивацию и коммит

#### Scenario: Единый цикл финализации из фазы review с архивацией, коммитом и слиянием
- **GIVEN** связанный worktree на ветке `feat/demo` в фазе `review` с измененным кодом, валидным изменением OpenSpec `demo`, untracked-артефактами `.ctx/`/`.context/` и чистым основным worktree на `main`
- **WHEN** запускается `ctx agent finish demo --dir <wt> --commit "feat(demo): завершить фичу" --merge --cleanup`
- **THEN** изменение архивируется и валидируется, все неслужебные файлы (включая архив и обновленный `openspec/specs/`) индексируются точными путями и коммитятся без `.ctx/`/`.context/`, ветка сливается в `main`, запускается `POST /api/v1/sources/sync`, а связанный worktree удаляется

#### Scenario: Восстановление уже заархивированного worktree в фазе spec через ctx agent finish --commit --merge
- **GIVEN** связанный worktree на ветке `feat/demo`, где изменение `demo` уже перенесено в `openspec/changes/archive/`, сессия сброшена в `phase=spec`, а изменения и архив еще не закоммичены
- **WHEN** запускается `ctx agent finish demo --dir <wt> --commit "feat(demo): зафиксировать изменения" --merge --cleanup`
- **THEN** `PreToolUse` разрешает чистую команду `ctx agent finish` (продолжая блокировать сырые `git add`/`git commit`), команда фиксирует проверенные файлы и завершает слияние в `main`

## ADDED Requirements

### Requirement: Безопасность путей, фаз и секретов при коммите в `ctx agent finish`
При использовании `--commit` (и опциональных `--path`) `ctxclient.FinishChange` SHALL проверять все ограничения fail-closed до изменения состояния репозитория и SHALL запрещать:
- коммит незаархивированного активного изменения OpenSpec из фазы `spec`;
- передачу `--path` без непустого `--commit`;
- пути вне границ worktree, `.` или каталоги, содержащие запрещенные файлы;
- индексацию или коммит (включая уже проиндексированные файлы) служебных артефактов harness (`.ctx/`, `.context/`, `.worktrees/`, `.agents/hooks.json`, `.agents/mcp_config.json`, `.codex/`, `.pi-go/`) и чувствительных файлов (`.env`, `.env.*` кроме `.env.example`, `*.pem`, `*.key`, `id_rsa`, `id_ed25519`, `credentials.json`).

#### Scenario: Отказ при попытке коммита незаархивированного изменения из фазы spec
- **GIVEN** worktree в фазе `spec` с активным неархивированным изменением `openspec/changes/demo/`
- **WHEN** запускается `ctx agent finish demo --dir <wt> --commit "feat: bypass"`
- **THEN** команда завершается ошибкой о запрете коммита незаархивированного изменения из фазы `spec`, оставляя `openspec/changes/demo/` нетронутым и не создавая коммит

#### Scenario: Отказ при наличии секрета или служебного артефакта harness в --path, рабочем дереве или индексе
- **GIVEN** worktree в фазе `review` с файлом `.env` (или `.agents/hooks.json` в `--path` / индексе git)
- **WHEN** запускается `ctx agent finish demo --dir <wt> --commit "feat: demo"` (или с `--path .agents`)
- **THEN** команда завершается fail-closed ошибкой с указанием запрещенного пути, не создавая коммит

#### Scenario: Точный коммит по флагам --path без захвата посторонних файлов
- **GIVEN** worktree на ветке `feat/demo` с заархивированным изменением `demo` и двумя измененными файлами `a.txt` и `b.txt`
- **WHEN** запускается `ctx agent finish demo --dir <wt> --commit "feat(demo): add a" --path a.txt`
- **THEN** коммит включает только `a.txt`, а `b.txt` остается незакоммиченным в рабочем дереве

# Capability: tui-cli

## ADDED Requirements

### Requirement: Команды публикации и чтения страниц действий в ctx agent page
The `ctx agent` CLI namespace SHALL provide `ctx agent page create`, `ctx agent page get`, and `ctx agent page list` so an agent in any SDD phase can publish an immutable action page (via single-line flags, `--input`, or `--input-file`), return the full `page_url` to the user in chat, and read back the recorded human choice.

#### Scenario: Публикация страницы через --input-file и чтение ответа через ctx agent page
- **GIVEN** запущенный `control-plane` и JSON-файл описания страницы с заголовком, Markdown-текстом и вариантами выбора
- **WHEN** агент выполняет `ctx agent page create --input-file <path>` и после ответа человека выполняет `ctx agent page get --id <uuid>`
- **THEN** `create` печатает JSON с `id`, `content_sha256`, `status: "open"` и полным `page_url` вида `<base_url>/p/<id>`, а `get` возвращает записанный `response` с выбранными вариантами и комментарием.

#### Scenario: Однострочный вызов ctx agent page разрешен политикой harnessd во всех фазах
- **GIVEN** рабочая сессия `harnessd` в фазе `spec`, `implement` или `review`
- **WHEN** агент вызывает однострочную команду `ctx agent page create ...` или `ctx agent page get --id <uuid>`
- **THEN** `PolicyEngine` распознает ее как чистую команду `ctx agent` и разрешает выполнение без обхода SDD-ворот.

# Capability: tui-cli

## MODIFIED Requirements

### Requirement: Команды публикации и чтения страниц действий в ctx agent page
The `ctx agent` CLI namespace SHALL provide `ctx agent page create`, `ctx agent page get`, `ctx agent page list`, and `ctx agent page wait --id <uuid> [--timeout 10m]` so an agent in any SDD phase can publish an immutable action page, wait asynchronously over `recovery.v1` SSE for the human response (preserving server `Stream-Epoch`, recovering from `409 replay_gap`/`stream_reset`, failing fast on terminal `401`/`403`/`404`/`426`, and rechecking state on reconnect), and immediately wake up with the recorded JSON choice.

#### Scenario: Фоновое ожидание через ctx agent page wait пробуждается сразу после выбора в браузере
- **GIVEN** открытая страница `ActionPage` и запущенная команда `ctx agent page wait --id <uuid> --timeout 10s`
- **WHEN** человек в браузере отправляет выбор на `POST /p/{id}/respond`
- **THEN** `ctx agent page wait` немедленно получает событие `action_page.responded` по SSE, забирает полную запись через `GET /api/v1/pages/{id}`, выводит JSON с `page`, `page_path` и `page_url` и завершается с кодом `0`.

#### Scenario: Немедленный возврат для уже отвеченной страницы и таймаут для открытой
- **GIVEN** уже отвеченная страница `P1` и открытая страница `P2` без ответа
- **WHEN** выполняются `ctx agent page wait --id <P1>` и `ctx agent page wait --id <P2> --timeout 150ms`
- **THEN** для `P1` команда сразу возвращает JSON с ответом и кодом `0`, а для `P2` завершается с ошибкой таймаута.

### Requirement: Frictionless Governance Approval and Web Portal Shortcut
The `ctx` CLI SHALL preserve `ctx approve` and `ctx reject` for governance approvals while removing the legacy `ctx web` Web Portal shortcut, the `Web Portal:` status line in `ctx status`, and the `"web"` menu item in `inlinehelper`, because all browser interactions are served through direct per-action page URLs (`/p/{id}` and `/review/{id}`).

#### Scenario: Удаление ctx web и строки Web Portal при сохранении ctx approve и ctx reject
- **GIVEN** собранный бинарник `ctx` после удаления legacy Web-панели
- **WHEN** пользователь запускает `ctx status` или просматривает `ctx --help`
- **THEN** вывод не содержит команды `web` и строки `Web Portal:`, а команды `ctx approve`, `ctx reject` и `ctx agent page` продолжают работать.

# Capability: tui-cli

## ADDED Requirements

### Requirement: Фиксация проверенного изменения внутри финализации
После подтверждения финализации команда `ctx agent finish` SHALL проверять соответствие рабочего дерева и индекса Git проверенному снимку ревью (`HEAD`, ветка, пути, типы и содержимое файлов), создавать локальный коммит строго из проверенных файлов и производных файлов архива OpenSpec, продолжать запрошенное слияние в чистый `main` и честно сообщать фактически пройденные этапы слияния, синхронизации и очистки.

#### Scenario: Проверенная ветка
- **GIVEN** утвержденная спецификация, завершенные задачи, успешные проверки и зафиксированный через `ctx agent diff` снимок ревью ветки
- **WHEN** пользователь выбирает завершение со слиянием (`ctx agent finish <slug> --dir <wt> --commit "..." --merge --cleanup`)
- **THEN** финализация архивирует изменение, фиксирует только проверенные файлы снимка и производные файлы архива, сливает коммит в чистый `main`, удаляет чистый worktree/ветку и сообщает реальные результаты слияния и синхронизации.

#### Scenario: Архив уже создан
- **GIVEN** изменение уже архивировано, привязка очищена и в ветке остались незакоммиченные файлы
- **WHEN** пользователь запускает финализацию после ревью точного текущего diff либо без зафиксированного снимка ревью
- **THEN** при наличии совпадающего снимка команда использует существующий архив и фиксирует проверенное состояние без повторного применения дельт, а при отсутствии проверенного снимка останавливается до коммита и слияния с сохранением пользовательских изменений.

#### Scenario: Состояние отличается от рассмотренного
- **GIVEN** после ревью изменились `HEAD`, ветка, содержимое, тип/режим или набор файлов либо в индексе Git присутствует посторонняя запись
- **WHEN** запущена финализация `ctx agent finish`
- **THEN** команда отказывает до архивации, коммита и слияния, сохраняет все пользовательские изменения в рабочем дереве и индексе и указывает точную причину отказа.

#### Scenario: Частичный сбой и повтор
- **GIVEN** Git-хук отклонил коммит, либо возник конфликт слияния с `main`, либо слияние состоялось, но синхронизация/очистка не завершились
- **WHEN** пользователь получает отчет и повторяет `ctx agent finish` после устранения причины
- **THEN** при отказе Git-хука индекс очищается от добавленных командой путей с сохранением правок, при конфликте `main` остается чистым, а ветка и коммит сохраняются, при повторе после коммита или слияния второй коммит не создается, а сообщение об успешной синхронизации выводится только после фактического подтверждения.

# Capability: tui-cli

## ADDED Requirements

### Requirement: Команды почты задач `ctx agent mail`, `ctx inbox` и индикатор входящих в `ctx agent brief`
The `ctx` CLI SHALL provide non-interactive commands `ctx agent mail send|reply|inbox|thread|wait`, human command `ctx inbox`, optional addressing flags (`--to`, `--ref`, `--version`, `--capability`, `--audience`, `--parent`) on `ctx agent page create`, and an open inbox counter in `ctx agent brief` read from PostgreSQL via `control-plane` so that agent sessions recover unanswered and answered mail even after SSE disconnects.

#### Scenario: Чтение входящих, переписки и ожидание ответа после обрыва SSE
- **GIVEN** в `control-plane` есть адресованный текущему участнику вопрос и ответ в треде задачи `task_id`
- **WHEN** вызываются `ctx agent mail inbox`, `ctx agent mail thread --task-id <id>`, `ctx agent mail wait --task-id <id>` (при временно отключенном или переподключающемся SSE) и `ctx agent brief`
- **THEN** `ctx agent mail inbox` и `ctx agent brief` показывают актуальные входящие из БД, `ctx agent mail thread` выводит реплики с явной маркировкой `untrusted_content` и привязкой к версии требования, а `ctx agent mail wait` корректно возвращает уже записанный ответ при старте или переподключении.

# Capability: tui-cli

## ADDED Requirements

### Requirement: Команда `ctx agent page close` и завершение `ctx agent page wait` при закрытии страницы
When an agent invokes `ctx agent page close --id <uuid> [--reason "..."]`, `ctx` SHALL call `POST /api/v1/pages/{id}/close` and print the closed page JSON summary; and when `ctx agent page wait --id <uuid>` observes `status == "closed"`, it SHALL return the page JSON immediately instead of waiting until timeout.

#### Scenario: Закрытие устаревшей страницы через CLI и выход из wait
- **GIVEN** открытая страница `ActionPage` в `control-plane`
- **WHEN** агент выполняет `ctx agent page close --id <uuid> --reason "Подтверждено в чате"`, а затем вызывает `ctx agent page wait --id <uuid>`
- **THEN** `close` возвращает JSON со статусом `closed` и `close_reason`, а `wait` немедленно завершается и выводит JSON закрытой страницы.
