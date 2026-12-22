# stroppy/std: what a test is built of. Products (a database, a proxy, a
# storage, an engine) and loads (stroppy, and TPC-C, TPC-DS over it). None of
# them decides for a test: no form fields of their own accord, no machine
# counts, no other product raised silently, no score.
pack(
    name = "stroppy/std",
    version = "1.0.1",
    abi = 1,
    description = "What a test is built of: products with their metrics, logs, traces and links, and loads. The test decides everything else.",
    exports = ["product.star", "machine.star", "postgres.star", "etcd.star", "haproxy.star", "s3r.star", "lakekeeper.star",
               "ranger.star", "trino.star", "stroppy.star", "tpcc.star", "tpcds.star"],
    locales = "locales",
)
