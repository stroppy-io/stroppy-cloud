-- name: PutRunResult :exec
-- Idempotent on (run, measure, labels): a replayed record overwrites.
INSERT INTO run_results (run_id, measure, value, unit, better, labels, class, hardware, calib, origin, provider, region, test, version, recorded_at)
VALUES (@run_id, @measure, @value, @unit, @better, @labels, @class, @hardware, @calib, @origin, @provider, @region, @test, @version, @recorded_at)
ON CONFLICT (run_id, measure, labels) DO UPDATE SET
    value = EXCLUDED.value, unit = EXCLUDED.unit, better = EXCLUDED.better, recorded_at = EXCLUDED.recorded_at
WHERE EXCLUDED.recorded_at >= run_results.recorded_at;

-- name: RunResultsOfRun :many
SELECT run_id, measure, value, unit, better, labels, class, hardware, calib, origin, provider, region, test, version, recorded_at
FROM run_results WHERE run_id = @run_id ORDER BY measure, labels;

-- name: TestRatingVersions :many
-- The versions of one test that recorded rows of completed, not deleted runs inside the scope: one tenant's
-- runs opted into the tenant rating, or the runs published to the global one.
SELECT DISTINCT rr.version FROM run_results rr
JOIN runs r ON r.id = rr.run_id
WHERE rr.test = @test
  AND r.deleted_at IS NULL AND r.status = 'completed'
  AND ((@tenant_id::text <> '' AND r.tenant_id::text = @tenant_id::text AND r.rating_tenant) OR (@tenant_id::text = '' AND r.rating_global))
  AND rr.recorded_at >= @since::timestamptz
ORDER BY rr.version;

-- name: RatedTests :many
-- The owner's tests with results of completed, not deleted runs
-- published to the global rating since the time, with how many runs.
SELECT rr.test, count(DISTINCT rr.run_id)::bigint AS runs
FROM run_results rr
JOIN runs r ON r.id = rr.run_id
WHERE starts_with(rr.test, @owner::text || '/')
  AND r.deleted_at IS NULL AND r.status = 'completed' AND r.rating_global
  AND rr.recorded_at >= @since::timestamptz
GROUP BY rr.test
ORDER BY rr.test;

-- name: TestRatingRows :many
-- The recorded rows of one rank declaration over the same scope, with the
-- launch inputs (compare_by) and the tenant of each run.
SELECT rr.version, rr.measure, rr.unit, rr.better, rr.value, rr.labels, rr.class, rr.hardware, rr.origin, rr.provider, rr.region,
       rr.run_id, rr.recorded_at, r.finished_at, r.run_spec->'inputs' AS inputs, t.name AS tenant_name,
       r.result->'hardware_groups' AS machines
FROM run_results rr
JOIN runs r ON r.id = rr.run_id
JOIN tenants t ON t.id = r.tenant_id
WHERE rr.test = @test AND rr.version = ANY(@versions::text[]) AND rr.measure = @measure
  AND r.deleted_at IS NULL AND r.status = 'completed'
  AND ((@tenant_id::text <> '' AND r.tenant_id::text = @tenant_id::text AND r.rating_tenant) OR (@tenant_id::text = '' AND r.rating_global))
  AND rr.recorded_at >= @since::timestamptz
  AND (@origin::text = '' OR rr.origin = @origin)
ORDER BY rr.version, rr.recorded_at, rr.run_id;

-- name: TenantQueryRows :many
-- The recorded rows of one measure over a tenant's completed, not deleted
-- runs inside a window, with what each run was: its labels, the platform's
-- facts about it and the launch inputs that are no secrets. Bounded: a query
-- over more rows is refused, not read in parts.
SELECT rr.test, rr.version, rr.value, rr.unit, rr.better, rr.labels, rr.class, rr.hardware, rr.origin,
       rr.provider, rr.region, rr.run_id, rr.recorded_at, r.snapshot->'pack'->'visible_inputs' AS inputs
FROM run_results rr
JOIN runs r ON r.id = rr.run_id
WHERE r.tenant_id = @tenant_id AND r.deleted_at IS NULL AND r.status = 'completed'
  AND rr.measure = @measure AND (@test::text = '' OR rr.test = @test)
  AND rr.recorded_at >= @since::timestamptz
ORDER BY rr.recorded_at, rr.run_id
LIMIT @max_rows;

-- name: TenantQueryMeasures :many
-- The measures the tenant's completed runs recorded, each with a test that
-- recorded it, the last unit and direction they were recorded with, how
-- many rows stand behind them and the release of the latest row (its words
-- name the measure and the test).
SELECT rr.measure, rr.test, max(rr.unit) AS unit, max(rr.better) AS better, count(*) AS runs,
       (array_agg(rr.version ORDER BY rr.recorded_at DESC, rr.run_id DESC))[1]::text AS version
FROM run_results rr
JOIN runs r ON r.id = rr.run_id
WHERE r.tenant_id = @tenant_id AND r.deleted_at IS NULL AND r.status = 'completed'
GROUP BY rr.measure, rr.test
ORDER BY rr.measure, rr.test
LIMIT @max_measures;
