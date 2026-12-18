load("@stand", "disk", "host", "job", "link", "role", "service", "tls")
load("@test", "input", "refusal", "refuse", "rule", "pick")
load("stroppy/std@v0/haproxy.star", "tcp_config")
load("stroppy/std@v0/machines.star", "machines")
load("stroppy/std@v0/host.star", "NOFILE", host_baseline = "baseline")

_images = {
    "26.3": "ydbplatform/local-ydb:26.3.1.14",
    "26.2": "ydbplatform/local-ydb:26.2.1.14",
    "26.1": "ydbplatform/local-ydb:26.1.1.22",
    "25.4": "ydbplatform/local-ydb:25.4.1.15",
}
_media = {"SSD": ("ssd", "SSD", 1), "NVME": ("nvme", "NVME", 2), "HDD": ("rot", "ROT", 0)}
_conf = "/opt/ydb/cfg/config.yaml"
_data = "/ydb_data"
_storage_port = 2135
_compute_port = 2136
_interconnect = 19001
_monitor = 8765
_secure_port = 2137
_certs = "/certs"
_proxy_config = "/usr/local/etc/haproxy/haproxy.cfg"

_inputs = [
    input.choice("version", _images.keys(), default = "26.2"),
    input.choice("tuning", ["auto", "stock"], default = "auto"),
    input.choice("fault_tolerance", ["none", "block-4-2", "mirror-3-dc"], default = "none"),
    input.int("storage_nodes", min = 1, max = 64, default = 1),
    input.int("database_nodes", min = 1, max = 64, default = 1),
    input.int("pdisks_per_node", min = 1, max = 8, default = 1),
    input.choice("disk_type", _media.keys(), default = "SSD"),
    input.int("storage_groups", min = 0, max = 1024, default = 0),
    input.bool("auto_size_pdisks", default = True),
    input.string("database_path", max_len = 255, pattern = "^/Root/[A-Za-z0-9_][A-Za-z0-9_-]*(/[A-Za-z0-9_][A-Za-z0-9_-]*)*$", default = "/Root/stroppy"),
    # Clients over grpcs with the run's own CA; the plain port stays for the
    # stand's own checks.
    input.bool("grpcs", default = False),
    # HAProxy in front of the database nodes: every node announces a proxy in
    # discovery, so the SDK's traffic goes through it.
    input.int("haproxy", min = 0, max = 2, default = 0),
] + machines.inputs(["db", "db_compute", "proxy"], disks = ["db"])


def _min(a, b):
    return a if a <= b else b

def _max(a, b):
    return a if a >= b else b

def _auto_config(m, workload, node_type):
    cpu = m.hardware.cpu
    ram = int(m.hardware.ram_gb * 1024)
    limit = (ram - (3072 if ram > 32768 else 2048)) * 1048576
    if node_type == "STORAGE":
        count = _max(2, cpu - (2 if cpu > 8 else 1))
        return count, limit, 50, 20, 50, "", ""
    count = cpu - 1 if cpu >= 8 else _max(1, cpu)
    broker = "resource_broker_config:\n  queues:\n  - name: queue_build_index\n    limit:\n      cpu: %d\n" % _max(1, cpu // 4)
    query = "  query_limits:\n    phase_limits:\n      compute_node_memory_limit_bytes: %d\n" % (limit // 4) if workload.analytics and limit >= 1073741824 else ""
    return count, limit, 60, 25, 60, broker, query

# How many storage nodes keep the state storage: an erasure its quorum,
# and without one three nodes from the third on, one before.
def state_replicas(erasure, nodes):
    if erasure == "mirror-3-dc":
        return 9
    if erasure == "block-4-2":
        return 5
    return 3 if nodes >= 3 else 1

def _config(i, env, storage, m, workload, node_type):
    kind, category, category_number = _media[i.disk_type]
    erasure = i.fault_tolerance
    drives = "\n".join(["  - path: %s/pdisk-%d.data\n    type: %s" % (_data, n + 1, category) for n in range(i.pdisks_per_node)])
    hosts = "\n".join([
        "- host: %s\n  node_id: %d\n  host_config_id: 1\n  port: %d\n  location:\n    data_center: '%s'\n    rack: 'rack-%d'" % (node.ip, n + 1, _interconnect, node.machine.zone or env.region, n + 1)
        for n, node in enumerate(storage)
    ])
    domains = [{"vdisk_locations": [{"node_id": n + 1, "path": _data + "/pdisk-1.data", "pdisk_category": category}]} for n in range(len(storage))]
    rings = [{"fail_domains": domains[dc::3]} for dc in range(3)] if erasure == "mirror-3-dc" else [{"fail_domains": domains}]
    group = json.encode({"groups": [{"erasure_species": erasure, "rings": rings}]})
    choose = state_replicas(erasure, len(storage))
    cpu, hard, target, cache_min, cache_max, broker, query = _auto_config(m, workload, node_type) if i.tuning == "auto" else (4, 0, 50, 20, 50, "", "")
    memory = "  hard_limit_bytes: %d\n" % hard if hard >= 1073741824 else ""
    channels = "\n".join(["    - erasure_species: %s\n      pdisk_category: %d\n      storage_pool_kind: %s" % (erasure, category_number, kind) for _ in range(3)])
    return """static_erasure: %s
host_configs:
- host_config_id: 1
  drive:
%s
hosts:
%s
domains_config:
  domain:
  - name: Root
    storage_pool_types:
    - kind: %s
      pool_config:
        box_id: 1
        erasure_species: %s
        kind: %s
        pdisk_filter:
        - property:
          - type: %s
        vdisk_kind: Default
  state_storage:
  - ssid: 1
    ring:
      node: [%s]
      nto_select: %d
  security_config:
    enforce_user_token_requirement: false
blob_storage_config:
  service_set: %s
channel_profile_config:
  profile:
  - profile_id: 0
    channel:
%s
actor_system_config:
  use_auto_config: true
  node_type: %s
  cpu_count: %d
grpc_config:
  port: %d
%sinterconnect_config:
  start_tcp: true
monitoring_config:
  monitoring_port: %d
table_service_config:
  enable_query_service_spilling: true
  spilling_service_config:
    local_file_config:
      enable: true
      root: %s/spilling
      max_total_size: 21474836480
%slog_config:
  default_level: 5
  sys_log: false
  format: full
memory_controller_config:
%s  soft_limit_percent: 75
  target_utilization_percent: %d
  shared_cache_min_percent: %d
  shared_cache_max_percent: %d
%s""" % (
        erasure, drives, hosts, kind, erasure, kind, category,
        ", ".join([str(n + 1) for n in range(len(storage))]),
        choose, group, channels, node_type, cpu, _compute_port, _grpc_tls(i, node_type), _monitor, _data, query, memory, target, cache_min, cache_max, broker,
    )


def _grpc(address, port):
    return "grpc://%s:%d" % (address, port)

# The database nodes' certificates of a grpcs stand.
def _grpc_tls(i, node_type):
    if not i.grpcs or node_type != "COMPUTE":
        return ""
    return "  ca: %s/ca.crt\n  cert: %s/node.crt\n  key: %s/node.key\n" % (_certs, _certs, _certs)

def _client_port(i):
    return _secure_port if i.grpcs else _compute_port

# A database node is ready when it knows its database's endpoints. With
# proxies every node announces one of them, and those start only once the
# nodes are ready: a query through them would wait for its own start.
def _ready(database):
    return ["CMD-SHELL", 'test -n "$(/ydb -e %s -d %s discovery list)"' % (_grpc("127.0.0.1", _compute_port), database)]

# What a database node announces in discovery: a proxy when the stand has
# them (nodes spread over the proxies), else its own address, which its
# certificate names.
def _public(i, m, nodes, proxies):
    args = ["--grpcs-port", str(_secure_port), "--grpcs-public-port", str(_secure_port)] if i.grpcs else []
    if proxies:
        index = [n.ip for n in nodes].index(m.ip)
        args += ["--grpc-public-host", proxies[index % len(proxies)].ip]
    elif i.grpcs:
        args += ["--grpc-public-host", m.ip]
    return args


def _server_args(port):
    return ["server", "--yaml-config", _conf, "--grpc-port", str(port), "--ic-port", str(_interconnect), "--mon-port", str(_monitor)]


def _storage_cmd(m, i, storage):
    node = [n + 1 for n, member in enumerate(storage) if member.ip == m.ip][0]
    measured = int(0.8 * (m.disk("data").gb - 10) / i.pdisks_per_node)
    size = measured if i.auto_size_pdisks and measured > 80 else 80
    script = ""
    for number in range(1, i.pdisks_per_node + 1):
        path = "%s/pdisk-%d.data" % (_data, number)
        script += '[ -s %s ] || truncate -s %dG %s\n' % (path, size, path)
    return ["-ec", script + 'exec /ydbd "$@"', "--"] + _server_args(_storage_port) + ["--node", str(node)]


def _groups(i, compute):
    if i.storage_groups or i.tuning != "auto":
        return i.storage_groups or 1
    erasure = i.fault_tolerance
    width = {"mirror-3-dc": 9, "block-4-2": 8, "none": 1}[erasure]
    want = 4
    if erasure == "mirror-3-dc":
        want = _max(6, _min(24, 2 * i.database_nodes * compute.instances()[0].machine.hardware.cpu // 4))
    return _max(1, _min(want, (i.storage_nodes * i.pdisks_per_node * 8 - i.storage_nodes) // width))

def _init_cmd(i, seed, compute):
    endpoint = _grpc(seed, _storage_port)
    kind, _, _ = _media[i.disk_type]
    return ["-c", ("set -e\nuntil /ydbd -s %s admin blobstorage config init --yaml-file %s; do sleep 5; done\n" +
                   "until /ydbd -s %s admin database %s create %s:%d; do sleep 5; done\n") % (
        endpoint, _conf, endpoint, i.database_path, kind, _groups(i, compute),
    )]


# The storage shapes the stand has no configuration for, said by the form:
# mirror-3-dc spreads over three data centers and block-4-2 erasure-codes
# over eight; without erasure any number of nodes is a stand.
_rules = [
    rule("root.fault_tolerance != 'mirror-3-dc' || (root.storage_nodes >= 9 && root.storage_nodes % 3 == 0)", "mirror_needs_nine"),
    rule("root.fault_tolerance != 'block-4-2' || root.storage_nodes >= 8", "block_needs_eight"),
]

# mirror-3-dc spreads the storage over three physical zones of one region:
# only Yandex Cloud has them.
mirror_needs_yandex = refusal("mirror_needs_yandex")

def _can_start(i, st, facts):
    if i.fault_tolerance == "mirror-3-dc" and st.env.provider != "yandex":
        refuse(mirror_needs_yandex)

def _stand(i, env, workload):
    mirrored = i.fault_tolerance == "mirror-3-dc"
    # Every file needs at least 80 GiB plus filesystem headroom on its disk.
    share = 3 if mirrored else (1.5 if i.fault_tolerance == "block-4-2" else 1)
    recommended = -(-(workload.data_gb * share) // i.storage_nodes)
    floor = 80 * i.pdisks_per_node + 20
    storage_gb = recommended if recommended > floor else floor
    db = role("db", count = i.storage_nodes, size = machines.size(i, "db", "s"), mem = "highcpu", zone_spread = 3 if mirrored else 1,
              disks = [disk("data", gb = machines.disk_gb(i, "db"), need = storage_gb, cls = "ssd", mount = "/data")])
    compute = role("db_compute", count = i.database_nodes, size = machines.size(i, "db_compute", "s"), mem = "highcpu", zone_spread = 3 if mirrored else 1, disks = [disk("data", gb = 20, cls = "ssd", mount = "/data")])
    image = _images[i.version]
    limits = {"memlock": -1, "nofile": NOFILE} if i.tuning == "auto" else {}
    proxy = role("proxy", count = i.haproxy, size = machines.size(i, "proxy", "xs"), mem = "highcpu") if i.haproxy else None
    storage = service(
        "storage", on = db, image = image, entrypoint = ["/bin/sh"],
        ports = [_storage_port, _interconnect, _monitor], mounts = {_data: "data/ydb"},
        cmd = lambda m: _storage_cmd(m, i, storage.on(db.all()).instances()),
        files = lambda m: {_conf: _config(i, env, storage.on(db.all()).instances(), m, workload, "STORAGE")},
        ready = ["CMD", "bash", "-ec", "exec 3<>/dev/tcp/127.0.0.1/%d" % _storage_port],
        restart = "always", ulimits = limits, scrape = ":%d/counters/prometheus" % _monitor,
    )
    init = job(
        "ydb_init", on = db.first(), image = image, entrypoint = ["/bin/sh"], after = [storage],
        cmd = lambda m: _init_cmd(i, m.ip, compute),
        files = lambda m: {_conf: _config(i, env, storage.on(db.all()).instances(), m, workload, "STORAGE")},
    )
    server = service(
        "ydb", on = compute, image = image, entrypoint = ["/bin/sh"], after = [init],
        ports = [_compute_port, _interconnect, _monitor] + ([_secure_port] if i.grpcs else []), mounts = {_data: "data/ydb"},
        cmd = lambda m: ["-ec", 'mkdir -p /ydb_data/spilling\nexec /ydbd "$@"', "--"] + _server_args(_compute_port) + [
            "--tenant", i.database_path, "--node-broker", _grpc(storage.on(db.first()).ip, _storage_port),
            "--data-center", m.zone or env.region, "--rack", m.name.replace("_", "-"),
        ] + _public(i, m, compute.instances(), proxy.instances() if proxy else []),
        tls = tls("ydb", _certs) if i.grpcs else None,
        files = lambda m: {_conf: _config(i, env, storage.on(db.all()).instances(), m, workload, "COMPUTE")},
        ready = _ready(i.database_path),
        restart = "always", ulimits = limits, scrape = ":%d/counters/prometheus" % _monitor,
    )
    items = [db, compute, storage, init, server, link(server, storage), link(storage, storage)]
    if proxy:
        port = _client_port(i)
        haproxy = service(
            "haproxy", on = proxy, image = "haproxy:3.0", ports = [port], after = [server],
            files = lambda m: {_proxy_config: tcp_config(port, port, server.on(compute).instances())},
            ready = ["CMD", "bash", "-ec", "haproxy -c -f %s; exec 3<>/dev/tcp/127.0.0.1/%d" % (_proxy_config, port)],
            scrape = ":8405/metrics", restart = "always",
        )
        items += [proxy, haproxy, link(proxy, server)]
    if i.tuning == "auto":
        for target in [db, compute]:
            # YDB's allocator reserves address space it may not touch
            # (overcommit) and asks for huge pages by madvise.
            items += host_baseline(target, thp = "madvise", sysctl = {"vm.overcommit_memory": 1})
    return items


def _client(items, i):
    key = "haproxy" if i.haproxy else "ydb"
    return [item for item in items if type(item) == "service" and item.key == key][0]


def _url(st, i):
    host = st.proxy.first().ip if i.haproxy else st.db_compute.first().ip
    return "%s://%s:%d%s" % ("grpcs" if i.grpcs else "grpc", host, _client_port(i), i.database_path)


# What the Metrics tab of a run watches on a YDB node: its load as the node
# itself reports it to the workload manager.
ydb_metrics = [
    pick("ydb_load", name = "AverageLoadPercentage"),
]

ydb = struct(
    metrics = ydb_metrics,
    versions = _images.keys(),
    scripts = ["tpcc/tx", "tpcb/tx", "tpch/tx", "tpcds", "simple", "execute_sql", "baseline", "banking"],
    # The run table's name of the stand: a CEL expression over the run's inputs.
    subject = "'YDB ' + inputs.version + ' · ' + inputs.fault_tolerance + ' · ×' + string(inputs.storage_nodes)",
    inputs = _inputs,
    stand = _stand,
    client = _client,
    url = _url,
    driver = "ydb",
    rules = _rules,
    ready = _ready,
    state_replicas = state_replicas,
    can_start = _can_start,
    refusals = [mirror_needs_yandex],
    # Scripts stroppy cannot run on YDB yet, by the issue that tracks them.
    broken = {"banking": 311},
    # The stroppy container of a grpcs stand verifies the nodes with the run's CA.
    client_tls = lambda i: tls("ydb", _certs, user = "stroppy") if i.grpcs else None,
    client_options = lambda i: {"caCertFile": _certs + "/ca.crt"} if i.grpcs else {},
)
