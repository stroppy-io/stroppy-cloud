-- name: InsertRun :exec
-- created_at comes from the caller: the queue orders by it, and the cells of
-- one suite are stored in one transaction (one now()).
INSERT INTO runs (id, tenant_id, name, status, phase, trigger, suite_run_id, cell_id, schedule_id, parent_run_id, test_id, test_name, author_id,
                  snapshot, run_spec, summary, rating_tenant, rating_global, keep, notes, labels, graphene_namespace, graphene_run_id, pipeline_revision, idempotency_key, created_at)
VALUES (@id, @tenant_id, @name, @status, @phase, @trigger, @suite_run_id, @cell_id, @schedule_id, @parent_run_id, @test_id, @test_name, @author_id,
        @snapshot, @run_spec, @summary, @rating_tenant, @rating_global, @keep, @notes, @labels, @graphene_namespace, @graphene_run_id, @pipeline_revision, @idempotency_key, @created_at);

-- name: RunByID :one
SELECT id, tenant_id, name, status, phase, status_reason, trigger, suite_run_id, cell_id, schedule_id, parent_run_id, test_id, test_name, author_id,
       snapshot, run_spec, summary, result, runtime_state, last_event_id, rating_tenant, rating_global, keep, keep_until, stand_kept, notes, labels,
       graphene_namespace, graphene_run_id, pipeline_revision, tps, duration_seconds, created_at, started_at, finished_at, updated_at, deleted_at, admitted_at, queue, quota_refusals
FROM runs WHERE id = @id;

-- name: RunByIdempotencyKey :one
SELECT id FROM runs WHERE tenant_id = @tenant_id AND idempotency_key = @key AND deleted_at IS NULL;

-- name: RunsOfTenant :many
SELECT id, tenant_id, name, status, phase, status_reason, trigger, suite_run_id, cell_id, schedule_id, parent_run_id, test_id, test_name, author_id,
       snapshot, run_spec, summary, result, runtime_state, last_event_id, rating_tenant, rating_global, keep, keep_until, stand_kept, notes, labels,
       graphene_namespace, graphene_run_id, pipeline_revision, tps, duration_seconds, created_at, started_at, finished_at, updated_at, deleted_at, admitted_at, queue, quota_refusals
FROM runs
WHERE tenant_id = @tenant_id AND deleted_at IS NULL
  AND (@search::text = '' OR name ILIKE '%' || @search::text || '%' OR test_name ILIKE '%' || @search::text || '%')
  AND (@author_id::text = '' OR author_id::text = @author_id::text)
  AND (COALESCE(cardinality(@statuses::text[]), 0) = 0 OR status = ANY(@statuses::text[]))
  AND (COALESCE(cardinality(@kinds::text[]), 0) = 0 OR summary->>'db_kind' = ANY(@kinds::text[]))
  AND (COALESCE(cardinality(@profiles::text[]), 0) = 0 OR summary->'provider_profile'->>'id' = ANY(@profiles::text[]))
  AND (COALESCE(cardinality(@triggers::text[]), 0) = 0 OR trigger = ANY(@triggers::text[]))
  AND (@test_id::text = '' OR test_id::text = @test_id::text)
  AND (@pack_test::text = '' OR snapshot->'pack'->>'test' = @pack_test::text)
  AND (@created_before::timestamptz <= '1970-01-02'::timestamptz OR created_at < @created_before::timestamptz)
  AND (@suite_run_id::text = '' OR suite_run_id::text = @suite_run_id::text)
  AND (@preset_id::text = '' OR snapshot->'pack'->>'preset_id' = @preset_id::text)
  AND (@matrix_run_id::text = '' OR EXISTS (
      SELECT 1 FROM matrix_run_cells c JOIN matrix_runs m ON m.id = c.matrix_run_id
      WHERE m.tenant_id = runs.tenant_id AND c.matrix_run_id = NULLIF(@matrix_run_id::text, '')::uuid AND c.run_id = runs.id
  ))
  AND (NOT @standalone::boolean OR suite_run_id IS NULL)
  AND (@labels::jsonb IS NULL OR labels @> @labels::jsonb)
  AND (@started_after::timestamptz <= '1970-01-02'::timestamptz OR started_at >= @started_after::timestamptz)
  AND (@started_before::timestamptz <= '1970-01-02'::timestamptz OR started_at <= @started_before::timestamptz)
  AND (@finished_after::timestamptz <= '1970-01-02'::timestamptz OR finished_at >= @finished_after::timestamptz)
  AND (@finished_before::timestamptz <= '1970-01-02'::timestamptz OR finished_at <= @finished_before::timestamptz)
  AND (@duration_min::double precision = 0 OR duration_seconds >= @duration_min::double precision)
  AND (@duration_max::double precision = 0 OR duration_seconds <= @duration_max::double precision)
  AND (@stand_kept_only::boolean = false OR stand_kept)
  AND (@favorites_of::text = '' OR EXISTS (SELECT 1 FROM favorites f WHERE f.kind = 'run' AND f.target_id = runs.id AND f.user_id::text = @favorites_of::text))
ORDER BY
  -- default: the viewer's favorites, then the queue (next to start first),
  -- then running runs, then the most recently finished.
  CASE WHEN @sort_key::text = 'default' THEN EXISTS (SELECT 1 FROM favorites f WHERE f.kind = 'run' AND f.target_id = runs.id AND f.user_id::text = @viewer_id::text) END DESC,
  CASE WHEN @sort_key::text = 'default' THEN
    CASE WHEN status = 'pending' AND admitted_at IS NULL THEN 2
         WHEN status IN ('pending', 'running', 'cancelling') THEN 1
         ELSE 0 END
  END DESC,
  CASE WHEN @sort_key::text = 'default' AND status = 'pending' AND admitted_at IS NULL THEN created_at END ASC,
  CASE WHEN @sort_key::text = 'default' THEN finished_at END DESC NULLS FIRST,
  CASE WHEN @sort_key::text = 'name' AND NOT @desc::boolean THEN name END ASC,
  CASE WHEN @sort_key::text = 'name' AND @desc::boolean THEN name END DESC,
  CASE WHEN @sort_key::text = 'status' AND NOT @desc::boolean THEN status END ASC,
  CASE WHEN @sort_key::text = 'status' AND @desc::boolean THEN status END DESC,
  CASE WHEN @sort_key::text = 'trigger' AND NOT @desc::boolean THEN trigger END ASC,
  CASE WHEN @sort_key::text = 'trigger' AND @desc::boolean THEN trigger END DESC,
  CASE WHEN @sort_key::text = 'db_kind' AND NOT @desc::boolean THEN summary->>'db_kind' END ASC NULLS LAST,
  CASE WHEN @sort_key::text = 'db_kind' AND @desc::boolean THEN summary->>'db_kind' END DESC NULLS LAST,
  CASE WHEN @sort_key::text = 'workload' AND NOT @desc::boolean THEN summary->>'workload_name' END ASC NULLS LAST,
  CASE WHEN @sort_key::text = 'workload' AND @desc::boolean THEN summary->>'workload_name' END DESC NULLS LAST,
  CASE WHEN @sort_key::text = 'topology' AND NOT @desc::boolean THEN summary->'topology' END ASC NULLS LAST,
  CASE WHEN @sort_key::text = 'topology' AND @desc::boolean THEN summary->'topology' END DESC NULLS LAST,
  CASE WHEN @sort_key::text = 'provider' AND NOT @desc::boolean THEN summary->'provider_profile'->>'name' END ASC NULLS LAST,
  CASE WHEN @sort_key::text = 'provider' AND @desc::boolean THEN summary->'provider_profile'->>'name' END DESC NULLS LAST,
  CASE WHEN @sort_key::text = 'author' AND NOT @desc::boolean THEN author_id::text END ASC NULLS LAST,
  CASE WHEN @sort_key::text = 'author' AND @desc::boolean THEN author_id::text END DESC NULLS LAST,
  CASE WHEN @sort_key::text = 'tps' AND NOT @desc::boolean THEN tps END ASC NULLS LAST,
  CASE WHEN @sort_key::text = 'tps' AND @desc::boolean THEN tps END DESC NULLS LAST,
  CASE WHEN @sort_key::text = 'p99' AND NOT @desc::boolean THEN (summary->'headline'->>'latency_p99_ms')::float8 END ASC NULLS LAST,
  CASE WHEN @sort_key::text = 'p99' AND @desc::boolean THEN (summary->'headline'->>'latency_p99_ms')::float8 END DESC NULLS LAST,
  CASE WHEN @sort_key::text = 'p50' AND NOT @desc::boolean THEN (summary->'headline'->>'latency_p50_ms')::float8 END ASC NULLS LAST,
  CASE WHEN @sort_key::text = 'p50' AND @desc::boolean THEN (summary->'headline'->>'latency_p50_ms')::float8 END DESC NULLS LAST,
  CASE WHEN @sort_key::text = 'qps' AND NOT @desc::boolean THEN (summary->'headline'->>'qps')::float8 END ASC NULLS LAST,
  CASE WHEN @sort_key::text = 'qps' AND @desc::boolean THEN (summary->'headline'->>'qps')::float8 END DESC NULLS LAST,
  -- A run without errors in its headline had none: it sorts as 0.
  CASE WHEN @sort_key::text = 'errors' AND NOT @desc::boolean THEN COALESCE((summary->'headline'->>'errors')::float8, 0) END ASC,
  CASE WHEN @sort_key::text = 'errors' AND @desc::boolean THEN COALESCE((summary->'headline'->>'errors')::float8, 0) END DESC,
  -- A package run's recorded value of a measure; a run without it sorts last.
  CASE WHEN @sort_key::text = 'measure' AND NOT @desc::boolean
      THEN (summary->'package_measures'->(@measure::text)->>'value')::float8 END ASC NULLS LAST,
  CASE WHEN @sort_key::text = 'measure' AND @desc::boolean
      THEN (summary->'package_measures'->(@measure::text)->>'value')::float8 END DESC NULLS LAST,
  CASE WHEN @sort_key::text = 'duration' AND NOT @desc::boolean THEN duration_seconds END ASC NULLS LAST,
  CASE WHEN @sort_key::text = 'duration' AND @desc::boolean THEN duration_seconds END DESC NULLS LAST,
  CASE WHEN @sort_key::text = 'started_at' AND NOT @desc::boolean THEN started_at END ASC NULLS LAST,
  CASE WHEN @sort_key::text = 'started_at' AND @desc::boolean THEN started_at END DESC NULLS LAST,
  CASE WHEN @sort_key::text = 'finished_at' AND NOT @desc::boolean THEN finished_at END ASC NULLS LAST,
  CASE WHEN @sort_key::text = 'finished_at' AND @desc::boolean THEN finished_at END DESC NULLS LAST,
  CASE WHEN @sort_key::text = 'updated_at' AND NOT @desc::boolean THEN updated_at END ASC,
  CASE WHEN @sort_key::text = 'updated_at' AND @desc::boolean THEN updated_at END DESC,
  CASE WHEN @sort_key::text = 'created_at' AND NOT @desc::boolean THEN created_at END ASC,
  CASE WHEN @sort_key::text = 'created_at' AND @desc::boolean THEN created_at END DESC,
  created_at DESC, id
LIMIT @lim OFFSET @off;

-- name: RunFacetValues :many
-- One row per (field, value): status, db_kind, trigger, provider profile, author.
SELECT field, value, count(*)::int AS count FROM (
  SELECT 'status' AS field, status AS value FROM runs WHERE tenant_id = @tenant_id AND deleted_at IS NULL
  UNION ALL SELECT 'kind', summary->>'db_kind' FROM runs WHERE tenant_id = @tenant_id AND deleted_at IS NULL AND summary ? 'db_kind'
  UNION ALL SELECT 'trigger', trigger FROM runs WHERE tenant_id = @tenant_id AND deleted_at IS NULL
  UNION ALL SELECT 'provider_profile', summary->'provider_profile'->>'id' FROM runs WHERE tenant_id = @tenant_id AND deleted_at IS NULL AND summary ? 'provider_profile'
  UNION ALL SELECT 'author', author_id::text FROM runs WHERE tenant_id = @tenant_id AND deleted_at IS NULL AND author_id IS NOT NULL
) f GROUP BY field, value ORDER BY field, count DESC, value;

-- name: LiveRuns :many
-- Active workflows and terminal runs whose kept infrastructure still needs reconciliation.
SELECT id, tenant_id, graphene_namespace, last_event_id, status
FROM runs WHERE deleted_at IS NULL AND (status IN ('pending', 'running', 'cancelling') OR stand_kept)
  AND NOT (status = 'pending' AND admitted_at IS NULL) ORDER BY created_at;

-- name: RunsOfSuiteRun :many
SELECT id, tenant_id, name, status, phase, status_reason, trigger, suite_run_id, cell_id, schedule_id, parent_run_id, test_id, test_name, author_id,
       snapshot, run_spec, summary, result, runtime_state, last_event_id, rating_tenant, rating_global, keep, keep_until, stand_kept, notes, labels,
       graphene_namespace, graphene_run_id, pipeline_revision, tps, duration_seconds, created_at, started_at, finished_at, updated_at, deleted_at, admitted_at, queue, quota_refusals
FROM runs WHERE suite_run_id = @suite_run_id AND deleted_at IS NULL ORDER BY cell_id;

-- name: RunsOfSchedule :many
SELECT id, name, status, created_at FROM runs WHERE schedule_id = @schedule_id AND deleted_at IS NULL ORDER BY created_at DESC LIMIT @lim;

-- name: TenantHasLiveRuns :one
SELECT EXISTS (SELECT 1 FROM runs WHERE tenant_id = @tenant_id AND deleted_at IS NULL AND status IN ('pending', 'running', 'cancelling'))::boolean AS live;

-- name: UpdateRunMeta :execrows
UPDATE runs
SET name          = COALESCE(@name::text, name),
    notes         = COALESCE(@notes::text, notes),
    labels        = COALESCE(@labels::jsonb, labels),
    rating_tenant = COALESCE(@rating_tenant::boolean, rating_tenant),
    rating_global = COALESCE(@rating_global::boolean, rating_global),
    updated_at    = now()
WHERE id = @id AND deleted_at IS NULL;

-- name: SetRunStatus :exec
UPDATE runs
SET status = CASE WHEN status = 'cancelling' AND @status IN ('pending', 'running') THEN status ELSE @status END,
    phase = @phase,
    status_reason = CASE WHEN status = 'cancelling' AND @status IN ('pending', 'running') THEN status_reason ELSE @status_reason END,
    started_at  = COALESCE(started_at, @started_at),
    finished_at = COALESCE(@finished_at, finished_at),
    duration_seconds = CASE WHEN @finished_at IS NOT NULL AND started_at IS NOT NULL THEN EXTRACT(EPOCH FROM (@finished_at - started_at)) ELSE duration_seconds END,
    updated_at = now()
WHERE id = @id AND status NOT IN ('completed', 'failed', 'cancelled');

-- name: SetRunProjection :exec
UPDATE runs SET runtime_state = @runtime_state, last_event_id = GREATEST(last_event_id, @last_event_id), updated_at = now() WHERE id = @id;

-- name: SetRunResult :exec
UPDATE runs SET result = @result, summary = @summary, tps = @tps, updated_at = now() WHERE id = @id;

-- name: SetRunKeep :exec
UPDATE runs SET stand_kept = @stand_kept, keep_until = @keep_until, updated_at = now() WHERE id = @id;

-- name: SoftDeleteRun :execrows
-- A deleted run leaves the console at once; its cloud resources are
-- Graphene's to take down until it confirms (CleanupPending).
UPDATE runs SET deleted_at = now(), cleanup_pending = true, updated_at = now()
WHERE id = @id AND deleted_at IS NULL;

-- name: CleanupPending :many
-- Deleted runs whose cloud resources Graphene has not confirmed gone,
-- oldest first.
SELECT id, graphene_namespace, graphene_run_id
FROM runs WHERE deleted_at IS NOT NULL AND cleanup_pending
ORDER BY deleted_at;

-- name: CleanupDone :exec
UPDATE runs SET cleanup_pending = false WHERE id = @id;

-- name: InsertRunEvent :execrows
INSERT INTO run_events (run_id, graphene_id, at, kind, title, subject, status, error, attempt, payload)
VALUES (@run_id, @graphene_id, @at, @kind, @title, @subject, @status, @error, @attempt, @payload)
ON CONFLICT DO NOTHING;

-- name: RunEventsAfter :many
SELECT id, run_id, graphene_id, at, kind, title, subject, status, error, attempt, payload
FROM run_events WHERE run_id = @run_id AND id > @after ORDER BY id LIMIT @lim;

-- name: SetFavorite :exec
INSERT INTO favorites (user_id, tenant_id, kind, target_id) VALUES (@user_id, @tenant_id, @kind, @target_id) ON CONFLICT DO NOTHING;

-- name: UnsetFavorite :execrows
DELETE FROM favorites WHERE user_id = @user_id AND kind = @kind AND target_id = @target_id;

-- name: FavoritesOf :many
SELECT target_id FROM favorites WHERE user_id = @user_id AND tenant_id = @tenant_id AND kind = @kind;

-- name: RunCountsOfTenant :one
SELECT count(*)::int AS total,
       count(*) FILTER (WHERE status = 'pending')::int AS pending,
       count(*) FILTER (WHERE status IN ('running', 'cancelling'))::int AS running,
       count(*) FILTER (WHERE status = 'completed')::int AS completed,
       count(*) FILTER (WHERE status = 'failed')::int AS failed,
       count(*) FILTER (WHERE status = 'cancelled')::int AS cancelled,
       count(*) FILTER (WHERE stand_kept)::int AS kept_stands
FROM runs WHERE tenant_id = @tenant_id AND deleted_at IS NULL;

-- name: RunsByIDs :many
SELECT id, tenant_id, name, status, phase, status_reason, trigger, suite_run_id, cell_id, schedule_id, parent_run_id, test_id, test_name, author_id,
       snapshot, run_spec, summary, result, runtime_state, last_event_id, rating_tenant, rating_global, keep, keep_until, stand_kept, notes, labels,
       graphene_namespace, graphene_run_id, pipeline_revision, tps, duration_seconds, created_at, started_at, finished_at, updated_at, deleted_at, admitted_at, queue, quota_refusals
FROM runs WHERE id = ANY(@ids::uuid[]) AND deleted_at IS NULL;

-- name: TestRunStats :many
SELECT DISTINCT ON (test_id) test_id, id, name, status, started_at, count(*) OVER (PARTITION BY test_id) AS run_count
FROM runs WHERE test_id = ANY(@test_ids::uuid[]) AND deleted_at IS NULL
ORDER BY test_id, created_at DESC;

-- name: SoftDeleteRunsOfTenant :execrows
-- A deleted tenant takes its runs with it: they leave the rating and every
-- list with the tenant.
UPDATE runs SET deleted_at = now(), updated_at = now() WHERE tenant_id = @tenant_id AND deleted_at IS NULL;

-- name: QueuedRuns :many
-- Every package run waiting for the queue, oldest first per tenant.
SELECT id, tenant_id, name, status, phase, status_reason, trigger, suite_run_id, cell_id, schedule_id, parent_run_id, test_id, test_name, author_id,
       snapshot, run_spec, summary, result, runtime_state, last_event_id, rating_tenant, rating_global, keep, keep_until, stand_kept, notes, labels,
       graphene_namespace, graphene_run_id, pipeline_revision, tps, duration_seconds, created_at, started_at, finished_at, updated_at, deleted_at, admitted_at, queue, quota_refusals
FROM runs WHERE deleted_at IS NULL AND suite_run_id IS NULL AND snapshot ? 'pack' AND status = 'pending' AND admitted_at IS NULL ORDER BY tenant_id, created_at, id;

-- name: QueuedRunsOfTenant :many
SELECT id, tenant_id, name, status, phase, status_reason, trigger, suite_run_id, cell_id, schedule_id, parent_run_id, test_id, test_name, author_id,
       snapshot, run_spec, summary, result, runtime_state, last_event_id, rating_tenant, rating_global, keep, keep_until, stand_kept, notes, labels,
       graphene_namespace, graphene_run_id, pipeline_revision, tps, duration_seconds, created_at, started_at, finished_at, updated_at, deleted_at, admitted_at, queue, quota_refusals
FROM runs WHERE tenant_id = @tenant_id AND deleted_at IS NULL AND suite_run_id IS NULL AND snapshot ? 'pack' AND status = 'pending' AND admitted_at IS NULL ORDER BY created_at, id;

-- name: AdmitRun :execrows
UPDATE runs SET admitted_at = now(), queue = '{}'::jsonb, updated_at = now()
WHERE id = @id AND suite_run_id IS NULL AND snapshot ? 'pack' AND status = 'pending' AND admitted_at IS NULL AND deleted_at IS NULL;

-- name: SetRunQueue :exec
UPDATE runs SET queue = @queue WHERE id = @id AND admitted_at IS NULL;

-- name: RequeueRun :execrows
-- The cloud refused the run's machines for a quota without room: the run is
-- queued again as one that never started. Its next start is another
-- execution on the Graphene side (graphene_run_id), so the execution's
-- events go with it: the next one numbers its own from one. The events go
-- only with a run that is taken back (the same condition twice: a
-- modifying CTE runs whatever the outer statement matches).
WITH gone AS (
  DELETE FROM run_events WHERE run_id = @id
    AND EXISTS (SELECT 1 FROM runs r WHERE r.id = @id AND r.suite_run_id IS NULL AND r.snapshot ? 'pack'
                AND r.status IN ('pending', 'running') AND r.deleted_at IS NULL)
)
UPDATE runs SET status = 'pending', phase = 'queued', status_reason = @status_reason, admitted_at = NULL, started_at = NULL,
       finished_at = NULL, queue = @queue, quota_refusals = quota_refusals + 1, runtime_state = '{}'::jsonb, last_event_id = 0,
       graphene_run_id = @graphene_run_id, updated_at = now()
WHERE id = @id AND suite_run_id IS NULL AND snapshot ? 'pack' AND status IN ('pending', 'running') AND deleted_at IS NULL;

-- name: CancelQueuedRun :execrows
-- A queued run never reached Graphene: cancelling it is final at once.
UPDATE runs SET status = 'cancelled', phase = 'done', status_reason = @status_reason, queue = '{}'::jsonb, finished_at = now(), updated_at = now()
WHERE id = @id AND status = 'pending' AND admitted_at IS NULL;

-- name: StartingRuns :many
-- Admitted runs whose machines may not exist yet: the cloud does not count
-- them in its usage, the queue does.
SELECT id, (snapshot->'provider_profile'->>'id')::uuid AS profile_id, run_spec FROM runs
WHERE tenant_id = @tenant_id AND deleted_at IS NULL AND admitted_at IS NOT NULL
  AND status IN ('pending', 'running') AND phase IN ('queued', 'provisioning');

-- name: ProfileNetworkRuns :many
-- Admitted runs of a provider profile whose subnets may still exist in its
-- network: unfinished, kept as a stand, or finished (or kept until) after
-- @since — Graphene's cleanup deletes a subnet only after the run ends.
-- Also the latest admitted run with subnets: its last block is where the
-- next allocation starts. Deleted runs count too: their cloud objects do.
SELECT r.run_spec, r.admitted_at,
       (r.status IN ('pending', 'running', 'cancelling') OR r.stand_kept OR r.finished_at IS NULL
        OR r.finished_at > @since::timestamptz OR COALESCE(r.keep_until > @since::timestamptz, false))::bool AS holds
FROM runs r
WHERE r.tenant_id = @tenant_id AND r.snapshot->'provider_profile'->>'id' = @profile_id::text AND r.admitted_at IS NOT NULL
  AND (r.status IN ('pending', 'running', 'cancelling') OR r.stand_kept OR r.finished_at IS NULL
       OR r.finished_at > @since::timestamptz OR r.keep_until > @since::timestamptz
       OR r.id = (SELECT l.id FROM runs l
                  WHERE l.tenant_id = @tenant_id AND l.snapshot->'provider_profile'->>'id' = @profile_id::text
                    AND l.admitted_at IS NOT NULL AND jsonb_array_length(COALESCE(l.run_spec->'network'->'subnets', '[]'::jsonb)) > 0
                  ORDER BY l.admitted_at DESC, l.id DESC LIMIT 1))
ORDER BY r.admitted_at, r.id;

-- name: SetQueuedRunSpec :execrows
-- The queue writes the subnets it allocated into the spec of a run it
-- admits, before the run is handed to Graphene.
UPDATE runs SET run_spec = @run_spec, pipeline_revision = @pipeline_revision, updated_at = now()
WHERE id = @id AND status = 'pending' AND deleted_at IS NULL;

-- name: RunsByShortIDs :many
-- The tenant's runs, deleted ones too, whose id starts with one of the
-- given eight characters: the cloud names of a run's machines carry them.
SELECT id, status, finished_at, keep_until, deleted_at
FROM runs WHERE tenant_id = @tenant_id AND left(id::text, 8) = ANY(@shorts::text[]);

-- name: ScoredRunsOfTestLine :many
-- The tenant's completed runs of one test line (owner/name@vN/key: the
-- snapshot's address owner/name@X.Y.Z/key with its version cut to the
-- major line, as packpages writes it), created
-- before a moment, that recorded the measure, newest first: the runs a
-- run's score is compared with.
SELECT id, tenant_id, name, status, phase, status_reason, trigger, suite_run_id, cell_id, schedule_id, parent_run_id, test_id, test_name, author_id,
       snapshot, run_spec, summary, result, runtime_state, last_event_id, rating_tenant, rating_global, keep, keep_until, stand_kept, notes, labels,
       graphene_namespace, graphene_run_id, pipeline_revision, tps, duration_seconds, created_at, started_at, finished_at, updated_at, deleted_at, admitted_at, queue, quota_refusals
FROM runs
WHERE tenant_id = @tenant_id AND deleted_at IS NULL AND status = 'completed'
  AND regexp_replace(snapshot->'pack'->>'test', '^([^@]+)@([0-9]+)\.[^/]*/', '\1@v\2/') = @line::text
  AND summary->'package_measures' ? @measure::text
  AND created_at < @created_before
ORDER BY created_at DESC
LIMIT @lim;
