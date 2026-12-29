# Telemetry archive

The shared Victoria stores drop telemetry by age and size and know nothing of
runs. People come back to a run of a rating, or to one with a share link, long
after that, so its metrics, logs and traces are copied into three Victoria
stores of their own that never expire.

## Rules

- Copied: every completed run of a rating, the tenant's own or the public one,
  and every completed run with a share link that works. The copy starts ten minutes after the run
  ends, when its last telemetry has arrived.
- A run's telemetry leaves the archive only when the run is deleted. Losing
  its place in a rating or its link changes nothing.
- Metrics and logs are copied whole. Traces of one run are kept up to
  `run_traces_mb`; past that the oldest spans stay and the number of dropped
  ones is recorded.
- Each store has its share of the disk. Past `warn_percent` of any of them the
  platform status page shows a warning; past `stop_percent` no new run is
  copied until someone enlarges the disk. The server never deletes anything to
  make room.
- A failed copy is retried after five minutes, then with a doubled pause up to
  six hours. Every retry first removes what the failed attempt left.

Metrics are read an hour of the run at a time, log lines and spans a minute at
a time: VictoriaLogs and VictoriaTraces cut an answer after 30 seconds
(`-search.maxQueryDuration`), and a database can log 50,000 lines a minute.

The loop runs on the leader (`internal/domain/archive`), the stores are
reached over their public HTTP (`internal/infrastructure/telemetryarchive`),
and `run_archives` keeps which runs are archived.

## Reading

Every page of an archived run reads the archive, any other run reads the
shared stores through Graphene; the switch happens once the copy is complete.
Both sides run the same drivers (`graphene/pkg/telemetry`), so queries, limits,
page tokens and refusals are the same. An archive that does not answer is an
error of the page: the server never falls back to the shared stores, which may
hold only part of the run.

## Settings

Nothing set: no archive. Half of it set: the server does not start.

| Variable | Default | Meaning |
|---|---|---|
| `STROPPY_INFRA_ARCHIVE_SHARED_TRACES_URL` | | the shared VictoriaTraces, copied from |
| `STROPPY_INFRA_ARCHIVE_METRICS_URL` | | the archive's VictoriaMetrics |
| `STROPPY_INFRA_ARCHIVE_LOGS_URL` | | the archive's VictoriaLogs |
| `STROPPY_INFRA_ARCHIVE_TRACES_URL` | | the archive's VictoriaTraces |
| `STROPPY_INFRA_ARCHIVE_METRICS_GB` | `80` | disk of the metrics, GiB |
| `STROPPY_INFRA_ARCHIVE_LOGS_GB` | `5` | disk of the logs, GiB |
| `STROPPY_INFRA_ARCHIVE_TRACES_GB` | `15` | disk of the traces, GiB |
| `STROPPY_INFRA_ARCHIVE_WARN_PERCENT` | `80` | share at which the status page warns |
| `STROPPY_INFRA_ARCHIVE_STOP_PERCENT` | `90` | share at which copying stops |
| `STROPPY_INFRA_ARCHIVE_RUN_TRACES_MB` | `100` | traces kept of one run, MiB |
| `STROPPY_INFRA_ARCHIVE_INTERVAL` | `5m` | how often runs are looked for |
| `STROPPY_INFRA_ARCHIVE_READ_TIMEOUT` | `30s` | deadline of one read of an archived run |

The shared metrics and logs are the addresses the server already has,
`STROPPY_INFRA_PACKS_RUN_METRICS_URL` and
`STROPPY_INFRA_PACKS_VICTORIA_LOGS_URL`.

## The stores

Three single-node stores, reachable from the server only: they have no
authentication, and two of them delete on request.

| Store | Image | Flags | Disk |
|---|---|---|---|
| metrics | `victoriametrics/victoria-metrics:v1.151.0` | `-retentionPeriod=100y -dedup.minScrapeInterval=1ms -disablePerDayIndex -search.maxSeries=200000` | 80 GiB |
| logs | `victoriametrics/victoria-logs:v1.52.0` | `-retentionPeriod=100y -delete.enable -insert.maxLineSizeBytes=8MiB` | 5 GiB |
| traces | `victoriametrics/victoria-traces:v0.13.0` | `-retentionPeriod=100y -delete.enable -search.streamFieldsLookbehind=87600h` | 15 GiB |

- `-dedup.minScrapeInterval=1ms` makes a sample written twice count once.
- `-disablePerDayIndex` drops the index by day: a run lives for hours and is
  always asked about by its own id.
- `-search.maxSeries` lets a machine with many series list them: the Metrics
  tab asks the index machine by machine, and the default of 30,000 refuses
  the largest ones. The shared store needs the same. No value of it covers a
  whole tenant: a cold index may start a read from the tenant's label and
  answer 422 past fifty times this limit, so the server asks up to three times.
- `-insert.maxLineSizeBytes` is above the largest row the store keeps
  (2 MiB); the default would drop long lines silently.
- `-search.streamFieldsLookbehind` is how far back the traces' store looks for
  service names, which a reader asks for first; by default runs older than
  three days would show no traces.
- Do not set a limit of disk usage in the logs' or the traces' store
  (`-retention.maxDiskSpaceUsageBytes`): it deletes the oldest runs.

Deleting a run frees its samples, lines and spans. VictoriaMetrics keeps the
index entries of deleted series, so the metrics' disk hardly shrinks; an
archive that is full needs a bigger disk.
