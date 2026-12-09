-- name: InsertSchedule :exec
INSERT INTO schedules (id, tenant_id, name, target_kind, target_id, target_name, cron, timezone, enabled, overrides, next_run_at, author_id)
VALUES (@id, @tenant_id, @name, @target_kind, @target_id, @target_name, @cron, @timezone, @enabled, @overrides, @next_run_at, @author_id);

-- name: ScheduleByID :one
SELECT id, tenant_id, name, target_kind, target_id, target_name, cron, timezone, enabled, overrides, next_run_at, last_run, author_id, created_at, updated_at
FROM schedules WHERE id = @id AND deleted_at IS NULL AND target_kind = ANY(@supported_kinds::text[]);

-- name: SchedulesOfTenant :many
SELECT id, tenant_id, name, target_kind, target_id, target_name, cron, timezone, enabled, overrides, next_run_at, last_run, author_id, created_at, updated_at
FROM schedules
WHERE tenant_id = @tenant_id AND deleted_at IS NULL
  AND target_kind = ANY(@supported_kinds::text[])
  AND (@target_kind::text = '' OR target_kind = @target_kind::text)
  AND (NOT @only_enabled::boolean OR enabled)
  AND (NOT @only_disabled::boolean OR NOT enabled)
ORDER BY
  CASE WHEN @sort_key::text = 'name' AND NOT @desc::boolean THEN name END ASC,
  CASE WHEN @sort_key::text = 'name' AND @desc::boolean THEN name END DESC,
  CASE WHEN @sort_key::text = 'enabled' AND NOT @desc::boolean THEN enabled END ASC,
  CASE WHEN @sort_key::text = 'enabled' AND @desc::boolean THEN enabled END DESC,
  CASE WHEN @sort_key::text = 'target' AND NOT @desc::boolean THEN target_name END ASC,
  CASE WHEN @sort_key::text = 'target' AND @desc::boolean THEN target_name END DESC,
  CASE WHEN @sort_key::text = 'cron' AND NOT @desc::boolean THEN cron END ASC,
  CASE WHEN @sort_key::text = 'cron' AND @desc::boolean THEN cron END DESC,
  CASE WHEN @sort_key::text = 'next_run_at' AND NOT @desc::boolean THEN next_run_at END ASC NULLS LAST,
  CASE WHEN @sort_key::text = 'next_run_at' AND @desc::boolean THEN next_run_at END DESC NULLS LAST,
  CASE WHEN @sort_key::text = 'last_run_at' AND NOT @desc::boolean THEN (last_run->>'at')::timestamptz END ASC NULLS LAST,
  CASE WHEN @sort_key::text = 'last_run_at' AND @desc::boolean THEN (last_run->>'at')::timestamptz END DESC NULLS LAST,
  CASE WHEN @sort_key::text = 'author' AND NOT @desc::boolean THEN author_id::text END ASC NULLS LAST,
  CASE WHEN @sort_key::text = 'author' AND @desc::boolean THEN author_id::text END DESC NULLS LAST,
  CASE WHEN @sort_key::text = 'updated_at' AND NOT @desc::boolean THEN updated_at END ASC,
  CASE WHEN @sort_key::text = 'updated_at' AND @desc::boolean THEN updated_at END DESC,
  CASE WHEN @sort_key::text = 'created_at' AND NOT @desc::boolean THEN created_at END ASC,
  CASE WHEN @sort_key::text = 'created_at' AND @desc::boolean THEN created_at END DESC,
  created_at DESC, id
LIMIT @lim OFFSET @off;

-- name: DueSchedules :many
SELECT id, tenant_id, name, target_kind, target_id, target_name, cron, timezone, enabled, overrides, next_run_at, last_run, author_id, created_at, updated_at
FROM schedules WHERE deleted_at IS NULL AND enabled AND next_run_at IS NOT NULL
  AND target_kind = ANY(@supported_kinds::text[]) AND next_run_at <= @now ORDER BY next_run_at LIMIT 100;

-- name: UpdateSchedule :execrows
UPDATE schedules
SET name        = COALESCE(@name::text, name),
    target_kind = COALESCE(@target_kind::text, target_kind),
    target_id   = COALESCE(@target_id::uuid, target_id),
    target_name = COALESCE(@target_name::text, target_name),
    cron        = COALESCE(@cron::text, cron),
    timezone    = COALESCE(@timezone::text, timezone),
    enabled     = COALESCE(@enabled::boolean, enabled),
    overrides   = COALESCE(@overrides::jsonb, overrides),
    next_run_at = @next_run_at,
    updated_at  = now()
WHERE id = @id AND deleted_at IS NULL;

-- name: SetScheduleFired :exec
UPDATE schedules SET next_run_at = @next_run_at, last_run = @last_run, updated_at = now() WHERE id = @id;

-- name: SoftDeleteSchedule :execrows
UPDATE schedules SET deleted_at = now(), updated_at = now() WHERE id = @id AND deleted_at IS NULL;

-- name: InsertScheduleHistory :exec
INSERT INTO schedule_history (schedule_id, kind, ref_id, name, status, error) VALUES (@schedule_id, @kind, @ref_id, @name, @status, @error);

-- name: ScheduleHistory :many
SELECT id, schedule_id, kind, ref_id, name, status, error, at FROM schedule_history WHERE schedule_id = @schedule_id ORDER BY at DESC LIMIT @lim OFFSET @off;

-- name: FiredStatuses :many
-- The current status of what schedules fired: a fired ref keeps only its id,
-- the run owns the status.
SELECT r.id, r.status FROM runs r WHERE r.id = ANY(@ids::uuid[]);

-- name: UpcomingSchedules :many
SELECT id, tenant_id, name, target_kind, target_id, target_name, cron, timezone, enabled, overrides, next_run_at, last_run, author_id, created_at, updated_at
FROM schedules WHERE tenant_id = @tenant_id AND deleted_at IS NULL AND enabled AND next_run_at IS NOT NULL
  AND target_kind = ANY(@supported_kinds::text[]) ORDER BY next_run_at LIMIT @lim;
