# etcd 3.5: one cluster over the machines it is given.
load("@stand", "service")
load("@test", "pick")
load("stroppy/std@v1", "product")

VERSION = "3.5.33"
PORT = 2379
_peer = 2380
_conf = "/etc/stroppy/etcd.yml"

# What the Metrics tab of a run watches on etcd: a slow disk or network here
# holds every change of the primary back.
metrics = [
    pick("etcd_fsync", expr = 'histogram_quantile(0.99, sum by (le, "graphene.agent") (rate(etcd_disk_wal_fsync_duration_seconds_bucket[1m])))'),
    pick("etcd_commit", expr = 'histogram_quantile(0.99, sum by (le, "graphene.agent") (rate(etcd_disk_backend_commit_duration_seconds_bucket[1m])))'),
    pick("etcd_network", expr = 'histogram_quantile(0.99, sum by (le, To) (rate(etcd_network_peer_round_trip_time_seconds_bucket[1m])))'),
    pick("etcd_leader", expr = 'sum by ("graphene.agent") (increase(etcd_server_leader_changes_seen_total[5m]))'),
    pick("etcd_calls", expr = 'sum by (grpc_method) (rate(grpc_server_handled_total{grpc_type="unary"}[1m])) > 0'),
]

def etcd(on, key = "etcd", data = None):
    """data: the mounted disk its log lives on."""
    def config(m):
        members = ["%s=http://%s:%d" % (p.machine.name, p.ip, _peer) for p in server.on(on).instances()]
        return "\n".join([
            "name: " + m.name, "data-dir: /var/lib/etcd", "logger: zap", "metrics: extensive",
            "listen-peer-urls: http://0.0.0.0:%d" % _peer, "listen-client-urls: http://0.0.0.0:%d" % PORT,
            "initial-advertise-peer-urls: http://%s:%d" % (m.ip, _peer), "advertise-client-urls: http://%s:%d" % (m.ip, PORT),
            "initial-cluster: " + ",".join(members), "initial-cluster-token: stroppy", "initial-cluster-state: new",
            "auto-compaction-mode: periodic", 'auto-compaction-retention: "1h"', "",
        ])

    server = service(
        key, on = on, image = "quay.io/coreos/etcd:v" + VERSION, ports = [PORT, _peer], restart = "always", logs = "json",
        cmd = ["/usr/local/bin/etcd", "--config-file=" + _conf], files = lambda m: {_conf: config(m)},
        mounts = {"/var/lib/etcd": data + "/etcd"} if data else {}, scrape = ":%d/metrics" % PORT,
        ready = ["CMD", "/usr/local/bin/etcdctl", "--endpoints=http://127.0.0.1:%d" % PORT, "endpoint", "health"],
    )
    return product(server, PORT, protocol = "grpc", cluster = struct(port = _peer, label = "raft"), on = on)
