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
       graphene_namespace, graphene_run_id, pipeline_revision, tps, duration_seconds, created_at, started_at, finished_at, updated_at, deleted_at, admitted_at, queue
FROM runs WHERE id = @id;

-- name: RunByIdempotencyKey :one
SELECT id FROM runs WHERE tenant_id = @tenant_id AND idempotency_key = @key AND deleted_at IS NULL;

-- name: RunsOfTenant :many
SELECT id, tenant_id, name, status, phase, status_reason, trigger, suite_run_id, cell_id, schedule_id, parent_run_id, test_id, test_name, author_id,
       snapshot, run_spec, summary, result, runtime_state, last_event_id, rating_tenant, rating_global, keep, keep_until, stand_kept, notes, labels,
       graphene_namespace, graphene_run_id, pipeline_revision, tps, duration_seconds, created_at, started_at, finished_at, updated_at, deleted_at, admitted_at, queue
FROM runs
WHERE tenant_id = @tenant_id AND deleted_at IS NULL
  AND (@search::text = '' OR name ILIKE '%' || @search::text || '%' OR test_name ILIKE '%' || @search::text || '%')
  AND (@author_id::text = '' OR author_id::text = @author_id::text)
  AND (COALESCE(cardinality(@statuses::text[]), 0) = 0 OR status = ANY(@statuses::text[]))
  AND (COALESCE(cardinality(@kinds::text[]), 0) = 0 OR summary->>'db_kind' = ANY(@kinds::text[]))
  AND (COALESCE(cardinality(@profiles::text[]), 0) = 0 OR summary->'provider_profile'->>'id' = ANY(@profiles::text[]))
  AND (COALESCE(cardinality(@triggers::text[]), 0) = 0 OR trigger = ANY(@triggers::text[]))
  AND (@test_id::text = '' OR test_id::text = @test_id::text)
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
       graphene_namespace, graphene_run_id, pipeline_revision, tps, duration_seconds, created_at, started_at, finished_at, updated_at, deleted_at, admitted_at, queue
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

-- name: RunsWithoutQPSSeries :many
-- Finished runs with a result whose throughput series was never stored (backfill).
SELECT id, tenant_id, name, status, phase, status_reason, trigger, suite_run_id, cell_id, schedule_id, parent_run_id, test_id, test_name, author_id,
       snapshot, run_spec, summary, result, runtime_state, last_event_id, rating_tenant, rating_global, keep, keep_until, stand_kept, notes, labels,
       graphene_namespace, graphene_run_id, pipeline_revision, tps, duration_seconds, created_at, started_at, finished_at, updated_at, deleted_at, admitted_at, queue
FROM runs
WHERE deleted_at IS NULL AND status IN ('completed', 'failed', 'cancelled') AND result IS NOT NULL AND NOT (summary ? 'qps_series')
ORDER BY finished_at DESC NULLS LAST
LIMIT @lim;

-- name: RunsWithStaleHeadline :many
-- Finished runs with a result whose headline an older derivation produced (backfill).
SELECT id, tenant_id, name, status, phase, status_reason, trigger, suite_run_id, cell_id, schedule_id, parent_run_id, test_id, test_name, author_id,
       snapshot, run_spec, summary, result, runtime_state, last_event_id, rating_tenant, rating_global, keep, keep_until, stand_kept, notes, labels,
       graphene_namespace, graphene_run_id, pipeline_revision, tps, duration_seconds, created_at, started_at, finished_at, updated_at, deleted_at, admitted_at, queue
FROM runs
WHERE deleted_at IS NULL AND status IN ('completed', 'failed', 'cancelled') AND result IS NOT NULL
  AND coalesce((summary->>'headline_rev')::int, 0) < @rev::int
ORDER BY finished_at DESC NULLS LAST
LIMIT @lim;

-- name: SetRunHeadline :exec
-- A derived field: updated_at stays, the run did not change.
UPDATE runs SET summary = jsonb_set(jsonb_set(summary, '{headline}', @headline::jsonb), '{headline_rev}', to_jsonb(@rev::int)) WHERE id = @id;

-- name: SetRunNativeProgress :exec
-- stroppy's own workload progress sampled while the run is live; a derived
-- field, updated_at stays.
UPDATE runs SET summary = jsonb_set(summary, '{native_progress}', @progress::jsonb) WHERE id = @id;

-- name: SetRunQPSSeries :exec
-- A derived field: updated_at stays, the run did not change.
UPDATE runs SET summary = jsonb_set(summary, '{qps_series}', @series::jsonb) WHERE id = @id;

-- name: SetRunKeep :exec
UPDATE runs SET stand_kept = @stand_kept, keep_until = @keep_until, updated_at = now() WHERE id = @id;

-- name: SoftDeleteRun :execrows
UPDATE runs SET deleted_at = now(), updated_at = now() WHERE id = @id AND deleted_at IS NULL;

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

-- name: RatingRuns :many
-- Completed, opted-in runs ranked by a headline metric. A number means
-- something only next to runs of the same scenario on the same hardware, so
-- each row carries both: the scenario is the workload's scripts (tpcc/tx and
-- tpcc/procs differ: one round trip per statement or per transaction), the
-- hardware is the stand without its runner, machines grouped by vCPU, memory,
-- platform and data disk type ("2x4c16g:standard-v3:network-ssd+1x2c4g:standard-v3:").
-- One row per configuration (tenant, database, topology, workload, scenario,
-- hardware, provider) over the runs the filters keep (the period is the
-- window, the last 30 days by default): its value is the best of those
-- runs and links that run; the median and the run count beside it say how
-- typical the best is.
-- Each scenario ranks by its own metric: the parallel arrays @scenario_keys,
-- @scenario_metrics and @scenario_higher say which, and a scenario not in
-- them is not on the page. Places count within a scenario, so the page is
-- ordered by scenario first.
-- scale_factor is the one scale every segment that sets one agrees on; NULL
-- when none sets it or they differ.
WITH z AS (
SELECT x.*, s.metric, s.higher, (x.summary->'headline'->>s.metric)::float8 AS value,
       concat_ws('|', x.tenant_id::text, x.summary->>'db_kind', x.summary->>'db_version', (x.summary->'topology')::text,
                 x.summary->>'workload_name', x.summary->>'provider_kind', x.scenario, x.hardware) AS config
FROM (
  SELECT r.id, r.tenant_id, r.name, r.author_id, r.summary, r.finished_at, r.tps,
         t.name AS tenant_name, t.public_name AS tenant_public_name,
         coalesce((SELECT string_agg(DISTINCT sg->'workload'->>'script', '+' ORDER BY sg->'workload'->>'script')
                   FROM jsonb_array_elements(coalesce(r.snapshot->'workload'->'segments', '[]'::jsonb)) sg
                   WHERE coalesce(sg->'workload'->>'script', '') <> ''), '') AS scenario,
         (SELECT CASE WHEN count(DISTINCT (sg->'workload'->>'scale_factor')::float8) = 1
                      THEN min((sg->'workload'->>'scale_factor')::float8) END
          FROM jsonb_array_elements(coalesce(r.snapshot->'workload'->'segments', '[]'::jsonb)) sg
          WHERE jsonb_typeof(sg->'workload'->'scale_factor') = 'number') AS scale_factor,
         coalesce((SELECT string_agg(h.n || 'x' || h.cpu || 'c' || h.mem || 'g:' || h.platform || ':' || h.disk, '+'
                                     ORDER BY h.cpu DESC, h.mem DESC, h.n DESC, h.platform, h.disk)
                   FROM (SELECT (m->>'cpu')::int AS cpu, (m->>'memory_gb')::int AS mem,
                                coalesce(m->>'instance_type', '') AS platform, coalesce(m->>'disk_type', '') AS disk, count(*) AS n
                         FROM jsonb_array_elements(coalesce(r.snapshot->'machines', '[]'::jsonb)) m
                         WHERE m->>'role' <> 'runner' GROUP BY 1, 2, 3, 4) h), '') AS hardware
  FROM runs r JOIN tenants t ON t.id = r.tenant_id
  WHERE r.deleted_at IS NULL AND r.status = 'completed'
    AND coalesce(r.summary->>'db_kind', '') NOT IN ('', 'external', 'noop')
    AND ((@tenant_id::text <> '' AND r.tenant_id::text = @tenant_id::text AND r.rating_tenant) OR (@tenant_id::text = '' AND r.rating_global))
    AND (COALESCE(cardinality(@kinds::text[]), 0) = 0 OR r.summary->>'db_kind' = ANY(@kinds::text[]))
    AND (COALESCE(cardinality(@versions::text[]), 0) = 0 OR r.summary->>'db_version' = ANY(@versions::text[]))
    AND (COALESCE(cardinality(@providers::text[]), 0) = 0 OR r.summary->>'provider_kind' = ANY(@providers::text[]))
    AND (COALESCE(cardinality(@stroppy_versions::text[]), 0) = 0 OR r.summary->>'stroppy_version' = ANY(@stroppy_versions::text[]))
    AND (@since::timestamptz < '1970-01-02'::timestamptz OR r.finished_at >= @since::timestamptz)
) x
JOIN unnest(@scenario_keys::text[], @scenario_metrics::text[], @scenario_higher::boolean[]) AS s(scenario, metric, higher)
  ON s.scenario = x.scenario
WHERE x.summary->'headline' ? s.metric
  AND (COALESCE(cardinality(@hardware::text[]), 0) = 0 OR x.hardware = ANY(@hardware::text[]))
), agg AS (
SELECT config, percentile_cont(0.5) WITHIN GROUP (ORDER BY value) AS median, count(*) AS runs,
       max(finished_at) AS last_run
FROM z GROUP BY config
)
SELECT y.id, y.tenant_id, y.name, y.author_id, y.summary, y.finished_at, y.tps,
       y.tenant_name, y.tenant_public_name, y.scenario, y.scale_factor::float8 AS scale_factor, y.hardware, y.metric::text AS metric,
       y.value::float8 AS value, y.median::float8 AS median, y.runs::int8 AS runs,
       y.last_run::timestamptz AS last_run_at
FROM (
SELECT z.*, a.median, a.runs, a.last_run,
       row_number() OVER (PARTITION BY z.config ORDER BY CASE WHEN z.higher THEN -z.value ELSE z.value END, z.finished_at DESC, z.id) AS nth
FROM z JOIN agg a ON a.config = z.config
) y
WHERE y.nth = 1
ORDER BY y.scenario, CASE WHEN y.higher THEN -y.value ELSE y.value END, y.finished_at DESC
LIMIT @lim OFFSET @off;

-- name: RatingFacets :many
-- The scenarios and hardware the rating can be narrowed to: every pair that
-- has at least one rated run.
SELECT DISTINCT
       coalesce((SELECT string_agg(DISTINCT sg->'workload'->>'script', '+' ORDER BY sg->'workload'->>'script')
                 FROM jsonb_array_elements(coalesce(r.snapshot->'workload'->'segments', '[]'::jsonb)) sg
                 WHERE coalesce(sg->'workload'->>'script', '') <> ''), '') AS scenario,
       coalesce((SELECT string_agg(h.n || 'x' || h.cpu || 'c' || h.mem || 'g:' || h.platform || ':' || h.disk, '+'
                                   ORDER BY h.cpu DESC, h.mem DESC, h.n DESC, h.platform, h.disk)
                 FROM (SELECT (m->>'cpu')::int AS cpu, (m->>'memory_gb')::int AS mem,
                              coalesce(m->>'instance_type', '') AS platform, coalesce(m->>'disk_type', '') AS disk, count(*) AS n
                       FROM jsonb_array_elements(coalesce(r.snapshot->'machines', '[]'::jsonb)) m
                       WHERE m->>'role' <> 'runner' GROUP BY 1, 2, 3, 4) h), '') AS hardware
FROM runs r
WHERE r.deleted_at IS NULL AND r.status = 'completed'
  AND coalesce(r.summary->>'db_kind', '') NOT IN ('', 'external', 'noop')
  AND ((@tenant_id::text <> '' AND r.tenant_id::text = @tenant_id::text AND r.rating_tenant) OR (@tenant_id::text = '' AND r.rating_global))
ORDER BY 1, 2;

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
       graphene_namespace, graphene_run_id, pipeline_revision, tps, duration_seconds, created_at, started_at, finished_at, updated_at, deleted_at, admitted_at, queue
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
-- Every run still waiting for the queue, oldest first per tenant.
SELECT id, tenant_id, name, status, phase, status_reason, trigger, suite_run_id, cell_id, schedule_id, parent_run_id, test_id, test_name, author_id,
       snapshot, run_spec, summary, result, runtime_state, last_event_id, rating_tenant, rating_global, keep, keep_until, stand_kept, notes, labels,
       graphene_namespace, graphene_run_id, pipeline_revision, tps, duration_seconds, created_at, started_at, finished_at, updated_at, deleted_at, admitted_at, queue
FROM runs WHERE deleted_at IS NULL AND status = 'pending' AND admitted_at IS NULL ORDER BY tenant_id, created_at, id;

-- name: QueuedRunsOfTenant :many
SELECT id, tenant_id, name, status, phase, status_reason, trigger, suite_run_id, cell_id, schedule_id, parent_run_id, test_id, test_name, author_id,
       snapshot, run_spec, summary, result, runtime_state, last_event_id, rating_tenant, rating_global, keep, keep_until, stand_kept, notes, labels,
       graphene_namespace, graphene_run_id, pipeline_revision, tps, duration_seconds, created_at, started_at, finished_at, updated_at, deleted_at, admitted_at, queue
FROM runs WHERE tenant_id = @tenant_id AND deleted_at IS NULL AND status = 'pending' AND admitted_at IS NULL ORDER BY created_at, id;

-- name: AdmitRun :execrows
UPDATE runs SET admitted_at = now(), queue = '{}'::jsonb, updated_at = now()
WHERE id = @id AND status = 'pending' AND admitted_at IS NULL AND deleted_at IS NULL;

-- name: SetRunQueue :exec
UPDATE runs SET queue = @queue WHERE id = @id AND admitted_at IS NULL;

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

-- name: LiveCellCounts :many
-- Admitted, unfinished cells per suite run of a tenant.
SELECT suite_run_id::uuid AS suite_run_id, count(*)::int AS n FROM runs
WHERE tenant_id = @tenant_id AND deleted_at IS NULL AND admitted_at IS NOT NULL AND suite_run_id IS NOT NULL
  AND status IN ('pending', 'running', 'cancelling')
GROUP BY suite_run_id;

-- name: RunsWithoutTopology :many
-- Runs stored before the topology shape (backfill).
SELECT id, snapshot FROM runs WHERE NOT (summary ? 'topology') ORDER BY created_at LIMIT @lim;

-- name: SetRunTopology :exec
UPDATE runs SET summary = jsonb_set(summary, '{topology}', @topology::jsonb),
                snapshot = jsonb_set(snapshot, '{topology}', @topology::jsonb)
WHERE id = @id;
