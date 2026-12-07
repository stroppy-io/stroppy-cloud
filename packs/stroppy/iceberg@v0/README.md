# stroppy/iceberg

`simple_s3` writes generated rows as Parquet, commits an Iceberg snapshot, and asks Stroppy to verify every row. `tpcds` loads and verifies 24 tables with `tpcds/s3`, then runs the power and throughput query phases on Trino 476. Both tests take a Stroppy 6.6.0 container image with the standard `stroppy` entrypoint.

The stand uses RustFS 1.0.0 and the Apache Iceberg REST fixture from Stroppy's [`test/compose.s3-engines.yml` at v6.6.0](https://github.com/stroppy-io/stroppy/blob/v6.6.0/test/compose.s3-engines.yml). Use a fresh private stand, not an external warehouse or a reused stand. The bucket is disposable and uses fixture credentials; the storage service writes to its container filesystem. The package makes no host data mounts. RustFS runs as UID 10001; the platform currently creates data-mount directories with mode `0755` and has no way to assign this UID. Do not grant broader write permissions to put this fixture on a disk.

The results page shows median, p95 and maximum latency per query, and duration and rate per phase. These timings are not a TPC-DS score. Stroppy 6.6.0 aggregates latency across streams in its public report and does not emit stream labels for those samples. The package does not infer per-stream values. Impala is not declared: the upstream Hive metastore fixture needs two binary S3A dependencies that are not in its image. Its quickstart also assumes Compose service DNS and a shared warehouse volume; neither assumption can be copied to this stand's host-network services and exclusive data mounts.

## Local package checks

From the repository root:

```sh
go build -o bin/stroppy-cloud ./cmd/stroppy-cloud/
./bin/stroppy-cloud pack test packs/stroppy/iceberg@v0
```

These checks cover the Starlark declaration, stand binding, and parsing of representative report data. They do not start Docker services or prove a real run. The TPC-DS run requires the interpreter to mount the Trino properties file as raw text and return the host path of the `out` mount in `ctx.container(...).out`; `@testing` does not exercise those contracts.
