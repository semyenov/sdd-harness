# Design: `docs-readme-two-binaries-and-c4`

## Architecture

- Обновление `README.md` без изменения продакшен-кода: актуализация разделов установки, архитектуры 2 бинарников, релизов, команд CLI (`setup`, `init`, `upgrade`, `doctor --fix`, `agent arch`, `agent repo`) и C4/Multi-Repo.

## Verification Strategy

- `ctx agent spec validate --dir <wt> --change docs-readme-two-binaries-and-c4`
- Проверка отсутствия устаревших инструкций по сборке 4 бинарников.
