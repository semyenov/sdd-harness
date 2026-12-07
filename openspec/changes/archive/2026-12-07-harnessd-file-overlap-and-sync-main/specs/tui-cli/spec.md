# Capability Delta: tui-cli

## ADDED Requirements

### Requirement: Peer-видимость затронутых файлов в `ctx agent brief` и сброс снимка ревью / авто-перевод фазы в `ctx agent merge-sync`
`ctx agent brief` (`BuildBrief`) SHALL include `task_id` and up to 6 non-ignored touched file paths (`touched_files`, relative to `main`/`master` and working tree) for each linked feature worktree so agents can detect overlaps and coordinate via `ctx agent mail` before editing. Additionally, `ctx agent merge-sync` (`MergeSyncWorktree`) SHALL clear any stale `ReviewSnapshot` upon clean merge, `--continue` completion, or conflict pause, refresh `.ctx/brief.md` best-effort after a completed merge, and automatically transition `.ctx/session.json` from `phase=review` to `phase=implement` (`SwitchedToImplement=true`) when unresolved merge conflicts remain inside the feature worktree.

#### Scenario: Чистый `merge-sync` сбрасывает устаревший `ReviewSnapshot`, а `ctx agent brief` показывает `task_id` и `touched_files` соседа
- **GIVEN** связанный worktree `feat/demo` с привязанным `task_id` изменил `feature.go`, имеет сохраненный `ReviewSnapshot` и отстал от `main` на 1 непересекающийся коммит
- **WHEN** вызывается `BuildBrief` из другого worktree и `MergeSyncWorktree` (`ctx agent merge-sync --dir <wt>`) для `feat/demo`
- **THEN** `BuildBrief` включает `task_id` и `feature.go` в `linked_worktrees`, а `MergeSyncWorktree` возвращает `Status="merged"`, очищает устаревший `ReviewSnapshot` и оставляет `main` нетронутым

#### Scenario: Конфликт при `merge-sync` из `phase=review` сбрасывает `ReviewSnapshot` и переводит worktree в `phase=implement`
- **GIVEN** связанный worktree `feat/conflict` в `phase=review` с сохраненным `ReviewSnapshot` и коммитом в `shared.go`, конфликтующим с новым коммитом в `main`
- **WHEN** вызывается `MergeSyncWorktree` (`ctx agent merge-sync --dir <wt>`)
- **THEN** возвращается `Status="conflicts"`, `ConflictFiles=["shared.go"]` и `SwitchedToImplement=true`, устаревший `ReviewSnapshot` очищается, `.ctx/session.json` переводится в `phase=implement`, маркеры конфликта остаются внутри `feat/conflict`, а `main` остается чистым
