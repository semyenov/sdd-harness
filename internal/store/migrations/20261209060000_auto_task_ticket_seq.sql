-- +goose Up
CREATE SEQUENCE IF NOT EXISTS task_ticket_seq START 1;

-- +goose StatementBegin
DO $$
DECLARE
    max_n BIGINT := 0;
    rec RECORD;
    cand TEXT;
    n BIGINT;
BEGIN
    -- 1. Извлекаем внешний префикс тикета из change_slug для существующих задач без ticket_key (без изменения updated_at).
    UPDATE tasks
    SET ticket_key = UPPER(substring(TRIM(change_slug) FROM '^([A-Za-z]{2,10}-[0-9]+)(?:-|$)'))
    WHERE ticket_key = ''
      AND TRIM(change_slug) ~ '^[A-Za-z]{2,10}-[0-9]+(?:-|$)';

    -- 2. Инициализируем последовательность от максимального существующего SDD-<N>.
    SELECT COALESCE(MAX(substring(UPPER(ticket_key) FROM '^SDD-([0-9]+)$')::bigint), 0)
      INTO max_n
      FROM tasks;
    IF max_n > 0 THEN
        PERFORM setval('task_ticket_seq', max_n, true);
    ELSE
        PERFORM setval('task_ticket_seq', 1, false);
    END IF;

    -- 3. Хронологический бэкфилл остальных задач без ticket_key без изменения updated_at.
    FOR rec IN
        SELECT id
        FROM tasks
        WHERE ticket_key = ''
        ORDER BY created_at ASC, id ASC
    LOOP
        LOOP
            n := nextval('task_ticket_seq');
            cand := 'SDD-' || n::text;
            EXIT WHEN NOT EXISTS (
                SELECT 1 FROM tasks WHERE LOWER(ticket_key) = LOWER(cand)
            );
        END LOOP;
        UPDATE tasks SET ticket_key = cand WHERE id = rec.id;
    END LOOP;
END
$$;
-- +goose StatementEnd

-- +goose Down
DROP SEQUENCE IF EXISTS task_ticket_seq;
