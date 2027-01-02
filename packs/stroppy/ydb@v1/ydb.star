# YDB: storage nodes that keep the data and database nodes that run the
# queries, each on the machines it is given (both may be one role's).
load("@stand", "job", "service")
load("@test", "input", "pick")
load("stroppy/std@v1", "metrics_relay", "product")

PORT = 2136
_storage_port, _interconnect, _monitor = 2135, 19001, 8765
_public = 8775 # the metrics of the database itself, on the storage node and after it
_conf, _state = "/opt/ydb/cfg/config.yaml", "/ydb_data"
VERSIONS = {"26.3": "26.3.1.14", "26.2": "26.2.1.14", "26.1": "26.1.1.22", "25.4": "25.4.1.15"}
# How YDB treats a disk. It lets four requests at a time to an SSD and 128 to
# an NVMe drive; a cloud volume, like the latter, is fast only with a queue.
_drive, _pool = "NVME", "nvme"
# Machines an erasure needs, nodes that keep its state storage, the groups' width.
_erasures = {"none": (1, 0, 1), "block-4-2": (8, 5, 8), "mirror-3-dc": (9, 9, 9)}

fields = struct(version = input.choice("version", VERSIONS.keys(), default = "26.2", facet = "system"))
client = struct(driver = "ydb", pool = "sql", options = {})

# What the Metrics tab of a run watches on a YDB cluster, down from the queries
# to the disks. Its counters keep their group in the label `counters`.
def _p99(selector):
    return "histogram_quantile(0.99, sum by (le) (rate(%s[1m])))" % selector

metrics = [
    pick("ydb_queries", expr = 'sum(rate({__name__=~"Requests_Query(Execute|ExecPrepared)", counters="kqp"}[1m]))'),
    pick("ydb_latency", expr = _p99('{__name__=~"Query_(Execute|ExecPrepared)LatencyMs_bucket", counters="kqp"}')),
    pick("ydb_aborts", expr = 'sum(rate(Transactions_Aborted{counters="kqp"}[1m]))'),
    pick("ydb_commit", expr = _p99('TxTotalTimesMs_bucket{counters="proxy"}')),
    pick("ydb_cores", expr = 'sum by ("graphene.agent", execpool) (rate(ElapsedMicrosec{counters="utils"}[1m])) / 1e6'),
    pick("ydb_memory", expr = '100 * sum by ("graphene.agent") (Stats_AnonRss{counters="utils"}) / sum by ("graphene.agent") (Stats_HardLimit{counters="utils"})'),
    pick("ydb_log", expr = _p99('responseTimeMs_bucket{counters="dsproxynode", handleClass="PutTabletLog"}')),
    pick("ydb_disk_write", expr = _p99('deviceWriteDurationMs_bucket{counters="pdisks"}')),
    pick("ydb_disk_bytes", expr = 'sum by ("graphene.agent") (rate(DeviceBytesWritten{counters="pdisks"}[1m]))'),
]
# Its allocator reserves address space it may not touch and asks for huge
# pages by madvise: database_host(role, **ydb_host).
kernel = struct(thp = "madvise", sysctl = {"vm.overcommit_memory": 1})

def url(host, port = PORT, database = "/Root/stroppy"):
    return "grpc://%s:%d%s" % (host, port, database)

def ydb(storage, compute, key = "ydb", version = "26.2", data = "data", erasure = "none", database = "/Root/stroppy", groups = 4, drives = 1, queries = 0):
    """storage, compute: two roles. data: the disk of both; a storage node
    keeps `drives` files of 80 GB or more on it. erasure: none, block-4-2
    (eight storage nodes) or mirror-3-dc (nine, by threes over zones).
    in one zone the threes are named by turns. groups: storage groups of the
    database. queries: analytic ones at once, for a load that is not
    transactions."""
    need, voters, width = _erasures[erasure]
    if storage.count < need or (erasure == "mirror-3-dc" and storage.count % 3 != 0):
        fail("YDB %s needs %d storage nodes%s, the role has %d" % (erasure, need, " or more by threes" if erasure == "mirror-3-dc" else "", storage.count))
    voters = voters or (3 if storage.count >= 3 else 1)
    image = "ydbplatform/local-ydb:" + VERSIONS[version]
    limits = {"memlock": -1, "nofile": 1048576}

    def centre(m, number, peers):
        """The data centre of a machine: its zone, or one of three by turns
        when mirror-3-dc stands in fewer zones."""
        zones = {p.machine.zone: True for p in peers}
        if erasure != "mirror-3-dc" or len(zones) >= 3:
            return m.zone or "zone"
        return "dc-%d" % (number % 3 + 1)

    def config(m, kind):
        shift = together if kind == "COMPUTE" else 0
        nodes = store.on(storage).instances()
        drive = "\n".join(["  - path: %s/pdisk-%d.data\n    type: %s" % (_state, n + 1, _drive) for n in range(drives)])
        hosts = "\n".join(["- host: %s\n  node_id: %d\n  host_config_id: 1\n  port: %d\n  location:\n    data_center: '%s'\n    rack: 'rack-%d'" % (
            p.ip, n + 1, _interconnect, centre(p.machine, n, nodes), n + 1) for n, p in enumerate(nodes)])
        domains = [{"vdisk_locations": [{"node_id": n + 1, "path": _state + "/pdisk-1.data", "pdisk_category": _drive}]} for n in range(len(nodes))]
        # A group takes eight of the nodes, however many there are.
        rings = [{"fail_domains": domains[:width]}]
        if erasure == "mirror-3-dc":
            named = [centre(p.machine, n, nodes) for n, p in enumerate(nodes)]
            rings = [{"fail_domains": [d for n, d in enumerate(domains) if named[n] == dc][:3]} for dc in sorted({one: True for one in named})]
        cpu, ram = int(m.hardware.cpu), int(m.hardware.ram_gb * 1024) // (1 + together)
        reserve = 3072 if ram > 32768 else (2048 if ram > 8192 else ram // 4)
        count = (cpu - (2 if cpu > 8 else 1)) if kind == "STORAGE" or cpu >= 8 else cpu
        if together: # a quarter of the cores keeps the data, the rest runs the queries
            kept = cpu // 4 if cpu // 4 > 2 else 2
            count = kept if kind == "STORAGE" else cpu - kept - (1 if cpu > 8 else 0)
        # A query may take a gigabyte on a node; analytic ones share a half of it.
        heavy = ["  query_limits:", "    phase_limits:", "      compute_node_memory_limit_bytes: %d" % (((ram - reserve) << 20) // (2 * queries))] if queries else []
        room = int(m.disk(data).gb) << 30
        return "\n".join([
            "static_erasure: " + erasure, "host_configs:", "- host_config_id: 1", "  drive:", drive, "hosts:", hosts,
            "domains_config:", "  domain:", "  - name: Root", "    storage_pool_types:", "    - kind: " + _pool, "      pool_config:", "        box_id: 1",
            "        erasure_species: " + erasure, "        kind: " + _pool, "        pdisk_filter:", "        - property:", "          - type: " + _drive,
            "        vdisk_kind: Default", "  state_storage:", "  - ssid: 1", "    ring:",
            "      node: [%s]" % ", ".join([str(n + 1) for n in range(len(nodes))]), "      nto_select: %d" % voters,
            "  security_config:", "    enforce_user_token_requirement: false", "blob_storage_config:",
            "  service_set: " + json.encode({"groups": [{"erasure_species": erasure, "rings": rings}]}),
            "channel_profile_config:", "  profile:", "  - profile_id: 0", "    channel:",
        ] + ["    - erasure_species: %s\n      pdisk_category: 1\n      storage_pool_kind: %s" % (erasure, _pool)] * 3 + [
            "actor_system_config:", "  use_auto_config: true", "  node_type: " + kind, "  cpu_count: %d" % (count if count > 1 else 1),
            "grpc_config:", "  port: %d" % PORT, "interconnect_config:", "  start_tcp: true", "monitoring_config:", "  monitoring_port: %d" % (_monitor + shift),
            "table_service_config:"] + heavy + ["  enable_query_service_spilling: true", "  spilling_service_config:", "    local_file_config:", "      enable: true",
            "      root: %s/spilling" % _state, "      max_total_size: %d" % (room // 3 if room // 3 < 20 << 30 else 20 << 30),
            "log_config:", "  default_level: 5", "  sys_log: false", "  format: full",
            "memory_controller_config:", "  hard_limit_bytes: %d" % ((ram - reserve) << 20), "  soft_limit_percent: 75",
            "  target_utilization_percent: %d" % (50 if kind == "STORAGE" else 60), "  shared_cache_min_percent: %d" % (20 if kind == "STORAGE" else 25),
            "  shared_cache_max_percent: %d" % (50 if kind == "STORAGE" else 60), "",
        ])

    def args(port, shift = 0):
        return ["server", "--yaml-config", _conf, "--grpc-port", str(port), "--ic-port", str(_interconnect + shift), "--mon-port", str(_monitor + shift)]

    def store_cmd(m):
        ids = [p.ip for p in store.on(storage).instances()]
        size = int(m.disk(data).gb - 10) * 8 // 10 // drives
        script = "".join(["[ -s {0} ] || truncate -s {1}G {0}\n".format("%s/pdisk-%d.data" % (_state, n + 1), size if size > 80 else 80) for n in range(drives)])
        return ["-ec", script + 'exec /ydbd "$@"', "--"] + args(_storage_port) + ["--node", str(ids.index(m.ip) + 1 if m.ip in ids else 1)]

    # On one machine both kinds of node live side by side: the database's take
    # the next ports and each keeps half of the memory.
    together = 1 if storage.key == compute.key else 0
    store = service(
        key + "_storage", on = storage, image = image, entrypoint = ["/bin/sh"], ports = [_storage_port, _interconnect, _monitor], cmd = store_cmd,
        files = lambda m: {_conf: config(m, "STORAGE")}, mounts = {_state: data + "/ydb-storage"}, restart = "always", ulimits = limits,
        ready = ["CMD", "bash", "-ec", "exec 3<>/dev/tcp/127.0.0.1/%d" % _storage_port], scrape = ":%d/counters/prometheus?@private=1" % _monitor,
    )
    form = job(
        key + "_init", on = storage.first(), image = image, entrypoint = ["/bin/sh"], after = [store], files = lambda m: {_conf: config(m, "STORAGE")},
        cmd = lambda m: ["-c", ("set -e\nuntil /ydbd -s {0} admin blobstorage config init --yaml-file {1}; do sleep 5; done\n" +
                                "until /ydbd -s {0} admin database {2} create {3}:{4}; do sleep 5; done\n").format(
            "grpc://%s:%d" % (m.ip, _storage_port), _conf, database, _pool, groups)],
    )
    server = service(
        key, on = compute, image = image, entrypoint = ["/bin/sh"], ports = [PORT, _interconnect + together, _monitor + together], after = [form],
        cmd = lambda m: ["-ec", 'mkdir -p %s/spilling\nexec /ydbd "$@"' % _state, "--"] + args(PORT, together) + [
            "--tenant", database] + [part for p in store.on(storage).instances()[:3] for part in ["--node-broker", "grpc://%s:%d" % (p.ip, _storage_port)]] + [
            "--data-center", centre(m, [p.machine.name for p in server.on(compute).instances()].index(m.name), server.on(compute).instances() if erasure != "mirror-3-dc" else store.on(storage).instances()), "--rack", m.name.replace("_", "-")],
        files = lambda m: {_conf: config(m, "COMPUTE")}, mounts = {_state: data + "/ydb"}, restart = "always", ulimits = limits,
        # Ready when it knows its database's endpoints.
        ready = ["CMD-SHELL", 'test -n "$(/ydb -e grpc://127.0.0.1:%d -d %s discovery list)"' % (PORT, database)], scrape = ":%d/counters/prometheus?@private=1" % (_monitor + together),
    )
    kept = product(store, _interconnect, protocol = "interconnect", cluster = struct(port = _interconnect, label = "blobs") if storage.count > 1 else None)
    asks = [struct(service = store, protocol = "grpc", port = _storage_port, label = "node broker", local = False),
            struct(service = store, protocol = "interconnect", port = _interconnect, label = "data", local = False)]
    return product(server, PORT, protocol = "grpc", items = kept.items + [form] + metrics_relay(key + "_database_metrics", compute, server, ":%d/counters/name_label=name/prometheus" % (_monitor + together), _public), talks = asks, on = compute, made = [form],
                   cluster = struct(port = _interconnect + together, label = "distributed queries") if compute.count > 1 else None)
