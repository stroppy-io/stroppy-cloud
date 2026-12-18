# Local server with Docker Compose

The packaging follows `gopherex/iam`: build the SPA with Node, embed `web/dist`
in a static Go binary, then copy the binary into
`gcr.io/distroless/static-debian12:nonroot`. One process serves API and UI.
There is no separate frontend container or runtime Node/Nginx dependency.
Stroppy also includes five pipeline binaries from the same checkout under
`/opt/stroppy/pipelines`: run, provider-verify, provider-config and quotas. The server
publishes those binaries to tenant namespaces through Graphene using the SDK's
`selfbuild.PushBinary`, then registers their exported manifests. Publication
does not invoke the pipeline CLI's `push` command, which rebuilds from source
and requires a Go toolchain.

Compose starts this image, PostgreSQL 17 and Ory Kratos (`kratos/`, the
identity: login, registration, verification and recovery codes, TOTP),
waits for the healthchecks and lets the server apply migrations. Kratos
keeps its state in a `kratos` database of the same PostgreSQL instance
(created by `postgres/init`); its courier sends every e-mail to Mailpit
(`http://localhost:8025`, host port `STROPPY_MAILPIT_HTTP_PORT`), nothing leaves the machine. PostgreSQL data
lives in the `pgdata` volume. The server is published on `127.0.0.1:18347`,
Kratos public on `127.0.0.1:4433` (admin on `:4434`). Sign in through the
UI — register, then confirm the e-mail in Mailpit; invites and the admin
bootstrap match by verified e-mail (`deployments/kratos/README.md`).

## Start

Prerequisites: Docker with Compose v2 and an existing Graphene cluster with
workers/providers configured for the intended workloads. Local Go, Node,
Kubernetes access and a Docker socket inside the server are not required to
build or start the Compose stack.

```sh
cp .env.compose.example .env.compose
chmod 600 .env.compose
# Set STROPPY_INFRA_GRAPHENE_TOKEN in .env.compose using your editor.
make dev
```

`STROPPY_DEV_USERS` (`token=email[=Display name],…`) turns an installation
without Kratos into dev mode: static tokens are the only sign-in
(`auth.mode: dev`), for tests and Kratos-less runs. With Kratos configured
the server refuses to start (the error names `STROPPY_DEV_USERS` and the
Kratos settings): a static token beside a real sign-in is a back door. Dev
mode is local by definition — the server also refuses a non-loopback
listener (`127.0.0.1`, `::1`, `localhost`) — and logs a warning: never expose
such an installation, the tokens are the passwords. The compose stand is
Kratos-only: `make stand-seed` (deployments/stand/seed.py) creates the
identity `dev@stroppy.local` (name Dev, verified address, password
`Stroppy-dev-2026!`, platform admin through `STROPPY_ADMIN_EMAILS`), makes it
owner of the tenant `acme`, mints the CI token `stand-seed` and publishes the
fixture packages — idempotent on rerun.

The stand runs its own VictoriaLogs (`victoria-logs`, nothing stored beyond
the validation requests): the package checks ask it about every LogsQL
expression (`STROPPY_INFRA_PACKS_VICTORIA_LOGS_URL=http://victoria-logs:9428`).
An installation without one must set the address of its VictoriaLogs the
same way — with none, a publish refuses on every logs query with that cause
and the editor reports them unchecked; `pack test` without a server never
validates them and prints the warning.

A run's telemetry needs one setting, `STROPPY_INFRA_PACKS_RUN_METRICS_URL`
(default empty): the VictoriaMetrics or Prometheus HTTP API as the run's
worker reaches it. The worker runs where Graphene executes runs, so on a
cluster it is the service's name, for example
`http://vmsingle-vm.observability.svc.cluster.local:8428`. The compose sets
that address, the store of the cluster whose Graphene the stand uses by
default; a stand on another cluster names its own. With
none the live charts stay empty, a metric condition fails the run with the
`metrics_unavailable` cause, and so does a step whose window a metric opens.
The run's containers need no address: their telemetry goes to the local
intake of the executor on each machine, which forwards it under the
executor's credential. A run carries no credential of its own: no setting
hands one to the containers or the packages of a tenant.

Set Graphene's address and TLS mode alongside the token if using a different
cluster. The token must authorize the server's tenant namespace management,
pipeline publication and execution. This is a real Graphene connection;
`STROPPY_LOCAL_STAND` simulation is not enabled.

`make dev` uses `.env.compose` explicitly, leaving the legacy root `.env` out of
Compose configuration. Credentials are gitignored and excluded from the Docker
build context. For a different env file use `COMPOSE_ENV=/path/to/file` with
the Make targets. Do not use `docker compose config` without `--quiet` in shared
logs: the rendered configuration contains credentials.

Open <http://localhost:18347>. The current SPA is a placeholder; benchmark screens
and browser login are not implemented yet. API testing uses the development
bearer token `dev`, configured as the local platform administrator:

```sh
curl -fsS http://localhost:18347/healthz/liveness
curl -fsS http://localhost:18347/healthz/readiness
curl -fsS -H 'Authorization: Bearer dev' http://localhost:18347/api/v1/me
curl -fsS -H 'Authorization: Bearer dev' http://localhost:18347/api/v1/admin/status
curl -fsS -H 'Authorization: Bearer dev' http://localhost:18347/api/v1/catalog/databases
```

Readiness checks PostgreSQL and Graphene. It does not certify pipeline
publication, YC provisioning or a complete workload run. A fresh database has
no tenants or cloud providers; create them through the server API before runs.
The development token is for this loopback-only setup; a shared deployment
should use the server's IAM authentication configuration.

```sh
make dev-logs       # follow server logs
make dev           # rebuild and recreate after code/config changes
make dev-down      # stop the stack; retain PostgreSQL data
```

After rebuilding modified pipeline sources without a new Git revision, force
publication through `POST /api/v1/admin/pipelines:resync` and wait for `synced`
in `GET /api/v1/admin/status`. Development builds can share a revision string.

Stopping Compose does not cancel Graphene runs or delete YC stands. Manage
their lifecycle through the server API before stopping the server. Do not use
`down -v` unless deliberately discarding the local server database.

To change the published port, update both `STROPPY_LOCAL_PORT` and
`STROPPY_HTTP_PUBLIC_URL` in `.env.compose`.

## Graphene calls, mail, first-run example

- `STROPPY_INFRA_GRAPHENE_CALL_TIMEOUT` (default `10s`) bounds one
  request-response call to Graphene, retries included; event streams are
  not bounded. A hung Graphene fails user actions (tenant creation, launch)
  within this time with a reason the UI explains, instead of hanging.
- `STROPPY_INFRA_GRAPHENE_CANCEL_TIMEOUT` (default `30m`) is how long a
  cancelled run may stay `cancelling` with nothing new from Graphene. Past
  it the server ends the run as cancelled and asks Graphene to delete the
  run's resources itself; the run's reason says whether that succeeded and
  nothing more. Graphene has no call that stops a run's workflow: a workflow
  still alive there — Graphene brings a run's worker back after its own
  restart — can declare its resources again, and such a run is ended in
  Graphene, not from here. A cancel is normally answered at once; it goes
  unanswered when the run's worker cannot reach Temporal (a worker polling
  with a token Temporal rejects).
- Server mail (tenant invites) uses `STROPPY_MAIL_*`; the dev compose sends it
  to Mailpit (`http://localhost:8025`) like Kratos's mail. Empty
  `STROPPY_MAIL_HOST` disables server mail; invites still apply on sign-in.
- `STROPPY_DEMO_REPORT_URL` — a public report (`<public url>/s/<token>`) of a
  real run that the welcome screen and the first-run checklist offer as
  "what a result looks like". Publish a share of a good run, put its link
  here; empty hides the link.

## Replicas and rollouts

Several server replicas may run over one database, so a rolling update
(new pod up before the old one stops) keeps the console answering. Every
replica serves HTTP and dispatches webhooks (rows are leased); the other
background loops — run projection, the run queue, schedules, pipeline
pushes, provider recovery, the quota sweep — run on one replica only, the
holder of the Postgres session advisory lock `0x7374726f707079`
(`postgres.Leader`, `cmd/stroppy-cloud/application/workers.go`). A
replica tries for the lock every 5 s; the old replica gives it up when it
stops (its session closes), so the new one takes over within 5 s, and a
replica that loses its database connection stops leading on its next check.

## Image registries

Three registries live on the same host (51.250.43.123) and are easy to confuse:

| Host | What | Serves |
|---|---|---|
| `graphene.stroppy.io:443/v2` | Graphene's own registry (door `/v2` proxy → internal `registry:2` on S3), basic auth | pipeline images the server pushes per tenant namespace (`t-<slug>/stroppy-pack-run:…`). Not a proxy for public registries. |
| `registry.stroppy.io` | Nexus 3 hosted repository on its own connector, anonymous pull, push as `stroppy-push` | our `stroppy-io/*` images only (stroppy, patroni, pg-noop, s3r, the MPP engines, `calib` from `deployments/calib`, `node-exporter` and `distroless-static` copies, `minio` from `deployments/minio`: MinIO publishes no community images since October 2025, `make minio-image` builds the release tag from source; `impala-hms` from `deployments/impala-hms`: Impala's quickstart Hive metastore with the S3A jars it does not ship, `make impala-hms-image`). |
| `docker.stroppy.io` | Nexus 3 group, anonymous pull | the hosted repository first, then Docker Hub, GHCR and Quay proxies under one namespace. |

The server and the packages name our images on `registry.stroppy.io`,
never through the group: a name or tag the hosted repository lacks would
fall through the group to the proxies, and `quay.io/stroppy-io` is open to
anyone. Every reference is also pinned by digest (`name:tag@sha256:…`): the
platform's node exporter (`spec.NodeExporterImage`), calibration, the
pipeline base image, Patroni, pg-noop, MinIO, S3R and the MPP engines.
After pushing a new tag, read its digest
(`crane digest registry.stroppy.io/stroppy-io/<name>:<tag>`) and pin it in
the reference. A run pulls every public image as its package names it: the
group is not put in front of them, because it cannot tell `quay.io/x/y`
from `docker.io/x/y`.

The node exporter is hosted rather than pulled from Quay because YC
machines could not reach Quay's CDN (`cdn01.quay.io … i/o timeout`), and
the agent retried `stroppy.image.pull` for node-exporter forever — the
deploy phase never finished.

The server also builds each pipeline image itself, over a base image it
pulls from the cluster: `STROPPY_INFRA_PIPELINES_BASE_IMAGE`, by default
`registry.stroppy.io/stroppy-io/distroless-static:nonroot` pinned by digest — a copy of
`gcr.io/distroless/static:nonroot` in the hosted `stroppy-io` repository,
pulled anonymously. Graphene's own default reaches gcr.io directly, which a
YC cluster cannot count on (`dial tcp …:443: i/o timeout`, every pipeline
push fails and runs wait in the queue). Refresh the copy with
`crane copy gcr.io/distroless/static:nonroot registry.stroppy.io/stroppy-io/distroless-static:nonroot` and pin the new digest in
`pipelineBaseImage` (cmd/stroppy-cloud/application/config.go).

## Run telemetry

Run logs and metrics are read through the authenticated Graphene Observe API.
The server needs only `STROPPY_INFRA_GRAPHENE_ADDRESS` and its service-account
credential; it has no VictoriaLogs, VictoriaMetrics, Grafana or workload OTLP
backend configuration. Graphene 0.2.23 or newer is required for scoped queries,
log paging/facets and consistent text filtering. Graphene owns backend access,
query isolation and existing retention settings.

Pipeline executors (pipeline 0.2.12, library/docker 0.3.3) supply a local OTLP
intake. Stroppy receives that address at execution time, without a backend
address or Graphene credential. Historical explicit OTLP overrides in standalone
RunSpecs remain supported; the server does not populate them.

The Grafana session endpoints report unavailable until Graphene exposes that
capability. The server does not relay Grafana directly. Logs and metrics panels
use the server API backed by Graphene.

Log cursors are opaque and bound to the run, filters and direction. Older pages
retain their original time window. Forward polling retains Graphene's page
position so equal timestamps are not discarded between pages.

## Image and frontend development

`make docker-build` builds the same server image independently of Compose.
Version and commit metadata are supplied by Make; build time defaults to UTC
at image build. The runtime runs as `nonroot`, includes CA certificates for TLS,
and has no shell. Use host HTTP tools for probes and `make dev-logs` for logs.

For frontend hot reload, keep Compose running and run `make web-install` then
`make web-dev`. Vite proxies API requests to port 18347; the Compose default CORS
origin is `http://localhost:5173`. Changes to the embedded SPA require another
`make dev` build.

## Graphene installation access

Stroppy Cloud only connects to Graphene. Do not mount a kubeconfig or grant the
server Kubernetes permissions. Trusted Graphene managed workers use the
installation's projected `graphene-crossplane` ServiceAccount. The current cluster is managed by the Helm chart in `stroppy-io/cloud/k8s/apps/graphene`.
For installations without GitOps, the operator configures RBAC and `managed.pod_template` with
`pipelines/live/tools/install_graphene_access.py --kubeconfig <operator-config> --apply`.
The supplied RBAC covers Yandex Cloud; AWS execution is outside this live scope.
Crossplane must be able to read Secrets in `stroppy-provider-credentials`.

`stroppy-provider-config` owns the explicit configuration lifecycle of a provider
profile. Its persistent resources are not children of a benchmark run. `ready`
means cloud verification and configuration both completed. `deleting` and
`delete_failed` block launches and updates; DELETE can be retried. Active runs,
kept stands and actual Crossplane usages/resources prevent cleanup. Tenant deletion
seals admission of new runs/profiles, cleans profiles, then retires its Graphene
namespace. A partial failure remains retryable without removing credentials early.

Credential rotation creates an immutable Graphene secret version before atomically
selecting it with the profile's settings and operation ID. Pending setup operations
reattach the same Graphene run after restart or transport failure; they do not launch
a second configuration run. Old credential versions are removed on profile deletion.
