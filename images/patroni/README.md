# PostgreSQL with Patroni

The image adds Patroni 4.1.5 and psycopg2 2.9.13 to a server's own image:
the official PostgreSQL 15, 16, 17 and 18, and OrioleDB beta19 on PostgreSQL
16, 17 and 18 (its Ubuntu image). Each base is built separately.
The image entrypoint prepares the mounted data directory and starts Patroni as
the postgres user. It does not run the official PostgreSQL initialization
entrypoint: Patroni owns initdb, replication and promotion.

A push that changes this directory builds every image in GitHub Actions
(`.github/workflows/images.yml`) and keeps them in `ghcr.io/stroppy-io/patroni-build`.
Copy the one a package takes to our registry and pin its digest there:

```sh
crane copy ghcr.io/stroppy-io/patroni-build:pg17-4.1.5 registry.stroppy.io/stroppy-io/patroni:pg17-4.1.5
crane digest registry.stroppy.io/stroppy-io/patroni:pg17-4.1.5
```

Use existing registry credentials. The run pulls it anonymously from the hosted
repository at `registry.stroppy.io/stroppy-io/patroni:pg17-4.1.5`.
Published digests and runtime versions are recorded in
[patroni-images.json](../../pipelines/live/tests/platform/images/patroni-images.json).
Rebuilding a base major tag can select a newer PostgreSQL patch release;
the recorded digest identifies the bytes used by the verification.

The compiler mounts version-specific PostgreSQL configuration as `custom_conf`
and uses `hba_file` for the externally rendered HBA file. HAProxy checks the
Patroni `/primary` and `/replica` endpoints. These settings follow the upstream
[YAML reference](https://patroni.readthedocs.io/en/latest/yaml_configuration.html)
and [REST API](https://patroni.readthedocs.io/en/latest/rest_api.html).
