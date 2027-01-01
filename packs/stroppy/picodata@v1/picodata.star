# Picodata: one cluster, an instance on every machine it is given. Any of
# them takes a client; a proxy in front is the test's to put.
load("@stand", "host", "job", "link", "service")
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
    # The counter of errors is not there before the first one.
    pick("pico_errors", expr = "sum(rate(pico_sql_query_errors_total[1m])) or sum(rate(pico_sql_query_total[1m])) * 0"),
    pick("pico_instances", expr = "sum by (instance_name) (rate(pico_sql_query_total[1m]))"),
    pick("pico_cpu", expr = "sum by (instance_name) (rate(tnt_cpu_user_time[1m]) + rate(tnt_cpu_system_time[1m]))"),
    pick("pico_loop", expr = "max by (instance_name) (tnt_ev_loop_time)"),
    pick("pico_memory", expr = "max by (instance_name) (tnt_slab_quota_used_ratio)"),
    pick("pico_lag", expr = "max(tnt_replication_lag)"),
    pick("pico_rpc", expr = "histogram_quantile(0.99, sum by (le, proc_name) (rate(pico_rpc_request_duration_bucket[1m])))"),
]

def url(host, port = PORT):
    return "postgres://admin:%s@%s:%d?sslmode=disable" % (_password, host, port)

def instances_for(m):
    """How many instances keep a machine busy: each works on one core and
    wants 8 GB. m: env.machine(role)."""
    if m.vcpu == None or m.ram_gb == None:
        return 1
    cores, room = m.vcpu - 2, int(m.ram_gb) // 8
    many = cores if cores < room else room
    return 1 if many < 1 else many

def _arena_mb(m, instances):
    """What the machine's memory leaves to one instance's data and indexes, in
    256 MB steps: less the system's reserve and what a process takes beside its
    arena, 0.33 GB under TPC-C."""
    ram = int(m.hardware.ram_gb * 1024)
    reserve = ram // 25 if ram // 25 > 2048 else 2048
    arena = (ram - reserve - 384 * instances) // instances
    return arena - arena % 256 if arena > 256 else 256

def picodata(on, key = "picodata", version = "26.2", data = None, copies = 1, wal = "fsync", sql = {}, clients = 64, instances = 1, voters = None):
    """on: a role. data: the disk of its files. copies: of every row, each
    on a machine of its own. wal: fsync, or write (a commit does not wait
    for the disk). sql: the cluster's SQL limits over the default ones.
    instances: on every machine, see instances_for; a proxy reaches them all.
    voters: a role of small machines that keep the cluster's own state and no
    data, three or five; without it the first data instances vote. An odd
    number of copies, three or more, makes a commit wait for most of them."""
    if on.count % copies != 0:
        fail("picodata puts %d copies on whole replica sets: %d machines do not divide by it" % (copies, on.count))

    image = "docker.binary.picodata.io/picodata:" + VERSIONS[version]
    # A hundred parts for every replica set spread the rows within a few percent.
    parts = 100 * on.count * instances // copies
    tiers = {"default": {"replication_factor": copies, "can_vote": voters == None, "bucket_count": parts if parts > 3000 else 3000}}
    if version == "26.2":
        # With two copies a commit that waits for both stops when one is lost.
        tiers["default"].update(replication_mode = "sync" if copies >= 3 and copies % 2 == 1 else "async", wal_mode = wal)
    if voters != None:
        tiers["voters"] = {"replication_factor": 1, "can_vote": True} | ({"wal_mode": "fsync"} if version == "26.2" else {})

    def peers():
        """Whom a new instance asks; the first one of them founds the cluster, and it has to vote."""
        return keepers.on(voters).instances() if voters != None else servers[0].on(on).instances()

    def together(m, n):
        """The replica set of an instance: the n-th ones of as many machines as
        there are copies. Left to themselves the last to join may meet on one
        machine, which makes no set."""
        names = sorted([p.machine.name for p in servers[0].on(on).instances()])
        return "default_%d" % ((names.index(m.name) if m.name in names else 0) // copies * instances + n + 1)

    def config(m, n, tier = "default"):
        return json.encode({"cluster": {"name": "stroppy", "tier": tiers}, "instance": {
            "name": m.name if n == 0 else "%s-%d" % (m.name, n + 1), "tier": tier, "replicaset_name": together(m, n) if tier == "default" else "voters_" + m.name, "instance_dir": _state, "admin_socket": _socket,
            "peer": ["%s:%d" % (p.ip, _iproto) for p in peers()], "failure_domain": {"host": m.name},
            "memtx": {"memory": "%dM" % (_arena_mb(m, instances) if tier == "default" else 256), "max_tuple_size": "1M", "system_memory": "256M"},
            "iproto": {"listen": "0.0.0.0:%d" % (_iproto + n), "advertise": "%s:%d" % (m.ip, _iproto + n)}, "http": {"listen": "0.0.0.0:%d" % (_http + n)},
            "pgproto": {"listen": "0.0.0.0:%d" % (PORT + n), "advertise": "%s:%d" % (m.ip, PORT + n), "tls": {"enabled": False}}}})

    folder = lambda n: "picodata" if n == 0 else "picodata-%d" % (n + 1)
    mounts = lambda n: {_state: data + "/" + folder(n)} if data else {}
    named = lambda n: key if n == 0 else "%s_%d" % (key, n + 1)
    instance = lambda n, name = None, where = on, tier = "default", after = []: service(
        name or named(n), on = where, after = after, image = image, ports = [PORT + n, _iproto + n, _http + n], cmd = ["run", "--config", _conf], files = lambda m: {_conf: config(m, n, tier)},
        env = {"PICODATA_ADMIN_PASSWORD": _password, "PICODATA_PG_LISTEN": "0.0.0.0:%d" % (PORT + n)}, mounts = mounts(n), restart = "always",
        ulimits = {"nofile": 1048576}, scrape = ":%d/metrics" % (_http + n),
        ready = ["CMD-SHELL", "printf '%s\\n' '\\lua' 'return pico.instance_info().current_state.variant' | picodata admin " + _socket + " | grep -qx -- '- Online'"],
    )

    keepers = instance(0, key + "_voters", voters, "voters") if voters != None else None
    servers = [instance(n, after = [keepers] if keepers else []) for n in range(instances)]
    server = servers[0]

    limits = dict({"sql_vdbe_opcode_max": 0, "sql_storage_cache_count_max": 200, "sql_storage_cache_size_max": 32 << 20, "sql_motion_row_max": 50000 * on.count * instances,
                   "sql_runtime_concurrency_max": 50 if clients * 3 // 2 < 50 else clients * 3 // 2}, **sql)
    lua = "; ".join(["assert(pico.sql([[ALTER SYSTEM SET %s = %d]]))" % (name, limits[name]) for name in sorted(limits)]) + '; return "SET"'
    # The limits are set through the admin socket, which only a neighbour of
    # the first instance reaches.
    tune = job(
        key + "_settings", on = on.first(), image = image, entrypoint = ["/bin/sh"], mounts = mounts(0), after = servers,
        cmd = ["-c", "printf '%%s\\n' '\\lua' '%s' | picodata admin %s | grep -qx -- '- SET'" % (lua, _socket)],
    )
    owned = [host.dir("/%s/stroppy/%s" % (data, folder(n)), mode = "0750", owner = "1000:1000", on = on) for n in range(instances)] if data else []
    if keepers:
        owned += ([host.dir("/%s/stroppy/%s" % (data, folder(0)), mode = "0750", owner = "1000:1000", on = voters)] if data else []) + [
            keepers, link(server, keepers, protocol = "tcp", port = _iproto, label = "cluster state"), link(keepers, keepers, protocol = "tcp", port = _iproto, label = "raft")]
    return product(server, PORT, protocol = "postgres", items = owned + servers[1:] + [tune] + [link(one, server, protocol = "tcp", port = _iproto, label = "raft and motions") for one in servers[1:]],
                   on = on, made = [tune], beside = [struct(service = one, port = PORT + n + 1) for n, one in enumerate(servers[1:])],
                   cluster = struct(port = _iproto, label = "raft and motions") if on.count > 1 else None)
