# Picodata: one cluster, an instance on every machine it is given. Any of
# them takes a client; a proxy in front is the test's to put.
load("@stand", "host", "job", "service")
load("@test", "input", "pick")
load("stroppy/std@v1", "product")

PORT = 4327
_iproto, _http = 3301, 8081
_state, _conf = "/var/lib/picodata", "/etc/stroppy/picodata.yaml"
_socket = _state + "/admin.sock"
_password = "T0psecret"
VERSIONS = {"26.2": "26.2.1", "26.1": "26.1.3"}

fields = struct(version = input.choice("version", VERSIONS.keys(), default = "26.2", facet = "system"))
client = struct(driver = "picodata", pool = "postgres", options = {})

# What the Metrics tab of a run watches on a Picodata cluster: queries per
# second, their 95th percentile of latency, transaction conflicts per second.
metrics = [
    pick("pico_queries", expr = "sum(rate(pico_sql_query_duration_count[1m]))"),
    pick("pico_latency", expr = "histogram_quantile(0.95, sum by (le) (rate(pico_sql_query_duration_bucket[1m])))"),
    pick("pico_conflicts", expr = "sum(rate(tnt_memtx_mvcc_conflicts[1m]))"),
]

def url(host, port = PORT):
    return "postgres://admin:%s@%s:%d?sslmode=disable" % (_password, host, port)

def _arena_mb(m):
    """What the machine's memory leaves to one instance's data: less the
    system's reserve, its own arenas and a headroom, in 256 MB steps."""
    ram = int(m.hardware.ram_gb * 1024)
    reserve = ram * 8 // 100 if ram * 8 // 100 > 2048 else 2048
    arena = (ram - reserve - 512) * 100 // 115
    return arena - arena % 256 if arena > 256 else 256

def picodata(on, key = "picodata", version = "26.2", data = None, copies = 1, wal = "fsync", sql = {}, clients = 64):
    """on: a role. data: the disk of its files. copies: of every row, each
    on a machine of its own. wal: fsync, or write (a commit does not wait
    for the disk). sql: the cluster's SQL limits over the default ones."""
    if on.count % copies != 0:
        fail("picodata puts %d copies on whole replica sets: %d machines do not divide by it" % (copies, on.count))

    image = "docker.binary.picodata.io/picodata:" + VERSIONS[version]
    tier = {"replication_factor": copies, "can_vote": True, "bucket_count": 3000}
    if version == "26.2":
        tier.update(replication_mode = "async", wal_mode = wal)

    def config(m):
        return json.encode({"cluster": {"name": "stroppy", "tier": {"default": tier}}, "instance": {
            "name": m.name, "tier": "default", "instance_dir": _state, "admin_socket": _socket,
            "peer": ["%s:%d" % (p.ip, _iproto) for p in server.on(on).instances()], "failure_domain": {"host": m.name},
            "memtx": {"memory": "%dM" % _arena_mb(m), "max_tuple_size": "1M", "system_memory": "256M"},
            "iproto": {"listen": "0.0.0.0:%d" % _iproto, "advertise": "%s:%d" % (m.ip, _iproto)}, "http": {"listen": "0.0.0.0:%d" % _http},
            "pgproto": {"listen": "0.0.0.0:%d" % PORT, "advertise": "%s:%d" % (m.ip, PORT), "tls": {"enabled": False}}}})

    mounts = {_state: data + "/picodata"} if data else {}
    server = service(
        key, on = on, image = image, ports = [PORT, _iproto, _http], cmd = ["run", "--config", _conf], files = lambda m: {_conf: config(m)},
        env = {"PICODATA_ADMIN_PASSWORD": _password, "PICODATA_PG_LISTEN": "0.0.0.0:%d" % PORT}, mounts = mounts, restart = "always",
        ulimits = {"nofile": 1048576}, scrape = ":%d/metrics" % _http,
        ready = ["CMD-SHELL", "printf '%s\\n' '\\lua' 'return pico.instance_info().current_state.variant' | picodata admin " + _socket + " | grep -qx -- '- Online'"],
    )

    limits = dict({"sql_vdbe_opcode_max": 0, "sql_storage_cache_count_max": 200, "sql_storage_cache_size_max": 32 << 20, "sql_motion_row_max": 50000 * on.count,
                   "sql_runtime_concurrency_max": 50 if clients * 3 // 2 < 50 else clients * 3 // 2}, **sql)
    lua = "; ".join(["assert(pico.sql([[ALTER SYSTEM SET %s = %d]]))" % (name, limits[name]) for name in sorted(limits)]) + '; return "SET"'
    # The limits are set through the admin socket, which only a neighbour of
    # the first instance reaches.
    tune = job(
        key + "_settings", on = on.first(), image = image, entrypoint = ["/bin/sh"], mounts = mounts, after = [server],
        cmd = ["-c", "printf '%%s\\n' '\\lua' '%s' | picodata admin %s | grep -qx -- '- SET'" % (lua, _socket)],
    )
    owned = [host.dir("/%s/stroppy/picodata" % data, mode = "0750", owner = "1000:1000", on = on)] if data else []
    return product(server, PORT, protocol = "postgres", items = owned + [tune], on = on, made = [tune],
                   cluster = struct(port = _iproto, label = "raft and motions") if on.count > 1 else None)
