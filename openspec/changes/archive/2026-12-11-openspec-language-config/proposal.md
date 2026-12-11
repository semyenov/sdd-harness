# Предложение: Настраиваемый язык спецификаций OpenSpec и перевод базовых спецификаций на русский

## Why

Сейчас половина базовых спецификаций в `openspec/specs/` написана на русском языке, а другая половина -- на английском. При этом в `openspec/config.yaml` нет поля выбора языка спецификаций, генератор каркаса (`ScaffoldOpenSpecChange`) всегда создает англоязычные шаблоны `proposal.md`, `design.md`, `tasks.md` и `specs/<cap>/spec.md`, а `ctx init` и `ctx spec` не позволяют выбрать или переключить язык. Из-за этого новые и старые спецификации продолжают смешиваться по языку.

## What Changes

1. Добавить в `openspec/config.yaml` и `openspec.Config` настраиваемое поле `language` со значениями `ru` или `en` (при отсутствии поля сохраняется обратная совместимость с `en`).
2. Добавить выбор и переключение языка в CLI:
   - флаг `--lang` (`--language`) в `ctx init` для записи или обновления `language` в `openspec/config.yaml`;
   - флаг `--lang` в `ctx agent start` для явного переопределения языка каркаса изменения;
   - подкоманду `ctx spec lang [ru|en]` и `ctx agent spec lang [ru|en]` для чтения и переключения языка в `openspec/config.yaml` без потери остальных секций и комментариев.
3. Локализовать генерацию шаблонов OpenSpec (`ScaffoldOpenSpecChange` / `ScaffoldOpenSpecChangeWithLang`) и черновика `AGENTS.md` (`GenerateDiscoverDrafts`) под выбранный язык (`ru` и `en`), обновив `IsScaffoldSpecPlaceholder` для распознавания плейсхолдеров на обоих языках.
4. Добавить валидацию поля `language` и проверку соответствия языка текста спецификаций в `internal/openspec` (`ValidateChange` и `ValidateAllActive`), сохраняя обязательные структурные маркеры OpenSpec (`## ADDED|MODIFIED|REMOVED Requirements`, `### Requirement:`, `#### Scenario:`, глаголы RFC 2119 и `GIVEN`/`WHEN`/`THEN`).
5. Включить `language: ru` в `openspec/config.yaml` репозитория `sdd-harness` и перевести все базовые спецификации в `openspec/specs/*/spec.md` на русский язык.

## Boundaries & Constraints

- **Always:** Сохранять чистый Go 1.26+, два бинарника `cmd/ctx` и `cmd/ctx-serve`, обратную совместимость для репозиториев без поля `language` в `openspec/config.yaml`, структурные маркеры `ValidateSpecMarkdown` (RFC 2119 и `GIVEN`/`WHEN`/`THEN`) и герметичность всех тестов (`t.TempDir()`, `CTX_HOME`).
- **Ask First:** Расширение списка поддерживаемых языков сверх `ru` и `en`, изменение структурных маркеров RFC 2119 или схемы API CTX Hub.
- **Never:** Удалять или сокращать требования и сценарии при переводе `openspec/specs/`, перезаписывать пользовательские секции `openspec/config.yaml` при смене языка или обходить гейты `ctx agent spec validate`.

## Non-Goals

- Перевод исторических архивных изменений в `openspec/changes/archive/`.
- Интернационализация всех сообщений Web UI или API CTX Hub.
- Поддержка дополнительных языков кроме `ru` и `en` в рамках данного изменения.
