# Возможность: remote-sdd-harness

## ADDED Requirements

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
