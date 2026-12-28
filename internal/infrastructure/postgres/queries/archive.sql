-- name: ArchivePending :many
-- Finished runs the archive must hold and does not yet: those of a rating, the
-- tenant's own or the public one, and those with a share link that works.
SELECT r.id, r.graphene_namespace, r.graphene_run_id, r.created_at, r.started_at, r.finished_at,
       COALESCE(a.attempts, 0)::int AS attempts
FROM runs r
LEFT JOIN run_archives a ON a.run_id = r.id
WHERE r.deleted_at IS NULL AND r.status = 'completed' AND r.finished_at <= @settled::timestamptz
  AND a.archived_at IS NULL AND (a.retry_at IS NULL OR a.retry_at <= @now::timestamptz)
  AND (r.rating_tenant OR r.rating_global OR EXISTS (
    SELECT 1 FROM shares s
    WHERE s.target_kind = 'run' AND s.target_id = r.id AND s.revoked_at IS NULL
      AND (s.expires_at IS NULL OR s.expires_at > @now::timestamptz)))
ORDER BY r.finished_at, r.id
LIMIT @lim;

-- name: ArchiveBegin :exec
INSERT INTO run_archives (run_id, attempts) VALUES (@run_id, 1)
ON CONFLICT (run_id) DO UPDATE SET attempts = run_archives.attempts + 1;

-- name: ArchiveDone :exec
UPDATE run_archives SET archived_at = @archived_at::timestamptz, spans_dropped = @spans_dropped, retry_at = NULL, error = ''
WHERE run_id = @run_id;

-- name: ArchiveFailed :exec
UPDATE run_archives SET retry_at = @retry_at::timestamptz, error = @error WHERE run_id = @run_id;

-- name: ArchiveDeleted :many
-- Deleted runs the archive may still hold something of.
SELECT r.id, r.graphene_namespace, r.graphene_run_id, r.created_at, r.started_at, r.finished_at, a.attempts
FROM run_archives a JOIN runs r ON r.id = a.run_id
WHERE r.deleted_at IS NOT NULL
ORDER BY r.deleted_at, r.id
LIMIT @lim;

-- name: ArchiveForget :exec
DELETE FROM run_archives WHERE run_id = @run_id;

-- name: ArchiveHolds :one
-- Whether a run's telemetry is read from the archive.
SELECT EXISTS (
  SELECT 1 FROM run_archives a JOIN runs r ON r.id = a.run_id
  WHERE r.graphene_namespace = @graphene_namespace AND a.archived_at IS NOT NULL
    AND COALESCE(NULLIF(r.graphene_run_id, ''), r.id::text) = @graphene_run_id::text
)::boolean AS holds;

-- name: ArchiveCounts :one
SELECT count(*) FILTER (WHERE a.archived_at IS NOT NULL)::int AS archived,
       count(*) FILTER (WHERE a.archived_at IS NULL)::int AS waiting,
       count(*) FILTER (WHERE a.archived_at IS NULL AND a.error <> '')::int AS failed
FROM runs r
LEFT JOIN run_archives a ON a.run_id = r.id
WHERE r.deleted_at IS NULL AND (a.archived_at IS NOT NULL OR (
  r.status = 'completed' AND r.finished_at <= @settled::timestamptz
  AND (r.rating_tenant OR r.rating_global OR EXISTS (
    SELECT 1 FROM shares s
    WHERE s.target_kind = 'run' AND s.target_id = r.id AND s.revoked_at IS NULL
      AND (s.expires_at IS NULL OR s.expires_at > @now::timestamptz)))));
