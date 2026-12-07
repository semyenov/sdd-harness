## ADDED Requirements

### Requirement: CLI поддержка уровней гейтов L0-L3, аннотаций и пост-мердж рассылки L0 для соседних worktree
`ctx` CLI MUST поддерживать выбор уровня гейта при создании и фильтрации страниц (`ctx agent page create --gate L1|L2|L3`, `ctx agent page list --gate`), отправку L0-уведомлений (`ctx agent mail post --kind status_note` и `ctx agent mail send --kind status_note`), фильтрацию `ctx agent mail inbox --gate`, вывод `annotations[]` в `ctx agent page get|wait`, а также best-effort рассылку L0 `status_note` активным соседним worktree при `ctx agent finish --merge`.

#### Scenario: Создание страниц с уровнем гейта, отправка L0 status_note и чтение аннотаций через CLI
- GIVEN запущен control-plane с поддержкой Волны 3
- WHEN агент выполняет `ctx agent page create --gate L1 ...`, `ctx agent mail post --kind status_note ...`, `ctx agent mail inbox --gate L3` и `ctx agent page get --id <id>`
- THEN CLI передает `gate_level`, отправляет неблокирующее `status_note`, фильтрует входящие по `gate` и возвращает `gate_level` и `response.annotations` в JSON-выводе

#### Scenario: Пост-мердж рассылка L0 status_note активным соседним worktree при ctx agent finish --merge
- GIVEN в репозитории есть завершаемый worktree `feat/wave-a` и активный соседний worktree `feat/wave-b` с привязанным `TaskID`, причем обе ветки правят общий файл
- WHEN выполняется `ctx agent finish wave-a --merge`
- THEN после слияния `feat/wave-a` в `main` клиент в режиме fail-open отправляет в тред `feat/wave-b` идемпотентное L0-сообщение `kind=status_note` о продвижении `main` с указанием конфликтующего файла по `git merge-tree`
