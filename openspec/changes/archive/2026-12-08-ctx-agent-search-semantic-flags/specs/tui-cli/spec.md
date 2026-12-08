# Capability: tui-cli

## ADDED Requirements

### Requirement: Семантические флаги поиска в `ctx agent search`
Команда `ctx agent search` SHALL поддерживать те же флаги фильтрации и семантического поиска, что и `ctx search`: `--mode` (`hybrid`, `fts`, `semantic`, по умолчанию `hybrid`), `--target-uri` и `--min-score`, передавая их в `GET /api/v1/search` через `ctxclient.SearchWithOptions`.

#### Scenario: `ctx agent search` пробрасывает `--mode`, `--target-uri` и `--min-score`
- **GIVEN** запущенный `control-plane` (или тестовый HTTP-сервер `/api/v1/search`)
- **WHEN** выполняется `ctx agent search "openviking" --mode semantic --target-uri viking://resources/specs/ --min-score 0.5 --limit 5`
- **THEN** клиент отправляет `GET /api/v1/search` с query-параметрами `q=openviking`, `mode=semantic`, `target_uri=viking://resources/specs/`, `score_threshold=0.500`, `limit=5`

#### Scenario: `ctx agent search` использует `mode=hybrid` по умолчанию
- **GIVEN** запущенный `control-plane` (или тестовый HTTP-сервер `/api/v1/search`)
- **WHEN** выполняется `ctx agent search "openviking"` без флагов `--mode`, `--target-uri` и `--min-score`
- **THEN** клиент отправляет `GET /api/v1/search` с `mode=hybrid` и без параметров `target_uri` и `score_threshold`
