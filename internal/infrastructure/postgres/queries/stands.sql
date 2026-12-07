-- name: PutStand :exec
INSERT INTO stands (id, tenant_id, name, origin, state, labels, from_run, keep_until)
VALUES (@id, @tenant_id, @name, @origin, @state, @labels, @from_run, @keep_until);

-- name: Stand :one
SELECT id, tenant_id, name, origin, state, labels, from_run, leased_to, dirty_by, keep_until, created_at, updated_at
FROM stands WHERE id = @id;

-- name: StandByName :one
SELECT id, tenant_id, name, origin, state, labels, from_run, leased_to, dirty_by, keep_until, created_at, updated_at
FROM stands WHERE tenant_id = @tenant_id AND name = @name;

-- name: StandsOfTenant :many
-- Every stand of the tenant, newest first: the listing reads the page in Go.
SELECT id, tenant_id, name, origin, state, labels, from_run, leased_to, dirty_by, keep_until, created_at, updated_at
FROM stands WHERE tenant_id = @tenant_id ORDER BY created_at DESC, id;

-- name: UpdateStand :exec
UPDATE stands SET name = @name, labels = @labels, updated_at = now() WHERE id = @id;

-- name: LeaseStand :execrows
-- A lease lands only on a free stand: a busy one is refused by the rows.
UPDATE stands SET state = 'busy', leased_to = @leased_to, dirty_by = NULL, updated_at = now()
WHERE id = @id AND state <> 'busy';

-- name: LeasePackStands :execrows
-- Do not take a subset of the requested stands or clear existing dirt.
WITH locked AS MATERIALIZED (
    SELECT id, leased_to FROM stands
    WHERE tenant_id = @tenant_id AND name = ANY(@names::text[])
    ORDER BY id FOR UPDATE
)
UPDATE stands SET state = 'busy', leased_to = @run_id::uuid, updated_at = now()
WHERE id IN (SELECT id FROM locked)
  AND (SELECT count(*) FROM locked) = cardinality(@names::text[])
  AND NOT EXISTS (SELECT 1 FROM locked WHERE leased_to IS NOT NULL AND leased_to <> @run_id::uuid);

-- name: FinishPackStand :execrows
UPDATE stands SET state = CASE WHEN @dirty::boolean OR dirty_by IS NOT NULL THEN 'dirty' ELSE 'free' END,
       leased_to = NULL, dirty_by = CASE WHEN @dirty::boolean THEN @run_id::uuid ELSE dirty_by END,
       updated_at = now()
WHERE id = @id AND leased_to = @run_id::uuid;

-- name: DirtyStand :exec
UPDATE stands SET state = 'dirty', dirty_by = @dirty_by, updated_at = now() WHERE id = @id;

-- name: ReleaseStand :execrows
-- The lease ends: a dirty stand stays dirty unless forgotten, any other
-- is free again.
UPDATE stands SET state = CASE WHEN dirty_by IS NOT NULL AND NOT @forget THEN 'dirty' ELSE 'free' END,
       leased_to = NULL, dirty_by = CASE WHEN @forget THEN NULL ELSE dirty_by END,
       updated_at = now()
WHERE id = @id;

-- name: FreeStand :execrows
-- A stand nobody holds is free again (its lease was not taken).
UPDATE stands SET state = 'free', leased_to = NULL, updated_at = now() WHERE id = @id;

-- name: DeleteStand :execrows
DELETE FROM stands WHERE id = @id AND state <> 'busy';

-- name: PutStandCalib :exec
INSERT INTO stand_calibs (stand_id, machine, version, calib, measured_at)
VALUES (@stand_id, @machine, @version, @calib, @measured_at)
ON CONFLICT (stand_id, machine) DO UPDATE SET version = EXCLUDED.version, calib = EXCLUDED.calib, measured_at = EXCLUDED.measured_at;

-- name: StandCalibs :many
SELECT stand_id, machine, version, calib, measured_at FROM stand_calibs WHERE stand_id = @stand_id;
