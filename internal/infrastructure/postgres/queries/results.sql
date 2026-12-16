-- name: PutRunResult :exec
-- Idempotent on (run, measure, labels): a replayed record overwrites.
INSERT INTO run_results (run_id, measure, value, unit, better, labels, class, hardware, calib, origin, provider, region, pack, test, recorded_at)
VALUES (@run_id, @measure, @value, @unit, @better, @labels, @class, @hardware, @calib, @origin, @provider, @region, @pack, @test, @recorded_at)
ON CONFLICT (run_id, measure, labels) DO UPDATE SET
    value = EXCLUDED.value, unit = EXCLUDED.unit, better = EXCLUDED.better, recorded_at = EXCLUDED.recorded_at
WHERE EXCLUDED.recorded_at >= run_results.recorded_at;

-- name: RunResultsOfRun :many
SELECT run_id, measure, value, unit, better, labels, class, hardware, calib, origin, provider, region, pack, test, recorded_at
FROM run_results WHERE run_id = @run_id ORDER BY measure, labels;

-- name: RunResultMedian :one
-- The median of a measure over comparable runs: same pack line and test,
-- labels containing the given ones.
SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY value) AS median
FROM run_results
WHERE measure = @measure AND test = @test AND pack LIKE @pack AND labels @> @labels::jsonb AND origin <> 'brought';

-- name: RunResultBest :one
-- The best value (by the measure's better direction) over comparable runs.
SELECT DISTINCT ON (pack) value, pack, recorded_at FROM run_results
WHERE measure = @measure AND test = @test AND pack LIKE @pack AND labels @> @labels::jsonb AND origin <> 'brought'
ORDER BY pack, CASE WHEN @better::text = 'higher' THEN -value ELSE value END, recorded_at DESC
LIMIT 1;

-- name: RunResultLatest :one
SELECT value, pack, recorded_at FROM run_results
WHERE measure = @measure AND test = @test AND pack LIKE @pack AND labels @> @labels::jsonb
ORDER BY recorded_at DESC LIMIT 1;

-- name: RunResult :one
SELECT run_id, measure, value, unit, better, labels, class, hardware, calib, origin, provider, region, pack, test, recorded_at
FROM run_results WHERE run_id = @run_id AND measure = @measure AND labels = @labels::jsonb;

-- name: PackRatingPacks :many
-- The versions of one package line (owner/name) with their tests that
-- recorded rows of completed, not deleted runs inside the scope: one tenant's
-- runs opted into the tenant rating, or the runs published to the global one.
SELECT DISTINCT rr.pack, rr.test FROM run_results rr
JOIN runs r ON r.id = rr.run_id
WHERE starts_with(rr.pack, @line::text || '@')
  AND r.deleted_at IS NULL AND r.status = 'completed'
  AND ((@tenant_id::text <> '' AND r.tenant_id::text = @tenant_id::text AND r.rating_tenant) OR (@tenant_id::text = '' AND r.rating_global))
  AND rr.recorded_at >= @since::timestamptz
  AND (@test::text = '' OR rr.test = @test)
ORDER BY rr.pack, rr.test;

-- name: PackRatingLines :many
-- The owner's package lines with results of completed, not deleted runs
-- published to the global rating since the time, with how many runs.
SELECT split_part(rr.pack, '@', 1)::text AS line, count(DISTINCT rr.run_id)::bigint AS runs
FROM run_results rr
JOIN runs r ON r.id = rr.run_id
WHERE starts_with(rr.pack, @owner::text || '/')
  AND r.deleted_at IS NULL AND r.status = 'completed' AND r.rating_global
  AND rr.recorded_at >= @since::timestamptz
GROUP BY line
ORDER BY line;

-- name: PackRatingRows :many
-- The recorded rows of one rank declaration over the same scope, with the
-- launch inputs (compare_by) and the tenant of each run.
SELECT rr.pack, rr.test, rr.measure, rr.unit, rr.better, rr.value, rr.labels, rr.class, rr.hardware, rr.origin, rr.provider, rr.region,
       rr.run_id, rr.recorded_at, r.finished_at, r.run_spec->'inputs' AS inputs, t.name AS tenant_name,
       r.result->'hardware_groups' AS machines
FROM run_results rr
JOIN runs r ON r.id = rr.run_id
JOIN tenants t ON t.id = r.tenant_id
WHERE rr.pack = ANY(@packs::text[]) AND rr.test = @test AND rr.measure = @measure
  AND r.deleted_at IS NULL AND r.status = 'completed'
  AND ((@tenant_id::text <> '' AND r.tenant_id::text = @tenant_id::text AND r.rating_tenant) OR (@tenant_id::text = '' AND r.rating_global))
  AND rr.recorded_at >= @since::timestamptz
  AND (@origin::text = '' OR rr.origin = @origin)
ORDER BY rr.pack, rr.recorded_at, rr.run_id;

-- name: TenantQueryRows :many
-- The recorded rows of one measure over a tenant's completed, not deleted
-- runs inside a window, with what each run was: its labels, the platform's
-- facts about it and the launch inputs that are no secrets. Bounded: a query
-- over more rows is refused, not read in parts.
SELECT rr.pack, rr.test, rr.value, rr.unit, rr.better, rr.labels, rr.class, rr.hardware, rr.origin,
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
       (array_agg(rr.pack ORDER BY rr.recorded_at DESC, rr.run_id DESC))[1]::text AS pack
FROM run_results rr
JOIN runs r ON r.id = rr.run_id
WHERE r.tenant_id = @tenant_id AND r.deleted_at IS NULL AND r.status = 'completed'
GROUP BY rr.measure, rr.test
ORDER BY rr.measure, rr.test
LIMIT @max_measures;
