load("@stand", "disk", "host", "job", "link", "role", "service")
load("@test", "input")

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

_inputs = [
    input.choice("version", _images.keys() + ["managed"], default = "26.2"),
    input.choice("tuning", ["stock", "auto"], default = "stock"),
    input.choice("fault_tolerance", ["none", "block-4-2", "mirror-3-dc"], default = "none"),
    input.int("storage_nodes", min = 1, max = 64, default = 1),
    input.int("database_nodes", min = 1, max = 64, default = 1),
    input.int("pdisks_per_node", min = 1, max = 8, default = 1),
    input.choice("disk_type", _media.keys(), default = "SSD"),
    input.int("storage_groups", min = 0, max = 1024, default = 0),
    input.bool("auto_size_pdisks", default = True),
    input.string("database_path", max_len = 255, pattern = "^/Root/[A-Za-z0-9_][A-Za-z0-9_-]*(/[A-Za-z0-9_][A-Za-z0-9_-]*)*$", default = "/Root/stroppy"),
]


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
    choose = 9 if erasure == "mirror-3-dc" else (5 if erasure == "block-4-2" else 1)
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
interconnect_config:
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
        choose, group, channels, node_type, cpu, _compute_port, _monitor, _data, query, memory, target, cache_min, cache_max, broker,
    )


def _grpc(address, port):
    return "grpc://%s:%d" % (address, port)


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


def _stand(i, env, workload):
    if i.version == "managed":
        fail("Managed YDB requires provider provisioning and IAM, which the YDB pack does not provide")
    mirrored = i.fault_tolerance == "mirror-3-dc"
    if mirrored and env.provider != "yandex":
        fail("YDB mirror-3-dc requires three physical provider zones in Yandex Cloud")
    if mirrored and (i.storage_nodes < 9 or i.storage_nodes % 3 != 0):
        fail("YDB mirror-3-dc needs at least nine storage nodes, divisible by three")
    if i.fault_tolerance == "block-4-2" and i.storage_nodes < 8:
        fail("YDB block-4-2 needs at least eight storage nodes")
    if i.fault_tolerance == "none" and i.storage_nodes != 1:
        fail("YDB without data redundancy supports one storage node")
    # Every file needs at least 80 GiB plus filesystem headroom on its disk.
    share = 3 if mirrored else (1.5 if i.fault_tolerance == "block-4-2" else 1)
    recommended = -(-(workload.data_gb * share) // i.storage_nodes)
    floor = 80 * i.pdisks_per_node + 20
    storage_gb = recommended if recommended > floor else floor
    db = role("db", count = i.storage_nodes, size = "s", mem = "highcpu", zone_spread = 3 if mirrored else 1, disks = [disk("data", gb = storage_gb, cls = "ssd", mount = "/data")])
    compute = role("db_compute", count = i.database_nodes, size = "s", mem = "highcpu", zone_spread = 3 if mirrored else 1, disks = [disk("data", gb = 20, cls = "ssd", mount = "/data")])
    image = _images[i.version]
    limits = {"memlock": -1, "nofile": 1048576} if i.tuning == "auto" else {}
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
        ports = [_compute_port, _interconnect, _monitor], mounts = {_data: "data/ydb"},
        cmd = lambda m: ["-ec", 'mkdir -p /ydb_data/spilling\nexec /ydbd "$@"', "--"] + _server_args(_compute_port) + [
            "--tenant", i.database_path, "--node-broker", _grpc(storage.on(db.first()).ip, _storage_port),
            "--data-center", m.zone or env.region, "--rack", m.name.replace("_", "-"),
        ],
        files = lambda m: {_conf: _config(i, env, storage.on(db.all()).instances(), m, workload, "COMPUTE")},
        ready = ["CMD", "/ydb", "-e", _grpc("127.0.0.1", _compute_port), "-d", i.database_path, "scheme", "ls", i.database_path],
        restart = "always", ulimits = limits, scrape = ":%d/counters/prometheus" % _monitor,
    )
    items = [db, compute, storage, init, server, link(server, storage), link(storage, storage)]
    if i.tuning == "auto":
        for target in [db, compute]:
            items += [host.sysctl({"vm.overcommit_memory": 1}, on = target),
                      host.sysfs("/sys/kernel/mm/transparent_hugepage/enabled", "madvise", on = target)]
    return items


def _client(items, _):
    return [item for item in items if type(item) == "service" and item.key == "ydb"][0]


def _url(st, i):
    return _grpc(st.db_compute.first().ip, _compute_port) + i.database_path


ydb = struct(
    versions = _images.keys(),
    scripts = ["tpcc/tx", "tpcb/tx", "tpch/tx", "tpcds", "simple", "execute_sql", "baseline", "banking"],
    # The run table's name of the stand: a CEL expression over the run's inputs.
    subject = "'YDB ' + inputs.version + ' · ' + inputs.fault_tolerance + ' · ×' + string(inputs.storage_nodes)",
    inputs = _inputs,
    stand = _stand,
    client = _client,
    url = _url,
    driver = "ydb",
)
