load("@stand", "disk", "host", "job", "link", "role", "service", "tls")
load("@test", "input", "rule", "pick")
load("stroppy/std@v0/haproxy.star", "tcp_config")
load("stroppy/std@v0/machines.star", "machines")
load("stroppy/std@v0/host.star", "NOFILE", host_baseline = "baseline")

_images = {
    "26.3": "cockroachdb/cockroach:v26.3.1",
    "26.2": "cockroachdb/cockroach:v26.2.6",
    "25.4": "cockroachdb/cockroach:v25.4.16",
    "25.2": "cockroachdb/cockroach:v25.2.23",
    "24.3": "cockroachdb/cockroach:v24.3.36",
    "24.1": "cockroachdb/cockroach:v24.1.33",
}
_sql_port = 26257
_http_port = 8080
_data = "/cockroach/cockroach-data"
_binary = "/cockroach/cockroach"
_settings_sql = "/etc/stroppy/settings.sql"
_init_sql = "/etc/stroppy/init.sql"
_proxy_config = "/usr/local/etc/haproxy/haproxy.cfg"
# A secure cluster's certificates: the run's TLS group, in the directory
# cockroach reads as --certs-dir (ca.crt, node.*, client.root.*).
_certs = "/certs"
_locality = "^[a-z][a-z0-9_-]*=[A-Za-z0-9_.-]+(,[a-z][a-z0-9_-]*=[A-Za-z0-9_.-]+)*$"

_inputs = [
    input.choice("version", _images.keys(), default = "25.4"),
    input.int("nodes", min = 1, max = 15, default = 3),
    input.int("haproxy", min = 0, max = 2, default = 0),
    input.string("init_sql", max_len = 65536, default = ""),
    input.choice("tuning", ["auto", "stock"], default = "auto"),
    # TLS between the nodes and for every client, and certificate
    # authentication of root; insecure runs plain and without authentication.
    input.bool("secure", default = False),
    # One --locality per node, most inclusive tier first (region=eu,zone=a).
    input.list("locality", item = input.string("tiers", pattern = _locality, max_len = 256), max_items = 15, optional = True),
] + machines.inputs(["db", "proxy"], disks = ["db"])

_rules = [rule("!('locality' in root) || root.locality == null || size(root.locality) == 0 || size(root.locality) == root.nodes",
               "locality_per_node"),
          # A cluster keeps a majority: an odd number of nodes.
          rule("root.nodes % 2 == 1", "odd_nodes")]

def _security(i):
    return ["--certs-dir=" + _certs] if i.secure else ["--insecure"]

def _node_tls(i):
    return tls("crdb", _certs) if i.secure else None

def _root_tls(i):
    return tls("crdb", _certs, user = "root") if i.secure else None

def _sql(address):
    return "%s:%d" % (address, _sql_port)

def _command(m, peers, auto, i):
    disk = int(m.disk("data").gb)
    locality = []
    if i.locality:
        locality = ["--locality=" + i.locality[[p.ip for p in peers].index(m.ip)]]
    temp = _clamp(disk * 15 // 100, 1, 32) if auto else 32
    return [
        "start-single-node" if len(peers) == 1 else "start",
        "--listen-addr=" + _sql("0.0.0.0"),
        "--advertise-addr=" + _sql(m.ip),
        # A secure node serves plain HTTP on the loopback only: the platform
        # scrapes and probes it there; peers and proxies check over SQL.
        "--http-addr=%s:%d" % ("localhost" if i.secure else "0.0.0.0", _http_port),
        "--store=path=" + _data + (",size=80%" if auto else ",size=90%"),
        "--cache=" + (("35%" if m.hardware.ram_gb >= 32 else "30%") if auto else "25%"),
        "--max-sql-memory=" + ("20%" if auto else "25%"),
        "--max-tsdb-memory=64MiB",
        "--max-offset=" + ("2s" if auto and len(peers) > 1 else "500ms"),
        "--cluster-name=stroppy",
    ] + (["--join=" + ",".join([_sql(p.ip) for p in peers])] if len(peers) > 1 else []) + locality + _security(i) + (
        ["--unencrypted-localhost-http"] if i.secure else []) + [
        "--max-disk-temp-storage=%dGiB" % temp,
        "--log={sinks: {stderr: {channels: all, filter: WARNING, redact: false}}}",
    ]

def _clamp(value, low, high):
    return low if value < low else (high if value > high else value)

def _init(m, peers, has_sql, auto, i):
    address = _sql(m.ip)
    security = " ".join(_security(i))
    sql = "cockroach sql %s --host=%s" % (security, address)
    ping = "%s -e 'SELECT 1'" % sql
    script = "set -e\n"
    if len(peers) > 1:
        script += "until cockroach init %s --cluster-name='stroppy' --host=%s || %s; do sleep 3; done\n" % (security, address, ping)
    script += "until %s; do sleep 3; done\n" % ping
    if auto:
        if len(peers) > 1:
            for peer in peers:
                if i.secure:
                    script += "until cockroach sql %s --host=%s -e 'SELECT 1'; do sleep 3; done\n" % (security, _sql(peer.ip))
                else:
                    script += "until curl -sf 'http://%s:%d/health?ready=1'; do sleep 3; done\n" % (peer.ip, _http_port)
        script += "%s -f %s\n" % (sql, _settings_sql)
    if has_sql:
        script += "%s -f %s\n" % (sql, _init_sql)
    if auto and len(peers) > 1:
        query = "SELECT sum((metrics->>'ranges.underreplicated')::DECIMAL)::INT FROM crdb_internal.kv_store_status"
        script += 'i=0; until [ "$(%s --format=csv -e "%s" | tail -n 1)" = 0 ] || [ $i -ge 100 ]; do i=$((i+1)); sleep 3; done\n' % (sql, query)
    return ["-c", script]

def _settings(i, workload):
    header = "-- managed by stroppy-cloud — cfg.cockroach.flags@%s\n" % i.version.split(".")[0]
    if i.tuning != "auto":
        return header + "\n"
    settings = [
        "SET CLUSTER SETTING diagnostics.reporting.enabled = false;",
        "SET CLUSTER SETTING kv.range_merge.queue.enabled = false;",
        "SET CLUSTER SETTING kv.snapshot_rebalance.max_rate = '128MiB';",
    ]
    if i.version != "24.1":
        settings.append("SET CLUSTER SETTING sql.txn.repeatable_read_isolation.enabled = true;")
    seconds = getattr(workload,"raw_data_gb",0) * 180
    ttl = -int(-seconds // 1) if seconds > 600 else 600
    return header + "\n".join(settings) + "\nALTER RANGE default CONFIGURE ZONE USING gc.ttlseconds = %d;\n" % ttl

def _stand(i, env, workload):
    auto = i.tuning == "auto"
    image = _images[i.version]
    replicas = i.nodes if i.nodes < 3 else 3
    # Round up after spreading the replicated copies across all nodes.
    data_gb = -(-(workload.data_gb * replicas) // i.nodes)
    db = role("db", count = i.nodes, size = machines.size(i, "db", "s"), mem = "highcpu",
              disks = [disk("data", gb = machines.disk_gb(i, "db"), need = data_gb, cls = "ssd", mount = "/data")])
    nodes = service(
        "cockroach",
        on = db,
        image = image,
        ports = [_sql_port, _http_port],
        entrypoint = [_binary],
        cmd = lambda m: _command(m, nodes.on(db).instances(), auto, i),
        tls = _node_tls(i),
        mounts = {_data: "data/cockroach"},
        ready = ["CMD-SHELL", "curl -sf 'http://127.0.0.1:%d%s'" % (_http_port, "/health?ready=1" if auto and i.nodes == 1 else "/health")],
        scrape = ":%d/_status/vars" % _http_port,
        ulimits = {"nofile": NOFILE} if auto else {}, restart = "always",
    )
    init = job(
        "cockroach_init",
        on = db.first(),
        image = image,
        entrypoint = ["/bin/sh"],
        cmd = lambda m: _init(m, nodes.on(db).instances(), bool(i.init_sql), auto, i),
        tls = _root_tls(i),
        files = {_settings_sql: _settings(i, workload), _init_sql: i.init_sql},
        after = [nodes],
    )
    out = [db, nodes, init]
    if auto:
        out += host_baseline(db)
        out.append(host.clock_sync(on = db))
    if i.nodes > 1:
        out.append(link(db, nodes))
    if i.haproxy:
        proxy = role("proxy", count = i.haproxy, size = machines.size(i, "proxy", "xs"), mem = "highcpu")
        haproxy = service(
            "haproxy",
            on = proxy,
            image = "haproxy:3.0",
            ports = [_sql_port],
            # A secure node's HTTP is on its loopback: the proxy checks the SQL port.
            files = lambda m: {_proxy_config: tcp_config(_sql_port, _sql_port, nodes.on(db).instances(), "/health?ready=1" if auto and not i.secure else None, _http_port if auto and not i.secure else None)},
            ready = ["CMD", "bash", "-ec", "haproxy -c -f %s; exec 3<>/dev/tcp/127.0.0.1/%d" % (_proxy_config, _sql_port)],
            scrape = ":8405/metrics",
            restart = "always",
            after = [init],
        )
        out += [proxy, haproxy, link(proxy, nodes)]
    return out

def _client(items, i):
    key = "haproxy" if i.haproxy else "cockroach"
    for item in items:
        if type(item) == "service" and item.key == key:
            return item
    fail("CockroachDB client service is missing: " + key)

def _url(st, i):
    host = st.proxy.first().ip if i.haproxy else st.db.first().ip
    if i.secure:
        files = "sslrootcert=%s/ca.crt&sslcert=%s/client.root.crt&sslkey=%s/client.root.key" % (_certs, _certs, _certs)
        return "postgresql://root@%s/defaultdb?sslmode=verify-full&%s" % (_sql(host), files)
    return "postgresql://root@%s/defaultdb?sslmode=disable" % _sql(host)

# What the Metrics tab of a run watches on a CockroachDB cluster: transactions
# by outcome and statements by kind per node, the 95th percentile of statement
# latency, each node's processor load. Each is a pick of the tab's explorer.
cockroach_metrics = [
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
    pick("crdb_latency", expr = "histogram_quantile(0.95, sum by (le) (rate(exec_latency_bucket[1m])))"),
    pick("crdb_cpu", name = "sys_cpu_combined_percent_normalized"),
]

# The node's tuning lives in its start flags: the first node's, one per line.
def _tuning(i, st):
    nodes = st.db
    flags = _command(nodes.first(), [nodes.first()] * nodes.count, i.tuning == "auto", i)
    return {"cockroach start": "\n".join([f for f in flags if f.startswith("--") and not f.startswith("--join=")])}

cockroach = struct(
    metrics = cockroach_metrics,
    tuning = _tuning,
    versions = _images.keys(),
    scripts = ["tpcc/tx", "tpcc/procs", "tpcb/tx", "tpcb/procs", "tpch/tx", "simple", "execute_sql", "baseline"],
    inputs = _inputs,
    stand = _stand,
    client = _client,
    url = _url,
    driver = "crdb",
    rules = _rules,
    # The stroppy container of a secure cluster: root's client certificate.
    client_tls = _root_tls,
    # The run table's name of the stand: a CEL expression over the run's inputs.
    subject = "'CockroachDB ' + inputs.version + ' · ×' + string(inputs.nodes) + (inputs.haproxy > 0 ? ' · HAProxy' : '')",
    # CockroachDB 24.1 cannot parse the procedures of crdb.sql; TPC-C there
    # takes the crdb24 dialect, as the old compiler wrote it.
    dialects = lambda i: {"tpcc/tx": "crdb24", "tpcc/procs": "crdb24"} if i.version == "24.1" or i.version.startswith("24.1.") else {},
)
