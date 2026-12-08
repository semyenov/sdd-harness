---
wave: 1
depends_on: []
owned_paths:
  - internal/security/
  - internal/harness/
  - cmd/control-plane/
  - internal/api/
  - internal/jobs/
  - internal/mcp/
  - internal/sources/
---

# Proposal: Вынос PII/secret-сканирования и Markdown TOC в `internal/security` (`extract-security-package`)

## Why

Сейчас `cmd/control-plane`, `internal/api`, `internal/jobs`, `internal/mcp`, `internal/sources/git` и `internal/sources/confluence` импортируют весь пакет `internal/harness` (8.3k LOC: локальный демон `harnessd`, CEL-политики, Unix-сокеты, leases, audit spool) исключительно ради 3 символов: `Scanner`, `NewScanner` и `ExtractMarkdownTOC`. Вынос этих примитивов в отдельный пакет `internal/security` полностью разрывает зависимость серверного контура `control-plane` от локального демона `harnessd`.

## What Changes

1. Создать пакет `internal/security`:
   - `internal/security/redact.go` — `Scanner`, `NewScanner`, PII-маскирование и fail-closed сканирование секретов через `gitleaks/v8/detect`.
   - `internal/security/markdown_toc.go` — `ExtractMarkdownTOC` (зависит только от `internal/contracts`).
   - `internal/security/redact_test.go` — модульные тесты сканера и TOC.
2. В `internal/harness/redact.go` и `internal/harness/context_writer.go` оставить обратную совместимость через type alias `type Scanner = security.Scanner`, `NewScanner` и делегирование `ExtractMarkdownTOC`.
3. Перевести импорты `cmd/control-plane`, `internal/api`, `internal/jobs`, `internal/mcp`, `internal/sources/git`, `internal/sources/confluence` с `internal/harness` на `internal/security`, полностью удалив зависимость этих пакетов от `internal/harness`.

## Boundaries & Constraints

- **Always:** строго нулевое изменение поведения маскирования PII, fail-closed блокировки секретов и парсинга Markdown TOC; `go test ./...` обязан проходить полностью; `cmd/harness-hook` по-прежнему stdlib-only.
- **Ask First:** любое изменение правил регулярных выражений PII или политик `gitleaks`.
- **Never:** не ослаблять fail-closed сканирование секретов и не логировать сырые секреты/PII.

## Non-Goals

- Изменение алгоритма `gitleaks` или политики `harnessd`.
