# stroppy/std: what a test is built of. Products (a database, a proxy, a
# storage, an engine) and loads (stroppy, and TPC-C, TPC-DS over it). None of
# them decides for a test: no form fields of their own accord, no machine
# counts, no other product raised silently, no score.
pack(
    name = "stroppy/std",
    version = "1.6.0",
    abi = 1,
    description = "What a test is built of: products with their metrics, logs, traces and links, and loads. The test decides everything else.",
    exports = ["product.star", "machine.star", "postgres.star", "orioledb.star", "pg_noop.star", "mpp.star", "servers.star", "cockroach.star", "picodata.star", "ydb.star", "mysql.star", "proxysql.star", "etcd.star", "haproxy.star", "s3.star", "s3r.star", "minio.star", "garage.star", "seaweedfs.star", "ceph.star", "lakekeeper.star",
               "ranger.star", "trino.star", "stroppy.star", "scripts.star", "tpcc.star", "tpch.star", "tpcds.star"],
    locales = "locales",
)
