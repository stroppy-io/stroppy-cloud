# Picodata on a platform data volume. The instances of the launch's tiers
# are dealt out over the machines round-robin, as the old compiler dealt
# them: instance n runs on machine n mod machines in slot n div machines,
# with ports, a data directory and a failure domain of its own. The
# instances per machine are the launch's number, or under auto tuning the
# vCPUs of the machine the launch gives the database (`env.machine`). The directories are created as
# uid/gid 1000 on the platform's data mount; a brought machine owns no such
# mount, and the platform refuses it there.
load("@stand", "disk", "host", "link", "role", "service")
load("@test", "input", "refusal", "refuse", "rule", "seconds", "pick")
load("stroppy/std@v0/machines.star", "buffer_too_large", "machines")
load("stroppy/std@v0/host.star", "NOFILE", host_baseline = "baseline")
load("stroppy/std@v0/haproxy.star", "IDLE_TIMEOUT_S")
load("stroppy/std@v0/runs.star", "has", "names_unique")

_images = {
    "26.2": "docker.binary.picodata.io/picodata:26.2.1",
    "26.1": "docker.binary.picodata.io/picodata:26.1.3",
    "25.3": "docker.binary.picodata.io/picodata:25.3.8",
}
_data = "/var/lib/picodata"
_config = "/etc/stroppy/picodata.yaml"
_password = "T0psecret"
_socket = _data + "/admin.sock"
_proxy_config = "/usr/local/etc/haproxy/haproxy.cfg"
_host_dir = "/data/stroppy/picodata"

version    = input.choice("version", _images.keys(), default = "26.1", facet = "system")
tuning     = input.choice("tuning", ["auto", "stock"], default = "auto")
nodes      = input.int("nodes", min = 1, max = 64, default = 1, facet = "topology")
replication_factor = input.int("replication_factor", min = 1, max = 32, default = 1)
haproxy    = input.int("haproxy", min = 0, max = 2, default = 0, facet = "topology")
instances_per_machine = input.int("instances_per_machine", min = 0, max = 128, default = 1)
memtx_memory_mb = input.int("memtx_memory_mb", min = 32, max = 1048576, default = 2048)
sql_vdbe_opcode_max = input.int("sql_vdbe_opcode_max", min = 0, max = 1000000000, default = 0)
default_bucket_count = input.int("default_bucket_count", min = 1, max = 1000000, default = 3000)
# The tiers of the cluster, as the old form typed them; []: one tier
# "default" over the machines. One of them must be named default, the tier
# an instance lands in when it names none, and one must be able to vote.
tiers = input.list("tiers", item = input.object("tier", group = "tiers", fields = [
    input.string("name", pattern = "^[a-z][a-z0-9_]{0,31}$", min_len = 1, max_len = 32),
    input.int("instances", min = 1, max = 64, default = 1),
    input.int("replication_factor", min = 1, max = 9, default = 1),
    input.bool("can_vote", default = True),
    input.int("bucket_count", min = 1, max = 1000000, optional = True),
    input.choice("replication_mode", ["async", "sync"], default = "async"),
    # 26.2 only: empty is fsync under tuning auto, Picodata's own write under stock.
    input.choice("wal_mode", ["write", "fsync"], optional = True),
]), max_items = 8, default = [], group = "tiers", rules = [
    # A row the user has just added names nothing yet: it takes no part.
    rule("size(this) == 0 || this.filter(t, " + has("t", "name") + " && t.name == 'default').size() == 1",
         "tier_default_named"),
    rule(names_unique(), "tiers_unique_names"),
    rule("size(this) == 0 || !this.all(t, t != null && t.can_vote == false)", "tier_voter"),
    # A tier is whole replica sets. The modes of replication and of the
    # write-ahead log are 26.2's own: an earlier build takes its own value
    # whatever the launch says.
    rule("this.all(t, t != null && t.instances % t.replication_factor == 0)", "tier_whole_replica_sets"),
    rule("root.version == '26.2' || this.all(t, !" + has("t", "replication_mode") + " || t.replication_mode == null || " +
         "t.replication_mode == 'async')", "tier_replication_mode_since_26_2"),
    rule("root.version == '26.2' || this.all(t, !" + has("t", "wal_mode") + " || t.wal_mode == null || " +
         "t.wal_mode == 'write')", "tier_wal_mode_since_26_2"),
])
# The SQL limits of the cluster: 0 keeps the auto tuning's value, or under
# stock tuning the server's own. Picodata 25.3 has no concurrency limit.
# doc: https://docs.picodata.io/picodata/26.2/reference/db_config/
_sql_limits = [
    struct(input = input.int("sql_runtime_concurrency_max", min = 0, max = 1000000, default = 0, group = "sql"),
           setting = "sql_runtime_concurrency_max", scale = 1),
    struct(input = input.int("sql_storage_cache_count_max", min = 0, max = 1000000, default = 0, group = "sql"),
           setting = "sql_storage_cache_count_max", scale = 1),
    struct(input = input.int("sql_storage_cache_size_max_mb", min = 0, max = 1048576, default = 0, unit = "MB", group = "sql"),
           setting = "sql_storage_cache_size_max", scale = 1 << 20),
    struct(input = input.int("sql_motion_row_max", min = 0, max = 1000000000, default = 0, group = "sql"),
           setting = "sql_motion_row_max", scale = 1),
]
_rules = [rule("root.version != '25.3' || root.sql_runtime_concurrency_max == 0", "picodata_concurrency_since_26_1")]

_inputs = [
    version, tuning, nodes, replication_factor, haproxy, instances_per_machine, memtx_memory_mb,
    sql_vdbe_opcode_max, default_bucket_count, tiers,
] + [limit.input for limit in _sql_limits]

# -- The tiers of the launch, checked before anything is bound --
def _max(a, b):
    return a if a >= b else b

def _launch_tiers(i, per_machine):
    given = i.tiers
    if given == None or len(given) == 0:
        # One tier over the machines, an instance per machine slot.
        given = [{"name": "default", "instances": i.nodes * per_machine, "replication_factor": i.replication_factor}]
    out = []
    for t in given:
        name = t.get("name", "default")
        # The tier's value as the configuration carries it under its name.
        tier = {"replication_factor": t.get("replication_factor", 1), "can_vote": t.get("can_vote", True),
                "bucket_count": t.get("bucket_count", i.default_bucket_count)}
        # Picodata 26.2 takes the tier's replication and WAL modes; its
        # configuration names both, the launch's or the defaults. An earlier
        # build takes the defaults only: the form refuses there what it
        # would have to ignore.
        if i.version == "26.2":
            # Under tuning auto a commit waits for its fsync, as the other
            # engines' commits do.
            unset = {"replication_mode": "async", "wal_mode": "fsync" if i.tuning == "auto" else "write"}
            for key, default in unset.items():
                tier[key] = t[key] if t.get(key) != None else default
        out.append({"name": name, "instances": t.get("instances", 1), "tier": tier})
    return out

def _per_machine(i, env):
    if i.instances_per_machine > 0:
        return i.instances_per_machine
    vcpu = env.machine("db").vcpu
    if i.tuning == "auto" and vcpu != None:
        return _max(1, vcpu)
    return 1

# _ram_mb is the RAM of the machine the launch gives the database, in MB;
# None when it is unknown.
def _ram_mb(env):
    ram = env.machine("db").ram_gb
    return int(ram * 1024) if ram != None else None

def _memtx_mb(i, m, per_machine):
    return _arena_mb(i, int(m.hardware.ram_gb * 1024), per_machine)

# _arena_mb is the memory engine of one instance on a machine of ram_mb:
# under auto tuning the machine's RAM less the OS reserve, split over the
# instances of the machine, less the engine's own 256 MB system arena and
# 256 MB for vinyl, less a 15 % headroom, in 256 MB steps; under stock or
# with a size given, the size the form shows.
def _arena_mb(i, ram_mb, per_machine):
    if i.memtx_memory_mb > 0 and i.tuning != "auto":
        return i.memtx_memory_mb
    reserve = ram_mb * 8 // 100 if ram_mb * 8 // 100 > 2048 else 2048
    per_instance = (ram_mb - reserve) // _max(1, per_machine)
    arena = int(float(per_instance - 256 - 256) / 1.15)
    arena -= arena % 256
    return arena if arena > 32 else 32

def _instance_config(m, i, inst, db, per_machine):
    slot = inst["slot"]
    peer = m.ip + ":%d" % (3301 + slot)
    pg = m.ip + ":%d" % (4327 + slot)
    # The old names: the machine's own when it hosts one instance, numbered per slot otherwise.
    name = m.name if per_machine == 1 else "%s-%d" % (m.name, slot + 1)
    instance = {
        "name": name,
        "tier": inst["tier"]["name"],
        "instance_dir": _data,
        "admin_socket": _socket,
        # One peer per machine: the instance of its first slot.
        "peer": [node.ip + ":3301" for node in db.instances()],
        # memtx as the old configuration carries it: the arena, and on 26
        # the schema's tuple and system arena defaults.
        "memtx": _memtx(i, m, per_machine),
    }
    if per_machine > 1:
        # Picodata spreads a replicaset over distinct failure domains.
        instance["failure_domain"] = {"host": m.name}
    if i.version == "25.3":
        instance.update(iproto_listen = "0.0.0.0:%d" % (3301 + slot), iproto_advertise = peer,
                        http_listen = "0.0.0.0:%d" % (8081 + slot),
                        pg = {"listen": "0.0.0.0:%d" % (4327 + slot), "advertise": pg, "ssl": False})
    else:
        instance.update(iproto = {"listen": "0.0.0.0:%d" % (3301 + slot), "advertise": peer},
                        http = {"listen": "0.0.0.0:%d" % (8081 + slot)},
                        pgproto = {"listen": "0.0.0.0:%d" % (4327 + slot), "advertise": pg, "tls": {"enabled": False}})
    cfg = {"cluster": {"name": "stroppy", "tier": {t["name"]: t["tier"] for t in inst["tiers"]}}, "instance": instance}
    return {_config: json.encode(cfg)}

# instance_files binds the instance to its configuration function: a lambda
# over the loop's variable would read the last instance for every service.
def instance_files(i, inst, db, per_machine):
    return lambda m: _instance_config(m, i, inst, db, per_machine)

def _memtx(i, m, per_machine):
    arena = {"memory": "%dM" % _memtx_mb(i, m, per_machine)}
    if i.version != "25.3":
        arena.update(max_tuple_size = "1M", system_memory = "256M")
    return arena

# -- The SQL settings the init sidecar applies: the launch's opcode limit, and
# under auto tuning the limits the old form derived — concurrency from the
# load over the endpoints, the plan caches, and the motion rows per shard.
def _statements(i, instances, motion, vus):
    stmts = ["sql_vdbe_opcode_max = %d" % i.sql_vdbe_opcode_max]
    endpoints = instances if i.haproxy > 0 else 1
    auto = {
        "sql_runtime_concurrency_max": _max(50, int(0.5 + 1.5 * vus / _max(1, endpoints))),
        "sql_storage_cache_count_max": 200,
        "sql_storage_cache_size_max": 32,
        "sql_motion_row_max": motion,
    }
    for limit in _sql_limits:
        value = getattr(i, limit.input.key)
        if value == 0 and i.tuning == "auto" and (limit.setting != "sql_runtime_concurrency_max" or i.version != "25.3"):
            value = auto[limit.setting]
        if value > 0:
            stmts.append("%s = %d" % (limit.setting, value * limit.scale))
    return stmts

# sql_motion_row_max under auto tuning: the per-instance rule of the OLTP
# workloads; TPC-H takes the rows of its largest relation at its scale
# factor (measured on 26.2.1: docs/tuning/picodata.md) and is refused, before
# anything is bound, when a machine's memory cannot hold them for the
# concurrent queries.
_TPCH_LINEITEM_ROWS = 6001215
_MOTION_HEADROOM = 1.1
_ROUTER_ROW_BYTES = 4200
_STORAGE_ROW_BYTES = 800
_DATA_BYTES_PER_SF = 2 << 30
_INSTANCE_BASE_MB = 62

def _motion_fit(memory, per_machine, machines, scale, vus):
    """TPC-H's rows on the move at a scale factor, and what a machine's
    memory (MB) holds for them under the concurrent queries."""
    need = int(0.5 + _MOTION_HEADROOM * _TPCH_LINEITEM_ROWS * scale)
    fixed = (memory - _max(2048, memory * 8 // 100) - per_machine * _INSTANCE_BASE_MB) * (1 << 20)
    data = scale * _DATA_BYTES_PER_SF / _max(1, machines)
    budget = (fixed - data) / _max(1, vus) / (_ROUTER_ROW_BYTES + per_machine * _STORAGE_ROW_BYTES)
    return need, budget

def _motion_rows(i, env, per_machine, machines, instances, workload):
    oltp = 50000 * _max(1, instances)
    memory = _ram_mb(env)
    if getattr(workload, "script", None) != "tpch/tx" or memory == None:
        return oltp
    return _motion_fit(memory, per_machine, machines, workload.raw_data_gb if workload.raw_data_gb > 0 else 1, workload.vus)[0]

def _init(i, instances, motion, vus):
    lua = "; ".join(['assert(pico.sql([[ALTER SYSTEM SET %s]]))' % s for s in _statements(i, instances, motion, vus)]) + '; return "STROPPY_SQL_CONFIGURED"'
    return ("set -e\nprintf '%%s\\n' '\\lua' '%s' | picodata admin %s | grep -qx -- '- STROPPY_SQL_CONFIGURED'\n" % (lua, _socket) +
            "touch /tmp/stroppy-init-done\nwhile true; do sleep 3600; done\n")

_ready = ["CMD-SHELL", "printf '%s\\n' '\\lua' 'return pico.instance_info().current_state.variant' | picodata admin " + _socket + " | grep -qx -- '- Online'"]

# The workload's data does not fit the memory engine of tier default.
memtx_too_small = refusal("memtx_too_small", params = ["need_gb", "have_gb"])
# A tier's replica sets need as many machines as its replication factor.
tier_needs_machines = refusal("tier_needs_machines", params = ["replication_factor", "per_machine", "machines"])
# TPC-H's largest relation on the move does not fit the machine's memory.
motion_rows_too_many = refusal("motion_rows_too_many", params = ["need", "have"])
# What Picodata 25.3 cannot run with stroppy 6.7.1, and 26.1 can (checked
# on 25.3.8 and 26.1.3): TPC-H and TPC-DS load a date where the column is a
# timestamptz ("'1996-01-02' is not a valid timestamptz"), banking reads its
# total as Int8 and 25.3 answers a decimal.
_needs_26 = ["tpch/tx", "tpcds", "banking"]
script_needs_26 = refusal("script_needs_26")

# _layout is how the launch's tiers fall on the machines: the machines of
# the database and the instances each of them takes, by the machine the
# launch gives it.
def _layout(i, env):
    per_machine = _per_machine(i, env)
    launch = _launch_tiers(i, per_machine)
    total = 0
    for t in launch:
        total += t["instances"]
    return struct(per_machine = per_machine, tiers = launch, total = total,
                  machines = (total + per_machine - 1) // per_machine)

# The workload lives in the arenas of tier default, each a share of its
# machine's memory: refuse the launch when they cannot hold its data with
# the tuple overhead. A tier's replica sets need their machines, and under
# tuning auto TPC-H's rows on the move need what a machine's memory holds.
# facts carries the workload's script, its data and its sessions.
def _can_start(i, st, facts):
    if i.version == "25.3" and facts.script in _needs_26:
        refuse(script_needs_26)
    lay = _layout(i, st.env)
    # A fixed arena is every instance's: the machine holds them all.
    if i.tuning != "auto" and i.memtx_memory_mb > 0:
        machines.check_buffer(st, ["db"], i.memtx_memory_mb * lay.per_machine)
    for t in lay.tiers:
        if t["tier"]["replication_factor"] > lay.machines:
            refuse(tier_needs_machines, replication_factor = t["tier"]["replication_factor"],
                   per_machine = lay.per_machine, machines = lay.machines)

    memory = _ram_mb(st.env)
    if facts.raw_data_gb > 0 and memory != None:
        default = lay.tiers[[t["name"] for t in lay.tiers].index("default")]
        arena = _arena_mb(i, memory, lay.per_machine)
        need_gb = facts.raw_data_gb * 1.2
        have_gb = arena * default["instances"] / _max(1, default["tier"]["replication_factor"]) / 1024
        if need_gb > have_gb:
            refuse(memtx_too_small, need_gb = int(need_gb), have_gb = int(have_gb))

    if facts.script == "tpch/tx" and i.sql_motion_row_max == 0 and i.tuning == "auto" and memory != None:
        scale = facts.raw_data_gb if facts.raw_data_gb > 0 else 1
        need, budget = _motion_fit(memory, lay.per_machine, lay.machines, scale, facts.vus)
        if need > budget:
            refuse(motion_rows_too_many, need = need, have = int(_max(0, budget)))

def _stand(i, env, workload):
    lay = _layout(i, env)
    per_machine, launch, total, machines_n = lay.per_machine, lay.tiers, lay.total, lay.machines
    motion = _motion_rows(i, env, per_machine, machines_n, total, workload) if i.sql_motion_row_max == 0 and i.tuning == "auto" else 0

    db = role("db", count = machines_n,
              disks = [disk("data", need = workload.data_gb, cls = "ssd", mount = "/data")])
    image = _images[i.version]
    # The instances, dealt out over the machines as the old compiler did:
    # instance n on machine n mod machines, in slot n div machines.
    instances = []
    for t in launch:
        for _ in range(t["instances"]):
            n = len(instances)
            instances.append({"n": n, "machine": n % machines_n, "slot": n // machines_n, "tier": t, "tiers": launch})
    servers = []
    for inst in instances:
        slot = inst["slot"]
        key = "picodata" if inst["n"] == 0 else "picodata_%d" % (inst["n"] + 1)
        pico = service(key, on = db.at(inst["machine"]), image = image, ports = [3301 + slot, 4327 + slot, 8081 + slot],
                       cmd = ["run", "--config", _config], files = instance_files(i, inst, db, per_machine),
                       env = {"PICODATA_ADMIN_PASSWORD": _password, "PICODATA_PG_LISTEN": "0.0.0.0:%d" % (4327 + slot)},
                       mounts = {_data: "data/picodata" if per_machine == 1 else "data/picodata/%d" % (slot + 1)},
                       scrape = ":%d/metrics" % (8081 + slot), ready = _ready, restart = "always",
                       ulimits = {"nofile": NOFILE} if i.tuning == "auto" else {})
        servers.append(pico)
    init = service("picodata_init", on = db.first(), image = image, entrypoint = ["/bin/sh"], cmd = ["-c", _init(i, total, motion, workload.vus)],
                   mounts = {_data: "data/picodata" if per_machine == 1 else "data/picodata/1"},
                   after = servers, ready = ["CMD-SHELL", "test -f /tmp/stroppy-init-done"],
                   ready_interval = seconds(10), ready_attempts = 100)
    items = [db]
    for slot in range(per_machine):
        items.append(host.dir(_host_dir if per_machine == 1 else "%s/%d" % (_host_dir, slot + 1), mode = "0750", owner = "1000:1000", on = db))
    items += servers + [init]
    if i.tuning == "auto":
        items += host_baseline(db)
    if machines_n > 1:
        for pico in servers:
            items.append(link(db, pico))
    if i.haproxy:
        proxy = role("proxy", count = i.haproxy)
        haproxy = service("haproxy", on = proxy, image = "haproxy:3.0", ports = [5000],
                         files = lambda m: {_proxy_config: _haproxy(m, i, db, per_machine, total, IDLE_TIMEOUT_S)},
                         ready = ["CMD", "bash", "-ec", "haproxy -c -f " + _proxy_config + "; exec 3<>/dev/tcp/127.0.0.1/5000"],
                         restart = "always", scrape = ":8405/metrics", after = servers)
        items += [proxy, haproxy, link(proxy, servers[0])]
    return items

# HAProxy over instances that listen on different ports: the standard
# listener layout of the shared helper, one server line per instance, read
# from the role's machines (a service declaration has no instances until
# the engine binds it). The deal is machine-major: instance k + slot x
# machines exists while it is below the total.
def _haproxy(m, i, db, per_machine, total, timeout):
    machines = db.instances()
    lines = []
    for n in range(total):
        node = machines[n % len(machines)]
        slot = n // len(machines)
        name = node.machine.name if per_machine == 1 else "%s-%d" % (node.machine.name, slot + 1)
        lines.append("    server %s %s:%d check port %d weight 100" % (name, node.ip, 4327 + slot, 4327 + slot))
    return """global
    maxconn 20000
    log /dev/log local0 info
    stats socket /tmp/haproxy.sock mode 660 level admin
defaults
    mode tcp
    retries 2
    timeout connect 4s
    timeout client %ds
    timeout server %ds
    timeout check 5s
    log global
    option tcplog

listen sql
    bind *:5000
    mode tcp
    balance leastconn
    option tcp-check
    default-server inter 3s fall 3 rise 2 on-marked-down shutdown-sessions
""" % (timeout, timeout) + "\n".join(lines) + """

listen stats
    bind *:8404
    mode http
    stats enable
    stats uri /stats
    stats refresh 5s

listen stroppy_metrics
    bind 127.0.0.1:8405
    mode http
    http-request use-service prometheus-exporter if { path /metrics }
"""

def _url(st, i):
    endpoint = st.haproxy.first().ip + ":5000" if i.haproxy else st.picodata.first().ip + ":4327"
    return "postgres://admin:%s@%s?sslmode=disable" % (_password, endpoint)

# What the Metrics tab of a run watches on a Picodata cluster: queries per
# second, their 95th percentile of latency, transaction conflicts per second.
picodata_metrics = [
    pick("pico_queries", expr = "sum(rate(pico_sql_query_duration_count[1m]))"),
    pick("pico_latency", expr = "histogram_quantile(0.95, sum by (le) (rate(pico_sql_query_duration_bucket[1m])))"),
    pick("pico_conflicts", expr = "sum(rate(tnt_memtx_mvcc_conflicts[1m]))"),
]

picodata = struct(metrics = picodata_metrics, refusals = [memtx_too_small, tier_needs_machines, motion_rows_too_many, script_needs_26, buffer_too_large],
    # Scripts stroppy cannot run on Picodata yet, by the issue that tracks them.
    broken = {"baseline": 309},
    can_start = _can_start, inputs = _inputs, scripts = ["tpcc/tx", "tpcb/tx", "tpch/tx", "tpcds", "simple", "execute_sql", "baseline", "banking"],
                  driver = "picodata", stand = _stand, url = _url, rules = _rules,
                  # The run table's name of the stand: a CEL expression over the run's inputs.
                  system = "Picodata",
                  subject = "'Picodata ' + inputs.version + ' · ×' + string(inputs.nodes) + (inputs.haproxy > 0 ? ' · HAProxy' : '')",
                  client = lambda items, i: [item for item in items if getattr(item, "key", "") == ("haproxy" if i.haproxy else "picodata")][0])
