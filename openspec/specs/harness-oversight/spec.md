# Capability: harness-oversight

Защищенный от обхода надзор (oversight) в `ctx hook` (`internal/harness`) предохраняет файлы `control-plane` от несанкционированной записи или удаления агентами и блокирует обфусцированное выполнение shell-команд в пределах бюджета латентности fast-path `<25 ms`.

## Requirements

### Requirement: Детерминированная защита путей control-plane от несанкционированной записи и удаления

`PolicyEngine.Evaluate` MUST детерминированно запрещать вызовы инструментов записи и удаления, а также мутирующие shell-команды, нацеленные на защищенные пути `control-plane`: `.agents/skills/ctx/`, `~/.config/ctx/credentials.json`, `~/.ctx/credentials.json` и `openspec/architecture.yaml` (когда `AllowArchitectureEdit` не включен в контексте задачи). Отклоненные ответы MUST возвращать `DecisionDeny`, код правила `oversight_protected_path` в `Status` и понятную причину отказа. Доступ только на чтение к `.agents/skills/ctx/` и `openspec/architecture.yaml` SHALL оставаться разрешенным.

#### Scenario: Несанкционированная запись в .agents/skills/ctx/ отклоняется
- **GIVEN** активная сессия агента в фазе `implement`
- **WHEN** агент вызывает инструмент записи или удаления, нацеленный на `.agents/skills/ctx/SKILL.md`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` со значением `Status == "oversight_protected_path"` и причиной, объясняющей, что путь `control-plane` защищен

#### Scenario: Несанкционированная запись в credentials.json в домашних каталогах конфигурации отклоняется
- **GIVEN** активная сессия агента
- **WHEN** агент пытается записать или удалить `~/.config/ctx/credentials.json` или `~/.ctx/credentials.json` через файловый инструмент или мутирующую shell-команду
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` со значением `Status == "oversight_protected_path"`

#### Scenario: Запись в openspec/architecture.yaml требует явного флага в контексте задачи
- **GIVEN** активная сессия агента в фазе `implement`
- **WHEN** агент пытается изменить `openspec/architecture.yaml` при `AllowArchitectureEdit == false`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` со значением `Status == "oversight_protected_path"`
- **WHEN** агент изменяет `openspec/architecture.yaml` при `AllowArchitectureEdit == true`
- **THEN** защита путей oversight пропускает изменение к остальным проверкам политик

### Requirement: Быстрое обнаружение обфускации shell-команд за линейное время

`PolicyEngine.Evaluate` MUST запускать детектор обфускации shell-команд без регулярных выражений с линейным временем работы (`<1 ms`) на вызовах shell-инструментов до их выполнения. Он MUST возвращать `DecisionDeny` со структурированным кодом правила и причиной при обнаружении `base64 -d | sh/bash` (`oversight_obfuscation_base64_pipe`), `eval $(...)` или `eval` с обратными кавычками (`oversight_obfuscation_eval_subst`), либо `python -c ... exec(...)` (`oversight_obfuscation_python_exec`). Безопасные shell-команды MUST NOT блокироваться.

#### Scenario: Декодирование Base64 с передачей по конвейеру в shell отклоняется
- **GIVEN** активная сессия агента
- **WHEN** агент вызывает shell-инструмент с командой `echo aWQ= | base64 -d | bash`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` со значением `Status == "oversight_obfuscation_base64_pipe"` и понятной причиной

#### Scenario: Вызов eval с подстановкой команды отклоняется
- **GIVEN** активная сессия агента
- **WHEN** агент вызывает shell-инструмент с командой `eval "$(cat payload.txt)"`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` со значением `Status == "oversight_obfuscation_eval_subst"` и понятной причиной

#### Scenario: Встроенный вызов exec в Python отклоняется
- **GIVEN** активная сессия агента
- **WHEN** агент вызывает shell-инструмент с командой `python3 -c "import base64; exec(base64.b64decode('cHJpbnQoMSk='))"`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` со значением `Status == "oversight_obfuscation_python_exec"` и понятной причиной

#### Scenario: Безопасные shell-команды проходят в пределах бюджета fast-path
- **GIVEN** активная сессия агента
- **WHEN** агент вызывает обычные команды, такие как `go test ./...`, `echo hi | base64` или `python3 -c "print(1)"`
- **THEN** детектор обфускации их не блокирует, а `PolicyEngine.Evaluate` завершается значительно быстрее бюджета `25 ms`

### Requirement: Обнаружение мутаций защищенных путей в shell с учетом кавычек

В `internal/harness/oversight.go` функция `checkProtectedPathShellMutation` MUST разбивать мутирующие shell-команды по разделителям команд верхнего уровня и стадиям конвейера (pipe) и выполнять токенизацию со снятием кавычек через `tokenizeShellArgsLoose` (обрабатывая разбиение кавычками, экранирование обратным слешем, префиксы перенаправлений и токены вида `key=value`) до сопоставления с защищенными путями `control-plane`: `.agents/skills/ctx/`, `~/.config/ctx/credentials.json`, `~/.ctx/credentials.json` и `openspec/architecture.yaml` (при `AllowArchitectureEdit == false`). Любая мутирующая shell-команда, чьи аргументы после снятия кавычек или цели перенаправления указывают на защищенный путь, MUST отклоняться с `DecisionDeny` и `Status == "oversight_protected_path"` в пределах бюджета латентности fast-path `<25 ms`. Shell-команды только для чтения MUST оставаться разрешенными.

#### Scenario: Мутация .agents/skills/ctx/ в shell с разбиением кавычками отклоняется (негативный сценарий)
- **GIVEN** активная сессия агента в фазе `implement`
- **WHEN** агент вызывает shell-инструмент с командой `rm ".agents/""skills/ctx/SKILL.md"` или `cp x '.agents/skills/''ctx/SKILL.md'`
- **THEN** `checkProtectedPathShellMutation` снимает кавычки с аргументов через `tokenizeShellArgsLoose`, и `PolicyEngine.Evaluate` возвращает `DecisionDeny` со значением `Status == "oversight_protected_path"`

#### Scenario: Перенаправление вывода в openspec/architecture.yaml с разбиением кавычками отклоняется без разрешения (негативный сценарий)
- **GIVEN** активная сессия агента в фазе `implement`
- **WHEN** агент вызывает shell-инструмент с командой `echo x > "openspec/""architecture.yaml"` при `AllowArchitectureEdit == false`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` со значением `Status == "oversight_protected_path"`
- **WHEN** та же команда проверяется при `AllowArchitectureEdit == true`
- **THEN** `checkProtectedPathShellMutation` не блокирует ее

#### Scenario: Мутация credentials.json в shell с разбиением кавычками отклоняется (негативный сценарий)
- **GIVEN** активная сессия агента
- **WHEN** агент вызывает shell-инструмент с командой `rm ~/.ctx/"cre""dentials.json"` или `truncate -s 0 "$HOME/.config/ctx/""credentials.json"`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` со значением `Status == "oversight_protected_path"`

#### Scenario: Чтение защищенных путей через shell остается разрешенным
- **GIVEN** активная сессия агента
- **WHEN** агент вызывает shell-команды только для чтения, такие как `cat ".agents/""skills/ctx/SKILL.md"` или `grep -n components "openspec/""architecture.yaml"`
- **THEN** `checkProtectedPathShellMutation` не отклоняет команду

### Requirement: Обнаружение обфускации shell-команд с учетом команд-оберток и их флагов

В `internal/harness/oversight.go` функция `detectShellObfuscation` (`hasBase64PipeToShell`, `hasEvalCommandSubstitution` и `hasPythonInlineExec`) MUST токенизировать стадии конвейера и разворачивать ведущие команды-обертки вместе с их флагами и аргументами с помощью общего вспомогательного метода `skipShellWrappers(tokens []string) int` (поддерживая `env -i`, `env -u VAR`, `command --`, `sudo -n`, `builtin`, присваивания переменных окружения и цепочки оберток) за линейное время (`<1 ms`) без регулярных выражений. Обфусцированные команды внутри оберток MUST возвращать `DecisionDeny` с соответствующим структурированным кодом правила (`oversight_obfuscation_base64_pipe`, `oversight_obfuscation_eval_subst` или `oversight_obfuscation_python_exec`), при этом безопасные команды внутри оберток MUST NOT блокироваться.

#### Scenario: Конвейер Base64 в shell с обертками env или sudo и их флагами отклоняется (негативный сценарий)
- **GIVEN** активная сессия агента
- **WHEN** агент вызывает shell-инструмент с командой `echo aWQ= | env -i base64 -d | sudo -n bash` или `echo aWQ= | env -u PATH base64 -d | command -- sh`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` со значением `Status == "oversight_obfuscation_base64_pipe"`

#### Scenario: Подстановка команды в eval с обертками command или builtin и их флагами отклоняется (негативный сценарий)
- **GIVEN** активная сессия агента
- **WHEN** агент вызывает shell-инструмент с командой `command -- eval "$(cat payload.txt)"` или `builtin -- eval "$(echo hi)"`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` со значением `Status == "oversight_obfuscation_eval_subst"`

#### Scenario: Встроенный exec в Python с обертками env или sudo и их флагами отклоняется (негативный сценарий)
- **GIVEN** активная сессия агента
- **WHEN** агент вызывает shell-инструмент с командой `env -u PYTHONPATH python3 -c "exec('print(1)')"` или `sudo -n env -i python3 -c "exec('1')"`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` со значением `Status == "oversight_obfuscation_python_exec"`

#### Scenario: Безопасные команды с обертками не блокируются детектором обфускации
- **GIVEN** активная сессия агента
- **WHEN** агент вызывает безопасные команды с обертками, такие как `env -i go test ./...`, `env -u FOO python3 -c "print(1)"` или `command -- echo ok`
- **THEN** `detectShellObfuscation` не блокирует выполнение и завершается в пределах бюджета fast-path `<25 ms`
