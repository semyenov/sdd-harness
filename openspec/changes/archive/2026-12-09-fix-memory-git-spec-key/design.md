# Design

## Architecture

У атомарного импорта MemoryStore нет аргумента области репозитория, поэтому применяем существующий ключ для области по умолчанию. Вычисляем ключ один раз и переиспользуем при идемпотентном повторе, чтении прежней ревизии и записи. Сохраняем обновление материала и спецификации под одной блокировкой. Повтор перехода возвращает актуальную хранимую запись, следуя существующему поведению чтения при дедупликации.

## Code Map

- `internal/store/memory_reliability.go` — `CommitSourceVersion`.
- `internal/store/multirepo_memory.go` и существующий `specKey` — контракт чтения и общего ключа.
- Тесты `internal/store` — запись, изоляция и повтор перехода.
- `internal/sources/git/sync_test.go` — существующий сценарий обновления ревизии и закрытия страницы.

## Spec Change Log

## Review Triage Log

- 2026-12-09, проход 1. intent_gap=0, bad_spec=0, patch=2 (low), defer=1 (medium), reject=0. Addressed: атомарное создание использует тип спецификации по умолчанию, а тесты проверяют отсутствие новой ревизии при том же SHA и сохранность содержимого именованной записи.
- Отложено: в PGStore атомарный импорт ищет строку спецификации по slug без repo_name. Изменение ограничено MemoryStore.

## Verification Strategy

1. Тест MemoryStore проверяет доступность импортированной спецификации, неизменность одноимённой записи именованного репозитория и отсутствие новой ревизии при повторе перехода.
2. Запустить `go test -race -count=1 -run '^TestSyncAutoClosesStaleSpecApprovePages$' ./internal/sources/git` и тесты `internal/store` с race detector.
3. Выполнить `make check`, `ctx agent check`, `ctx agent arch check` и валидацию OpenSpec. После финализации исправления перенести обновлённый main в worktree go-maintainability-and-tests и повторить его проверки.
