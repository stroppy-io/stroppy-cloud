# CockroachDB: one cluster over the machines it is given. Clients may speak
# to any of them; a proxy in front is the test's to put.
load("@stand", "host", "job", "service")
load("@test", "input", "pick")
load("stroppy/std@v1", "product")

PORT = 26257
_http = 8080
_data, _settings = "/cockroach/cockroach-data", "/etc/stroppy/settings.sql"
VERSIONS = {"26.3": "v26.3.1", "26.2": "v26.2.6", "25.4": "v25.4.16", "25.2": "v25.2.32", "24.3": "v24.3.39", "24.1": "v24.1.35"}

fields = struct(version = input.choice("version", VERSIONS.keys(), default = "25.4", facet = "system"))

# How stroppy speaks to it, for the workloads that leave the way to load open:
# TPC-C and TPC-B always load with COPY, which url() makes safe.
client = struct(driver = "crdb", pool = "postgres", options = {"defaultInsertMethod": "plain_bulk"})

# What the Metrics tab of a run watches on a CockroachDB cluster: transactions
# by outcome and statements by kind per node, the 95th percentile of statement
# latency, each node's processor load. Each is a pick of the tab's explorer.
metrics = [
    # The lines are joined with the query's `or`: Starlark's `or` between two
    # literals answers the first one alone.
    pick("crdb_transactions", expr = " or ".join([
         'label_replace(rate(sql_txn_commit_count[1m]), "transactions", "commit", "", "")',
         'label_replace(rate(sql_txn_abort_count[1m]), "transactions", "abort", "", "")'])),
    pick("crdb_statements", expr = " or ".join([
         'label_replace(rate(sql_select_count[1m]), "statements", "select", "", "")',
         'label_replace(rate(sql_insert_count[1m]), "statements", "insert", "", "")',
         'label_replace(rate(sql_update_count[1m]), "statements", "update", "", "")',
         'label_replace(rate(sql_delete_count[1m]), "statements", "delete", "", "")'])),
    pick("crdb_latency", expr = "histogram_quantile(0.95, sum by (le) (rate(sql_service_latency_bucket[1m]))) / 1e9"),
    pick("crdb_cpu", expr = "100 * avg by (node_id) (sys_cpu_combined_percent_normalized)"),
    pick("crdb_restarts", expr = " or ".join([
         'label_replace(sum(rate(txn_restarts_writetooold[1m])), "reason", "write too old", "", "")',
         'label_replace(sum(rate(txn_restarts_serializable[1m])), "reason", "serializable", "", "")'])),
    pick("crdb_fsync", expr = "histogram_quantile(0.99, sum by (le, node_id) (rate(storage_wal_fsync_latency_bucket[1m]))) / 1e9"),
    pick("crdb_commit", expr = "histogram_quantile(0.99, sum by (le, node_id) (rate(raft_process_logcommit_latency_bucket[1m]))) / 1e9"),
    pick("crdb_sublevels", expr = "max by (node_id) (storage_l0_sublevels)"),
    pick("crdb_leases", expr = "sum by (node_id) (replicas_leaseholders)"),
]

# Its allocator asks for huge pages by madvise: database_host(role, thp = kernel.thp).
kernel = struct(thp = "madvise")

def url(host, port = PORT):
    """The address stroppy takes. A COPY streams a worker's whole share; as one
    transaction it outlives its heartbeats when the disks are busy and the
    server aborts it (stroppy#303). Not atomic, it commits in batches and
    repeats a batch by itself. In the address, not a role default: those do
    not apply to root."""
    return "postgresql://root@%s:%d/defaultdb?sslmode=disable&copy_from_atomic_enabled=off" % (host, port)

def cockroach(on, key = "cockroach", version = "25.4", data = None, settings = {}, cache_percent = 35, sql_memory_percent = 20, gc_seconds = 600):
    """on: a role of an odd number of machines. data: the disk of its store.
    settings: cluster settings, name -> SQL literal. gc_seconds: how long an
    overwritten row is kept; a long load wants longer."""
    if on.count % 2 == 0:
        fail("a CockroachDB cluster keeps a majority: %d machines have none, take an odd number" % on.count)

    image = "cockroachdb/cockroach:" + VERSIONS[version]
    address = lambda ip: "%s:%d" % (ip, PORT)
    alone = on.count == 1

    def spill(m):
        """GB of the disk big sorts and joins may take: beside the store's 80 %."""
        tenth = int(m.disk(data).gb) // 10 if data else 32
        return 1 if tenth < 1 else (32 if tenth > 32 else tenth)

    def cmd(m):
        joined = ",".join([address(p.ip) for p in server.on(on).instances()])
        return ["start-single-node" if alone else "start", "--insecure", "--listen-addr=" + address("0.0.0.0"), "--advertise-addr=" + address(m.ip),
                "--http-addr=0.0.0.0:%d" % _http, "--store=path=" + _data + ",size=80%", "--cache=%d%%" % cache_percent,
                "--max-sql-memory=%d%%" % sql_memory_percent, "--max-disk-temp-storage=%dGiB" % spill(m), "--max-offset=500ms", "--cluster-name=stroppy",
                "--log={sinks: {stderr: {channels: all, filter: WARNING, redact: false}}}"] + ([] if alone else ["--join=" + joined])

    server = service(
        key, on = on, image = image, ports = [PORT, _http], entrypoint = ["/cockroach/cockroach"], cmd = cmd, restart = "always",
        mounts = {_data: data + "/cockroach"} if data else {}, ulimits = {"nofile": 1048576}, scrape = ":%d/_status/vars" % _http,
        ready = ["CMD-SHELL", "curl -sf 'http://127.0.0.1:%d/health'" % _http],
    )

    def init(m):
        sql = "cockroach sql --insecure --host=" + address(m.ip)
        script = ["set -e"]
        if not alone:
            script.append("until cockroach init --insecure --cluster-name=stroppy --host=%s || %s -e 'SELECT 1'; do sleep 3; done" % (address(m.ip), sql))
            script += ["until curl -sf 'http://%s:%d/health?ready=1'; do sleep 3; done" % (p.ip, _http) for p in server.on(on).instances()]
        script += ["until %s -e 'SELECT 1'; do sleep 3; done" % sql, "%s -f %s" % (sql, _settings)]
        return ["-c", "\n".join(script)]

    own = {"diagnostics.reporting.enabled": "false", "kv.snapshot_rebalance.max_rate": "'128MiB'"}
    if version != "24.1":  # it has no such setting: without a licence it runs REPEATABLE READ as SERIALIZABLE
        own["sql.txn.repeatable_read_isolation.enabled"] = "true"
    own.update(settings)
    form = job(key + "_init", on = on.first(), after = [server], image = image, entrypoint = ["/bin/sh"], cmd = init, files = {
        _settings: "".join(["SET CLUSTER SETTING %s = %s;\n" % (name, own[name]) for name in sorted(own)]) +
                   "ALTER RANGE default CONFIGURE ZONE USING gc.ttlseconds = %d;\n" % gc_seconds})
    # Its clocks must agree: a node drifting past the offset leaves the cluster. The offset stays CockroachDB's own:
    # it takes a request at most 3 s minus the offset ahead of its clock, and with 2 s a CREATE INDEX does not fit.
    return product(server, PORT, protocol = "postgres", items = [form, host.clock_sync(on = on)], on = on, made = [form],
                   cluster = None if alone else struct(port = PORT, label = "raft and distributed sql"), healthy = struct(path = "/health?ready=1", port = _http))
