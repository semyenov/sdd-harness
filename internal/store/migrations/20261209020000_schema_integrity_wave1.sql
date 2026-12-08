-- +goose Up
-- 1. Безопасная дедупликация локальных материалов (source_id IS NULL) с одинаковым external_key
--    перед переходом на UNIQUE NULLS NOT DISTINCT (source_id, external_key).
-- +goose StatementBegin
DO $$
BEGIN
    WITH ranked AS (
        SELECT id,
               external_key,
               FIRST_VALUE(id) OVER (
                   PARTITION BY external_key
                   ORDER BY updated_at DESC, revision DESC, id DESC
               ) AS keep_id,
               ROW_NUMBER() OVER (
                   PARTITION BY external_key
                   ORDER BY updated_at DESC, revision DESC, id DESC
               ) AS rn
        FROM materials
        WHERE source_id IS NULL
    ),
    dups AS (
        SELECT id AS drop_id, keep_id
        FROM ranked
        WHERE rn > 1
    )
    UPDATE specs s
    SET source_material_id = d.keep_id
    FROM dups d
    WHERE s.source_material_id = d.drop_id;

    WITH ranked AS (
        SELECT id,
               external_key,
               FIRST_VALUE(id) OVER (
                   PARTITION BY external_key
                   ORDER BY updated_at DESC, revision DESC, id DESC
               ) AS keep_id,
               ROW_NUMBER() OVER (
                   PARTITION BY external_key
                   ORDER BY updated_at DESC, revision DESC, id DESC
               ) AS rn
        FROM materials
        WHERE source_id IS NULL
    ),
    dups AS (
        SELECT id AS drop_id, keep_id
        FROM ranked
        WHERE rn > 1
    )
    UPDATE proposals p
    SET published_material_id = d.keep_id
    FROM dups d
    WHERE p.published_material_id = d.drop_id;

    WITH ranked AS (
        SELECT id,
               external_key,
               FIRST_VALUE(id) OVER (
                   PARTITION BY external_key
                   ORDER BY updated_at DESC, revision DESC, id DESC
               ) AS keep_id,
               ROW_NUMBER() OVER (
                   PARTITION BY external_key
                   ORDER BY updated_at DESC, revision DESC, id DESC
               ) AS rn
        FROM materials
        WHERE source_id IS NULL
    ),
    dups AS (
        SELECT id AS drop_id, keep_id
        FROM ranked
        WHERE rn > 1
    )
    UPDATE uri_ownership uo
    SET material_id = d.keep_id
    FROM dups d
    WHERE uo.material_id = d.drop_id;

    WITH ranked AS (
        SELECT id,
               external_key,
               FIRST_VALUE(id) OVER (
                   PARTITION BY external_key
                   ORDER BY updated_at DESC, revision DESC, id DESC
               ) AS keep_id,
               ROW_NUMBER() OVER (
                   PARTITION BY external_key
                   ORDER BY updated_at DESC, revision DESC, id DESC
               ) AS rn
        FROM materials
        WHERE source_id IS NULL
    ),
    dups AS (
        SELECT id AS drop_id, keep_id
        FROM ranked
        WHERE rn > 1
    )
    UPDATE publication_intents pi
    SET material_id = d.keep_id
    FROM dups d
    WHERE pi.material_id = d.drop_id;

    WITH ranked AS (
        SELECT id,
               external_key,
               FIRST_VALUE(id) OVER (
                   PARTITION BY external_key
                   ORDER BY updated_at DESC, revision DESC, id DESC
               ) AS keep_id,
               ROW_NUMBER() OVER (
                   PARTITION BY external_key
                   ORDER BY updated_at DESC, revision DESC, id DESC
               ) AS rn
        FROM materials
        WHERE source_id IS NULL
    ),
    dups AS (
        SELECT id AS drop_id, keep_id
        FROM ranked
        WHERE rn > 1
    )
    INSERT INTO task_material_pins (task_id, material_id, version_id)
    SELECT tmp.task_id, d.keep_id, keep_m.current_version_id
    FROM task_material_pins tmp
    JOIN dups d ON tmp.material_id = d.drop_id
    JOIN materials keep_m ON keep_m.id = d.keep_id
    WHERE keep_m.current_version_id IS NOT NULL
    ON CONFLICT (task_id, material_id) DO NOTHING;

    WITH ranked AS (
        SELECT id,
               external_key,
               FIRST_VALUE(id) OVER (
                   PARTITION BY external_key
                   ORDER BY updated_at DESC, revision DESC, id DESC
               ) AS keep_id,
               ROW_NUMBER() OVER (
                   PARTITION BY external_key
                   ORDER BY updated_at DESC, revision DESC, id DESC
               ) AS rn
        FROM materials
        WHERE source_id IS NULL
    ),
    dups AS (
        SELECT id AS drop_id, keep_id
        FROM ranked
        WHERE rn > 1
    )
    DELETE FROM task_material_pins tmp
    USING dups d
    WHERE tmp.material_id = d.drop_id;

    WITH ranked AS (
        SELECT id,
               ROW_NUMBER() OVER (
                   PARTITION BY external_key
                   ORDER BY updated_at DESC, revision DESC, id DESC
               ) AS rn
        FROM materials
        WHERE source_id IS NULL
    )
    DELETE FROM materials m
    USING ranked r
    WHERE m.id = r.id AND r.rn > 1;
END
$$;
-- +goose StatementEnd

ALTER TABLE materials
    DROP CONSTRAINT IF EXISTS materials_source_id_external_key_key;
ALTER TABLE materials
    ADD CONSTRAINT materials_source_id_external_key_key
    UNIQUE NULLS NOT DISTINCT (source_id, external_key);

-- 2. Безопасное понижение лишних primary-репозиториев одной задачи до affected
--    перед созданием частичного уникального индекса idx_task_repositories_primary.
-- +goose StatementBegin
DO $$
BEGIN
    WITH ranked AS (
        SELECT task_id,
               repo_id,
               ROW_NUMBER() OVER (
                   PARTITION BY task_id
                   ORDER BY created_at ASC, repo_id ASC
               ) AS rn
        FROM task_repositories
        WHERE role = 'primary'
    )
    UPDATE task_repositories tr
    SET role = 'affected'
    FROM ranked r
    WHERE tr.task_id = r.task_id
      AND tr.repo_id = r.repo_id
      AND r.rn > 1;
END
$$;
-- +goose StatementEnd

CREATE UNIQUE INDEX IF NOT EXISTS idx_task_repositories_primary
    ON task_repositories (task_id)
    WHERE role = 'primary';

-- +goose Down
DROP INDEX IF EXISTS idx_task_repositories_primary;

ALTER TABLE materials
    DROP CONSTRAINT IF EXISTS materials_source_id_external_key_key;
ALTER TABLE materials
    ADD CONSTRAINT materials_source_id_external_key_key
    UNIQUE (source_id, external_key);
