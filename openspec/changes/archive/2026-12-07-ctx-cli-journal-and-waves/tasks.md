# Tasks: ctx-cli-journal-and-waves

- [x] 1. Перенести и интегрировать файлы Волны C (`600a436`) с объединением `internal/openspec/wave_dag.go` (`AnalyzeActiveWavesAcrossRoots` + `AnalyzeWaveMetadata`), `cmd/ctx/main.go` и `cmd/ctx/agent_cmd.go`
- [x] 2. Перенести и интегрировать файлы Волны A (`bfbda34`) с объединением `internal/ctxclient/workflow.go`, `cmd/ctx/main.go` и `cmd/ctx/agent_cmd.go`
- [x] 3. Прогнать полную верификацию (`ctx agent check`, `go build ./...`, `ctx agent spec validate`, аудит `cmd/harness-hook`) и слить в `main` через `ctx agent finish --commit --merge --cleanup`
