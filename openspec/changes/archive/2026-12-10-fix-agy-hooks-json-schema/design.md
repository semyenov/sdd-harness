# Design: fix-agy-hooks-json-schema

## Контракт схемы `.agents/hooks.json` (Antigravity CLI)

Согласно официальной спецификации Antigravity CLI (`hooks.md`), верхнеуровневый JSON-объект `.agents/hooks.json` содержит именованные конфигурации хуков (в нашем случае ключ `"sdd-harness"`):

```json
{
  "sdd-harness": {
    "enabled": true,
    "SessionStart": [
      {
        "type": "command",
        "command": "ctx hook --agent=agy --event=session_start",
        "timeout": 15
      }
    ],
    "PreInvocation": [
      {
        "type": "command",
        "command": "ctx hook --agent=agy --event=before_turn",
        "timeout": 15
      }
    ],
    "PreToolUse": [
      {
        "matcher": "*",
        "hooks": [
          {
            "type": "command",
            "command": "ctx hook --agent=agy --event=pre_tool",
            "timeout": 15
          }
        ]
      }
    ],
    "PostToolUse": [
      {
        "matcher": "*",
        "hooks": [
          {
            "type": "command",
            "command": "ctx hook --agent=agy --event=post_tool",
            "timeout": 15
          }
        ]
      }
    ],
    "Stop": [
      {
        "type": "command",
        "command": "ctx hook --agent=agy --event=stop",
        "timeout": 120
      }
    ]
  }
}
```

### Разделение событий по структуре

| Событие | Формат | Обязательные поля элемента | Запрещенные поля элемента |
| --- | --- | --- | --- |
| `PreToolUse` | Grouped | `matcher` (`string`), `hooks` (`[]Handler` с `type`, `command`, `timeout`) | Прямые `type`/`command` на верхнем уровне элемента |
| `PostToolUse` | Grouped | `matcher` (`string`), `hooks` (`[]Handler` с `type`, `command`, `timeout`) | Прямые `type`/`command` на верхнем уровне элемента |
| `SessionStart` | Flat | `type` (`"command"`), `command` (`string`), `timeout` (`int`) | `matcher`, `hooks` |
| `PreInvocation` | Flat | `type` (`"command"`), `command` (`string`), `timeout` (`int`) | `matcher`, `hooks` |
| `PostInvocation` | Flat | `type` (`"command"`), `command` (`string`), `timeout` (`int`) | `matcher`, `hooks` |
| `Stop` | Flat | `type` (`"command"`), `command` (`string`), `timeout` (`int`) | `matcher`, `hooks` |

## Архитектура изменений

1. **`internal/ctxclient/init_repo.go` (`runInitHooksStep`)**:
   - Вместо единой функции `agyHookEntry` вводятся две явные фабрики (или общий конструктор конфигурации agy-хуков):
     - `agyFlatHookEntry(cmd string, timeout int)` -> `{"type": "command", "command": cmd, "timeout": timeout}`
     - `agyGroupedHookEntry(matcher, cmd string, timeout int)` -> `{"matcher": matcher, "hooks": [agyFlatHookEntry(cmd, timeout)]}`
   - `SessionStart`, `PreInvocation`, `Stop` используют `agyFlatHookEntry`.
   - `PreToolUse`, `PostToolUse` используют `agyGroupedHookEntry("*", ...)`.
   - Идемпотентность `runInitHooksStep` сохраняется: сравнение `bytes.Equal(agyExisting, agyRaw)` автоматически обновит устаревший `.agents/hooks.json` со старым Grouped-форматом на новый при повторном запуске `ctx init`, и вернет `InitStepUnchanged` после обновления.

2. **`internal/ctxclient/chat.go` (`WriteWorktreeHooks`)**:
   - Использует ту же схему Flat/Grouped (может переиспользовать общий конструктор `buildAgyHooksConfig(cmdForEvent func(string) string)` в пакете `internal/ctxclient`), гарантируя отсутствие дрейфа между `ctx init` и worktree-хуками.

3. **Валидация схемы в тестах**:
   - В `internal/ctxclient/init_repo_test.go` (и при необходимости в `chat_test.go`) добавляется helper-валидатор `assertValidAgyHooksSchema(t, rawJSON)`, который:
     - проверяет наличие `"sdd-harness"` и `"enabled": true`;
     - для `PreToolUse` и `PostToolUse` проверяет, что каждый элемент массива имеет непустые `matcher` и непустой массив `hooks` с валидными `type: "command"`, `command`, `timeout > 0`;
     - для `SessionStart`, `PreInvocation`, `PostInvocation` (если присутствует) и `Stop` проверяет, что каждый элемент массива имеет `type: "command"`, непустой `command`, `timeout > 0`, и **не содержит** ключей `matcher` или `hooks`;
     - имеет негативный тест, подтверждающий, что валидатор отклоняет старый ошибочный формат (Flat-событие с оберткой `matcher`/`hooks` или Grouped-событие без `matcher`/`hooks`).

## Границы безопасности и C3-архитектура

- Все изменения находятся внутри клиентского слоя `internal/ctxclient` (компонент `cmd/ctx`), без нарушения C3-границ `openspec/architecture.yaml`.
- В `.agents/hooks.json` записываются только команды запуска `ctx hook` без токенов, PII или секретов.
- OpenViking (`viking://`) и `ctx-serve` не затрагиваются; граница AGPL-3.0 сохранена.
- Поведение при ошибках: при ошибке маршалинга JSON или записи файла `runInitHooksStep` и `WriteWorktreeHooks` возвращают ошибку без частичной/невалидной записи.
