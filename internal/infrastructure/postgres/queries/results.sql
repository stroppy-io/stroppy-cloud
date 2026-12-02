-- name: PutRunResult :exec
-- Idempotent on (run, measure, labels): a replayed record overwrites.
INSERT INTO run_results (run_id, measure, value, unit, better, labels, class, hardware, calib, origin, provider, region, pack, test, recorded_at)
VALUES (@run_id, @measure, @value, @unit, @better, @labels, @class, @hardware, @calib, @origin, @provider, @region, @pack, @test, now())
ON CONFLICT (run_id, measure, labels) DO UPDATE SET
    value = EXCLUDED.value, unit = EXCLUDED.unit, better = EXCLUDED.better, recorded_at = run_results.recorded_at;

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
