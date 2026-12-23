-- name: PutPreset :one
INSERT INTO presets (id, tenant_id, name, description, definition)
VALUES (@id, @tenant_id, @name, @description, @definition)
RETURNING *;

-- name: PackPreset :one
SELECT * FROM presets WHERE tenant_id = @tenant_id AND id = @id;

-- name: ListPackPresets :many
SELECT p.* FROM presets p
WHERE p.tenant_id = @tenant_id
  AND (strpos(lower(p.name), lower(@search::text)) > 0
      OR strpos(lower(p.description), lower(@search::text)) > 0)
  AND (@test::text = '' OR split_part(p.definition->>'test', '@', 1) = @test::text)
  AND (p.created_at, p.id) < (@before_time::timestamptz, @before_id::uuid)
ORDER BY p.created_at DESC, p.id DESC
LIMIT @page_size;

-- name: ReplacePackPreset :one
UPDATE presets SET name = @name, description = @description, definition = @definition, updated_at = now()
WHERE tenant_id = @tenant_id AND id = @id RETURNING *;

-- name: DeletePackPreset :execrows
DELETE FROM presets WHERE tenant_id = @tenant_id AND id = @id;

-- name: PutMatrix :one
INSERT INTO matrices (id, tenant_id, name, description, definition)
VALUES (@id, @tenant_id, @name, @description, @definition)
RETURNING *;

-- name: PackMatrix :one
SELECT * FROM matrices WHERE tenant_id = @tenant_id AND id = @id;

-- name: ListPackMatrices :many
SELECT m.* FROM matrices m
WHERE m.tenant_id = @tenant_id
  AND (strpos(lower(m.name), lower(@search::text)) > 0
      OR strpos(lower(m.description), lower(@search::text)) > 0)
  AND (m.created_at, m.id) < (@before_time::timestamptz, @before_id::uuid)
ORDER BY m.created_at DESC, m.id DESC
LIMIT @page_size;

-- name: ReplacePackMatrix :one
UPDATE matrices SET name = @name, description = @description, definition = @definition, updated_at = now()
WHERE tenant_id = @tenant_id AND id = @id RETURNING *;

-- name: DeletePackMatrix :execrows
DELETE FROM matrices WHERE tenant_id = @tenant_id AND id = @id;

-- name: PutMatrixRun :one
INSERT INTO matrix_runs (id, tenant_id, matrix_id, name, idempotency_key, snapshot)
VALUES (@id, @tenant_id, @matrix_id, @name, @idempotency_key, @snapshot)
ON CONFLICT (tenant_id, matrix_id, idempotency_key) DO UPDATE SET idempotency_key = EXCLUDED.idempotency_key
RETURNING *;

-- name: PackMatrixRunByKey :one
SELECT * FROM matrix_runs WHERE tenant_id = @tenant_id AND matrix_id = @matrix_id AND idempotency_key = @idempotency_key;

-- name: PackMatrixRun :one
SELECT * FROM matrix_runs WHERE tenant_id = @tenant_id AND id = @id;

-- name: ListPackMatrixRuns :many
SELECT m.* FROM matrix_runs m
WHERE m.tenant_id = @tenant_id AND strpos(lower(m.name), lower(@search::text)) > 0
  AND (@matrix_id::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR m.matrix_id = @matrix_id::uuid)
  AND (m.created_at, m.id) < (@before_time::timestamptz, @before_id::uuid)
ORDER BY m.created_at DESC, m.id DESC
LIMIT @page_size;

-- name: PutMatrixRunCell :execrows
INSERT INTO matrix_run_cells (matrix_run_id, cell_index, run_id)
SELECT m.id, @cell_index, r.id FROM matrix_runs m
JOIN runs r ON r.tenant_id = m.tenant_id AND r.id = @run_id
WHERE m.tenant_id = @tenant_id AND m.id = @matrix_run_id
ON CONFLICT (matrix_run_id, cell_index) DO UPDATE SET run_id = EXCLUDED.run_id
WHERE matrix_run_cells.run_id = EXCLUDED.run_id;

-- name: RefuseMatrixRunCell :execrows
INSERT INTO matrix_run_cells (matrix_run_id, cell_index, refusal)
SELECT id, @cell_index, @refusal FROM matrix_runs WHERE tenant_id = @tenant_id AND id = @matrix_run_id
ON CONFLICT (matrix_run_id, cell_index) DO UPDATE SET refusal = EXCLUDED.refusal
WHERE matrix_run_cells.refusal = EXCLUDED.refusal;

-- name: SetMatrixRunCell :execrows
-- A retried cell takes its new outcome, whatever the old one was: a run,
-- or no run and the refusal that says why.
INSERT INTO matrix_run_cells (matrix_run_id, cell_index, run_id, refusal)
SELECT m.id, @cell_index, r.id, @refusal::text FROM matrix_runs m
LEFT JOIN runs r ON r.tenant_id = m.tenant_id AND r.id = @run_id::uuid
WHERE m.tenant_id = @tenant_id AND m.id = @matrix_run_id
ON CONFLICT (matrix_run_id, cell_index) DO UPDATE SET run_id = EXCLUDED.run_id, refusal = EXCLUDED.refusal;

-- name: PackMatrixRunCells :many
SELECT c.* FROM matrix_run_cells c JOIN matrix_runs m ON m.id = c.matrix_run_id
WHERE m.tenant_id = @tenant_id AND c.matrix_run_id = @matrix_run_id ORDER BY c.cell_index;
