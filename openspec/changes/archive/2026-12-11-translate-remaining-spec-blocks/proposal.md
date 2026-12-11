# Предложение: Перевод 3 оставшихся англоязычных блоков требований на русский язык

## Why

В момент слияния `openspec-language-config` в `main` параллельно приехали 3 новых англоязычных блока требований (2 в `openviking-and-context-pack/spec.md` из `f41c9718` и 1 в `ctx-cli-and-home/spec.md` из `e7a501b4`). Необходимо перевести их на русский, чтобы все 100% требований во всех 53 файлах `openspec/specs/*/spec.md` соответствовали `language: ru`.

## What Changes

- Перевести на русский 2 требования в `openspec/specs/openviking-and-context-pack/spec.md` (`Полноглубинное сканирование Tree...`, `Защита от усеченного дерева...`).
- Перевести на русский 1 требование в `openspec/specs/ctx-cli-and-home/spec.md` (`Read-only предпроверка конфликтов merge-tree...`).

## Boundaries & Constraints

- **Always:** Сохранять 100% требований, сценариев, глаголов RFC 2119 и `GIVEN`/`WHEN`/`THEN`, не меняя Go-код.
- **Ask First:** Любые изменения кода или контрактов.
- **Never:** Удалять или сокращать требования и сценарии.

## Non-Goals

- Изменение production-кода или исторических архивов `openspec/changes/archive/`.
