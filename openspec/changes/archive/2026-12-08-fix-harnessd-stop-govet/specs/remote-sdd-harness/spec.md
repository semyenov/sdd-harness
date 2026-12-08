# Capability: remote-sdd-harness

## ADDED Requirements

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
