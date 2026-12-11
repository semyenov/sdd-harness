# Delta Spec: harness-daemon-and-hooks

## ADDED Requirements

### Requirement: Атомарный конкурентный захват локального worktree lease без data race и инверсии времени

При одновременных мутирующих вызовах `PreToolUse` к одному worktree `Engine.CheckAndClaimWorktreeLease` (`internal/harness/leases.go`) и `Engine.updateSessionActivityAndPresence` (`internal/harness/engine_presence.go`) MUST выполнять проверку конфликта владения, переход локального владельца и снятие текущей метки времени (`time.Now().UTC()`) строго внутри одной критической секции `Engine.mu.Lock()`, сохраняя монотонность `SessionBinding.LastActiveAt` (не допуская отката времени назад). Когда `N >= 2` конкурентных мутирующих вызовов `PreToolUse` с валидными `Agent` и `SessionID` поступают на свободный worktree либо на worktree с claim-ready локальным lease (`ctx-cli-*` или generic `agent` takeover), `Engine.Handle` MUST пропустить ровно одного претендента (`DecisionAllow`), атомарно закрепить локальное владение (`LastAgentKind`, `LastHookSessionID`, `IsBusy=true`, `LeaseReleased=false`) за победившей сессией, вызвать callback `OnLeaseDirty` для факта захвата и отклонить все остальные `N-1` вызовов в режиме fail-closed (`DecisionDeny`, `Status="lease_conflict"`) без утечки абсолютного пути ФС хоста. Для исключения гонок данных при параллельной работе `Engine.Handle` MUST читать `e.cb.AuditSpool` строго под `e.mu.Lock()` (согласованно с `Engine.SetAuditSpool`), а `Engine.SessionsSnapshot` MUST обнулять Engine-owned ссылочные поля (`LastHubSpecs`, `LastHubProposals`, `PendingNotices`, `PendingPageDecisions`, `AgentWrittenHashes`, `ObservedFileHashes`, `AgentWriteSeqs`) на возвращаемых копиях `SessionBinding`.

#### Scenario: Конкурентный захват свободного worktree пропускает ровно одного победителя и фиксирует владельца
- **GIVEN** свободный feature worktree в фазе `implement` с `.ctx/session.json` без активного локального владельца и настроенным `OnLeaseDirty`
- **WHEN** `N >= 2` параллельных агентских сессий (`agy`, `codex`, `pi-go`) с различными непустыми `SessionID` одновременно вызывают `Engine.Handle` с мутирующим `EventPreTool` (`edit_file`)
- **THEN** ровно один вызов возвращает `DecisionAllow`, остальные `N-1` вызовов возвращают `DecisionDeny` со статусом `lease_conflict` и подсказкой `ctx agent lease takeover --key` без пути ФС хоста
- **AND** `OnLeaseDirty` вызывается для факта захвата, а активным владельцем в `SessionsSnapshot` закрепляется именно победившая сессия
- **AND** повторный мутирующий вызов победителя возвращает `DecisionAllow`, а повторный вызов любого проигравшего возвращает `DecisionDeny` (`lease_conflict`)

#### Scenario: Конкурентный захват claim-ready CLI lease пропускает ровно одну реальную IDE-сессию
- **GIVEN** worktree в фазе `implement`, локальный владелец которого находится в claim-ready состоянии (`ctx-cli-*` либо generic `agent` takeover с worktree `SessionID`)
- **WHEN** 8 параллельных реальных IDE-сессий с уникальными `SessionID` одновременно выполняют мутирующий `EventPreTool`
- **THEN** ровно одна IDE-сессия перехватывает локальное владение и получает `DecisionAllow`, а остальные 7 сессий отклоняются с `DecisionDeny` (`lease_conflict`)

#### Scenario: Параллельные Handle, SessionsSnapshot, SetAuditSpool, SyncRemoteLeases и HandleRemoteLeaseEvent выполняются без data race
- **GIVEN** экземпляр `Engine` с активной сессией worktree и включенным детектором гонок `-race`
- **WHEN** конкурентные горутины одновременно вызывают `Engine.Handle` (`EventPreTool`), `SessionsSnapshot`, `SetAuditSpool`, `SyncRemoteLeases`, `HandleRemoteLeaseEvent` и атомарно обновляют `.ctx/session.json` на диске
- **THEN** все вызовы завершаются без предупреждений Go race detector и без паник, а копии из `SessionsSnapshot` не разделяют изменяемые map/slice с внутренним состоянием `Engine`

#### Scenario: Конкурентный запрос с пустым SessionID не захватывает lease и отклоняется fail-closed (negative)
- **GIVEN** worktree в фазе `implement`, в котором валидная сессия конкурирует с запросом `EventPreTool` с пустым `SessionID`
- **WHEN** валидная сессия захватывает worktree и поступает мутирующий `EventPreTool` с пустым `SessionID`
- **THEN** запрос с пустым `SessionID` никогда не закрепляет локальное владение и при активном владельце отклоняется fail-closed с `DecisionDeny` (`lease_conflict`)

#### Scenario: Активный удаленный lease другого актора блокирует всех локальных конкурентов (negative)
- **GIVEN** worktree в фазе `implement` без локального владельца и кэшированный через `SyncRemoteLeases` активный неистекший удаленный lease другого актора (`dev-2`) для этого `worktree_key`
- **WHEN** 8 локальных агентских сессий актора `dev-1` одновременно вызывают `Engine.Handle` с мутирующим `EventPreTool`
- **THEN** все 8 вызовов отклоняются с `DecisionDeny` (`status="lease_conflict"`, 0 разрешений) и локальное владение не захватывается ни одной сессией

### Requirement: Детерминированная стресс-проверка конкурентного захвата lease под `-race`

Тест `TestConcurrentMutatingPreToolAutoClaimNoRace` и сопутствующие тесты конкурентного захвата lease в `internal/harness/leases_test.go` MUST быть полностью герметичными (`t.TempDir()`, без обращения к хостовому `~/.ctx` или рабочим `.worktrees/`), MUST NOT использовать `time.Sleep` для маскировки гонок и MUST выполнять многократные барьерно-синхронизированные раунды конкуренции, стабильно проходя серию повторных прогонов `go test -race -count=15` с проверкой пост-инвариантов владения.

#### Scenario: Многократный прогон TestConcurrentMutatingPreToolAutoClaimNoRace под -race стабильно проходит без гонок
- **GIVEN** усиленный многораундовый тест `TestConcurrentMutatingPreToolAutoClaimNoRace` в `internal/harness/leases_test.go`
- **WHEN** выполняется команда `go test -race -count=15 -run TestConcurrentMutatingPreToolAutoClaimNoRace ./internal/harness/...`
- **THEN** все 15 прогонов завершаются с кодом возврата `0`, без предупреждений data race и с выполнением инварианта `allows == 1 && conflicts == 1` на каждом раунде

#### Scenario: Повторный мутирующий вызов проигравшего конкурента отклоняется после завершения гонки (negative)
- **GIVEN** завершенный раунд `TestConcurrentMutatingPreToolAutoClaimNoRace`, в котором одна из двух сессий победила и захватила worktree
- **WHEN** проигравшая сессия немедленно выполняет повторный мутирующий вызов `EventPreTool` (`edit_file`)
- **THEN** движок стабильно возвращает `DecisionDeny` со статусом `lease_conflict` и не перезаписывает владельца worktree
