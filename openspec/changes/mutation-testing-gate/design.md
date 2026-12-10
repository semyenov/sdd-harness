# Design: Pure-Go мутационное тестирование (gremlins) как верификационный гейт

## Архитектурные решения

1. **Конфигурация по умолчанию (`MutationGateConfig`)**:
   - `DefaultMutationGateConfig()` возвращает `MinEfficacy: 0.80` и `CriticalPrefixes: []string{"internal/security", "internal/harness", "internal/store"}`.
   - Если в `ParseGremlinsOutput` передан `minEfficacy <= 0`, используется порог по умолчанию `0.80`.
   - Если в `ShouldRunMutationGate` передан пустой `cfg.CriticalPrefixes`, используются префиксы по умолчанию.

2. **Разбор вывода `gremlins unleash` (`ParseGremlinsOutput`)**:
   - Поддерживает два формата:
     - JSON (как нативный формат `gremlins unleash --output` с полями `go_module`, `mutants_killed`, `mutants_lived`, `mutants_timed_out`, `mutants_not_covered`, так и компактный формат с полями `package`, `killed`, `lived`, `timed_out`, `not_covered`).
     - Текстовый вывод `gremlins unleash` (строки вида `Killed: N`, `Lived: N`, `Timed out: N`, `Not covered: N`, а также опциональный `Package: ...`).
   - Расчёт эффективности:
     - `Efficacy = float64(Killed) / float64(Killed + Lived)` при `Killed + Lived > 0`.
     - При `Killed + Lived == 0` (пустой/невалидный вывод или 0 оценённых мутантов) `Efficacy = 0`, `Passed = false` (fail-closed).
   - Условие прохождения гейта: `Passed = (Killed + Lived > 0) && Efficacy >= threshold`.

3. **Селектор критических пакетов (`ShouldRunMutationGate`)**:
   - Нормализует пути (`filepath.ToSlash`, удаление ведущего `./` и `/`).
   - Учитывает только Go-файлы (`.go`).
   - Извлекает путь пакета (`path.Dir(normalized)`) и проверяет совпадение с префиксом по границе сегмента (`pkg == prefix || strings.HasPrefix(pkg, prefix+"/")`).
   - Возвращает дедуплицированный и отсортированный список пакетов.
