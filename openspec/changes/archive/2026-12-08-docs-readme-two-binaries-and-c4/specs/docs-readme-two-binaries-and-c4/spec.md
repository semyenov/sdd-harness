# Capability: docs-readme-two-binaries-and-c4

## ADDED Requirements

### Requirement: Актуальный `README.md` для 2 бинарников, релизов, онбординга и C4/Multi-Repo
When разработчик открывает `README.md`, документация SHALL описывать двухбинарную архитектуру (`ctx` и `ctx-serve`), установку через `/install.sh` + `ctx setup`, работу в репозиториях (`ctx init`, `ctx init --local`, `ctx upgrade`, `ctx doctor --fix`), выпуск релизов (`make release`) и C4-архитектуру (`openspec/architecture.yaml`).

#### Scenario: `README.md` содержит актуальные команды онбординга и релизов
- **GIVEN** обновленный `README.md`
- **WHEN** проверяется наличие разделов установки, релизов и C4
- **THEN** присутствуют `ctx-serve`, `install.sh`, `ctx setup`, `ctx init --local`, `ctx upgrade`, `ctx doctor --fix`, `make release` и `openspec/architecture.yaml`
