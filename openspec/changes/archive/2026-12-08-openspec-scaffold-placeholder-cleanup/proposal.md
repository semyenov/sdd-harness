# Proposal: Очистка шаблонных заглушек в `openspec/specs/` и защита `ArchiveChange` (`openspec-scaffold-placeholder-cleanup`)

## Why

При создании изменения через `ctx agent start <slug>` автоматически генерируется шаблонный файл `openspec/changes/<slug>/specs/<slug>/spec.md` со строкой `"The system SHALL implement <slug> as specified in this change."`. Когда разработчик или агент пишет реальную дельта-спецификацию в существующую capability (`specs/<existing-capability>/spec.md`), при `ctx agent finish` функция `openspec.ArchiveChange` безусловно архивирует в `openspec/specs/` **оба** каталога, засоряя `openspec/specs/` пустыми заглушками (сейчас накопилось 21 чисто-шаблонный файл и 2 смешанных файла с шаблонным блоком в начале).

## What Changes

- В `internal/openspec/openspec.go`:
  - Добавить `IsScaffoldSpecPlaceholder(content string) bool` для надежного определения нетронутой шаблонной дельта-спецификации (ровно 1 `### Requirement:` + маркеры шаблона `ScaffoldOpenSpecChange`).
  - В `ArchiveChange` выполнять двухпроходную архивацию `specs/*`: если в изменении есть хотя бы одна реальная дельта-спецификация (`!isPlaceholder`), пропускать нетронутые шаблонные заглушки при слиянии в `openspec/specs/` и удалять их из `specs/` перед переносом в `archive/`.
- Удалить 21 чисто-шаблонный файл-заглушку из `openspec/specs/` и аккуратно убрать шаблонный блок (строки 5–11) из 2 смешанных файлов (`harnessd-merge-audit-and-spec-ergonomics/spec.md` и `ov-sdk-transport-and-resilience/spec.md`), сохранив все реальные требования.
- В `internal/openspec/openspec_test.go` добавить юнит-тесты на пропуск шаблонной заглушки при наличии реальной дельты и на сохранение смешанных спецификаций с добавленными требованиями.

## Non-Goals

- Изменение поведения `ArchiveChange` для legacy-изменений/тестов, в которых нет ни одной реальной дельты (сохраняем обратную совместимость).
