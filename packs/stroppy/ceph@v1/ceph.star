# Ceph with a RADOS gateway on every machine: monitors on three of them, an
# OSD per disk on a BlueStore file.
load("@stand", "service")
load("@test", "pick")
load("stroppy/std@v1", "metrics_relay", "product")
load("stroppy/s3@v1", "PORT", "access", "bucket_jobs", "in_order")

VERSION = "21.2.0"
_metrics = 9926
# The manager keeps the cluster's own numbers (health, pools, placement groups)
# apart from the daemons' counters.
_manager, _manager_relay = 9283, 9927
_fsid = "5b0c2a7e-7d2e-4c55-9e0f-5374726f7079"
_admin_key = "AgAxtyJrG7MRMCAAWud5eX9ZYsnE1FP3AiWEhHUQrMKCJMwM53LdramBmys="
_mon_key = "AgAxtyJr5ILEMCAAqu8Ymxa3U/E/THiGdCmRcUU0T5L3qS8INxHBmF4S/cM="

_node_sh = """#!/bin/bash
# One Ceph node of the stand: a monitor on the first three nodes, the manager
# on the first and its standby on the second, an OSD per data disk on a BlueStore file, and a RADOS
# gateway. The first node also lays out the erasure-coded data pool and the
# stand's S3 user. Every step is skipped when its state is already on disk,
# so a restarted container resumes the same cluster.
set -euo pipefail
rm -f /tmp/ready
: "${FSID:?}" "${MON_IPS:?}" "${MY_IP:?}" "${NODE:?}" "${NODES:?}" "${DISKS:?}" "${DISK_KEYS:?}" "${FIRST:?}" "${METRICS_PORT:?}" "${EC_K:?}" "${EC_M:?}" "${BLOCK_GB:?}" "${MEMORY_BYTES:?}"
: "${ADMIN_KEY:?}" "${MON_KEY:?}" "${ACCESS_KEY:?}" "${SECRET_KEY:?}" "${PORT:?}"
IFS=, read -r -a mons <<< "$MON_IPS"

mkdir -p /etc/ceph /var/run/ceph
{
  echo "[global]"
  echo "fsid = $FSID"
  echo "mon_host = $(for ip in "${mons[@]}"; do printf '[v2:%s:3300,v1:%s:6789] ' "$ip" "$ip"; done)"
  echo "public_addr = $MY_IP"
  echo "auth_cluster_required = cephx"
  echo "auth_service_required = cephx"
  echo "auth_client_required = cephx"
  echo "osd_pool_default_size = 3"
  echo "osd_pool_default_min_size = 2"
  echo "osd_crush_chooseleaf_type = 1"
  echo "mon_allow_pool_size_one = false"
  echo "mon_warn_on_insecure_global_id_reclaim_allowed = false"
  echo "osd_objectstore = bluestore"
  echo "bluestore_block_create = true"
  echo "bluestore_block_size = $((BLOCK_GB * 1000000000))"
  echo "osd_memory_target = $MEMORY_BYTES"
  echo "log_to_stderr = true"
  echo "err_to_stderr = true"
  echo "log_file = /dev/null"
  echo "mon_cluster_log_to_stderr = false"
  # The exporter finds a daemon's process by its pid file.
  echo 'pid_file = /var/run/ceph/$name.pid'
  echo "rgw_user_counters_cache = true"
  echo "rgw_bucket_counters_cache = true"
  echo "[mon]"
  echo "mon_data = /$FIRST/mon"
  echo "[mgr]"
  echo "mgr_data = /$FIRST/mgr"
  # The cloud reports its volumes as spinning, and a container can't ask about
  # them: Ceph would give a disk one queue and count on 315 operations a
  # second. These are its own figures for solid-state disks.
  echo "[osd]"
  echo "bluestore_debug_enforce_settings = ssd"
  echo "osd_op_num_shards = 8"
  echo "osd_op_num_threads_per_shard = 2"
  echo "osd_mclock_max_capacity_iops_hdd = 21500"
  echo "osd_mclock_max_sequential_bandwidth_hdd = 1200M"
} > /etc/ceph/ceph.conf
printf '[client.admin]\\n\\tkey = %s\\n\\tcaps mds = "allow *"\\n\\tcaps mgr = "allow *"\\n\\tcaps mon = "allow *"\\n\\tcaps osd = "allow *"\\n' "$ADMIN_KEY" > /etc/ceph/ceph.client.admin.keyring

pids=()
mon_index=-1
for n in "${!mons[@]}"; do [ "${mons[$n]}" = "$MY_IP" ] && mon_index=$n; done
if [ "$mon_index" -ge 0 ]; then
  if [ ! -e /$FIRST/mon/store.db ]; then
    mkdir -p /$FIRST/mon
    args=()
    for n in "${!mons[@]}"; do args+=(--addv "m$n" "[v2:${mons[$n]}:3300,v1:${mons[$n]}:6789]"); done
    monmaptool --create --fsid "$FSID" "${args[@]}" /tmp/monmap
    { printf '[mon.]\\n\\tkey = %s\\n\\tcaps mon = "allow *"\\n' "$MON_KEY"; cat /etc/ceph/ceph.client.admin.keyring; } > /tmp/mon.keyring
    ceph-mon --mkfs -i "m$mon_index" --monmap /tmp/monmap --keyring /tmp/mon.keyring
  fi
  ceph-mon -f -i "m$mon_index" --public-addr "$MY_IP" & pids+=($!)
fi

until timeout 10 ceph -s >/dev/null 2>&1; do sleep 2; done

if [ "$NODE" = 0 ]; then
  mkdir -p /$FIRST/mgr
  ceph auth get-or-create mgr.x mon 'allow profile mgr' osd 'allow *' mds 'allow *' > /$FIRST/mgr/keyring
  ceph mgr module enable prometheus --force
  ceph-mgr -f -i x & pids+=($!)
fi
if [ "$NODE" = 1 ]; then
  # The cluster's own numbers are read from the first node: its manager is the active one.
  until ceph mgr stat -f json | grep -q '"active_name": *"x"'; do sleep 2; done
  mkdir -p /$FIRST/mgr
  ceph auth get-or-create mgr.y mon 'allow profile mgr' osd 'allow *' mds 'allow *' > /$FIRST/mgr/keyring
  ceph-mgr -f -i y & pids+=($!)
fi

IFS=, read -r -a disks <<< "$DISK_KEYS"
for d in "${!disks[@]}"; do
  id=$((NODE * DISKS + d))
  dir=/${disks[$d]}/osd
  if [ ! -e "$dir/ready" ]; then
    mkdir -p "$dir"
    uuid=$(cat "$dir/fsid_planned" 2>/dev/null || uuidgen | tee "$dir/fsid_planned")
    ceph osd new "$uuid" "$id" >/dev/null
    ceph auth get-or-create "osd.$id" mon 'allow profile osd' mgr 'allow profile osd' osd 'allow *' > "$dir/keyring"
    ceph-osd --mkfs -i "$id" --osd-uuid "$uuid" --osd-data "$dir" --keyring "$dir/keyring"
    touch "$dir/ready"
  fi
  ceph-osd -f -i "$id" --osd-data "$dir" --keyring "$dir/keyring" & pids+=($!)
done

if [ "$NODE" = 0 ]; then
  until [ "$(ceph osd stat -f json | python3 -c 'import json,sys; print(json.load(sys.stdin)["num_up_osds"])')" -ge $((DISKS * NODES)) ]; do sleep 2; done
  # Data and coding chunks, one per host.
  ceph osd erasure-code-profile set s3 k="$EC_K" m="$EC_M" crush-failure-domain=host
  ceph osd pool ls | grep -qx default.rgw.buckets.data || {
    ceph osd pool create default.rgw.buckets.data erasure s3
    ceph osd pool application enable default.rgw.buckets.data rgw
    ceph osd pool set default.rgw.buckets.data bulk true
  }
fi
until ceph osd pool ls | grep -qx default.rgw.buckets.data; do sleep 2; done

mkdir -p /$FIRST/rgw
ceph auth get-or-create "client.rgw.$NODE" mon 'allow rw' osd 'allow rwx' mgr 'allow rw' > /$FIRST/rgw/keyring
radosgw -f -n "client.rgw.$NODE" --keyring /$FIRST/rgw/keyring --rgw-frontends "beast port=$PORT" & pids+=($!)
until curl -fsS -o /dev/null "http://127.0.0.1:$PORT/"; do sleep 2; done
if [ "$NODE" = 0 ] && ! radosgw-admin user info --uid stand >/dev/null 2>&1; then
  radosgw-admin user create --uid stand --display-name stand --access-key "$ACCESS_KEY" --secret-key "$SECRET_KEY" >/dev/null
fi
# The counters of this machine's daemons, read from their sockets.
ceph-exporter -f --sock-dir /var/run/ceph --addrs 127.0.0.1 --port "$METRICS_PORT" --prio-limit 0 --stats-period 10 & pids+=($!)
touch /tmp/ready
wait -n "${pids[@]}"
"""

def _line(expr, label, value):
    """An expression as one named line of a panel."""
    return 'label_replace(%s, "%s", "%s", "", "")' % (expr, label, value)

# What the Metrics tab of a run watches on it.
metrics = [
    pick("ceph_requests", expr = " or ".join([_line("sum(rate(ceph_rgw_op_put_obj_ops[1m]))", "op", "put"), _line("sum(rate(ceph_rgw_op_get_obj_ops[1m]))", "op", "get")])),
    pick("ceph_latency", expr = " or ".join([
        _line("sum(rate(ceph_rgw_op_%s_obj_lat_sum[1m])) / sum(rate(ceph_rgw_op_%s_obj_lat_count[1m]))" % (op, op), "op", op) for op in ["put", "get"]])),
    pick("ceph_bytes", expr = " or ".join([_line("sum(rate(ceph_rgw_op_put_obj_bytes[1m]))", "way", "in"), _line("sum(rate(ceph_rgw_op_get_obj_bytes[1m]))", "way", "out")])),
    pick("ceph_queue", expr = "sum(ceph_rgw_qlen)"),
    pick("ceph_osd_write", expr = "sum by (ceph_daemon) (rate(ceph_osd_op_w_latency_sum[1m])) / sum by (ceph_daemon) (rate(ceph_osd_op_w_latency_count[1m]))"),
    pick("ceph_sync", expr = "sum by (ceph_daemon) (rate(ceph_bluestore_kv_sync_lat_sum[1m])) / sum by (ceph_daemon) (rate(ceph_bluestore_kv_sync_lat_count[1m]))"),
    pick("ceph_health", expr = "max(ceph_health_status)"),
]

def _osd_memory(m, disks):
    """The bytes one disk's daemon keeps: what the monitor, the manager, the
    gateway and the system leave of the machine, shared by the disks. Ceph
    takes no less than 1 GB."""
    mib = int((int(m.hardware.ram_gb) * 1024 * 7 // 10 - 2048) / disks)
    return (mib if mib > 1024 else 1024) << 20

def ceph(on, disks, buckets = [], key = "ceph", erasure = (2, 2)):
    """on: a role. disks: the keys of its disks, each mounted at /<key>.
    erasure: data and coding chunks, each on a machine of its own."""
    if on.count < erasure[0] + erasure[1]:
        fail("ceph codes objects %d+%d and needs %d machines, the role has %d" % (erasure[0], erasure[1], erasure[0] + erasure[1], on.count))

    def env(m):
        ips = in_order(server, on)
        return {
            "FSID": _fsid, "MON_IPS": ",".join(ips[:3]), "MY_IP": m.ip, "NODE": str(ips.index(m.ip) if m.ip in ips else 0), "NODES": str(on.count),
            "DISKS": str(len(disks)), "DISK_KEYS": ",".join(disks), "FIRST": disks[0], "METRICS_PORT": str(_metrics),
            "EC_K": str(erasure[0]), "EC_M": str(erasure[1]),
            # The BlueStore file leaves a twentieth of the disk to the filesystem.
            "BLOCK_GB": str(int(m.disk(disks[0]).gb) * 19 // 20), "MEMORY_BYTES": str(_osd_memory(m, len(disks))), "ADMIN_KEY": _admin_key, "MON_KEY": _mon_key,
            "ACCESS_KEY": access.key, "SECRET_KEY": access.secret, "PORT": str(PORT),
        }

    server = service(
        key, on = on, image = "quay.io/ceph/ceph:v" + VERSION, ports = [PORT, 3300, 6789], restart = "always", ulimits = {"nofile": 1048576},
        entrypoint = ["/bin/bash"], cmd = ["/node.sh"], files = {"/node.sh": _node_sh}, env = env, mounts = {"/" + d: d + "/ceph" for d in disks},
        ready = ["bash", "-c", "test -f /tmp/ready && curl -fsS -o /dev/null http://127.0.0.1:%d/" % PORT], scrape = ":%d/metrics" % _metrics,
    )
    made = bucket_jobs(buckets, on.first(), server)
    # The gateway: 3300 and 6789 are open on the monitors only.
    cluster = metrics_relay(key + "_manager", on.first(), server, ":%d/metrics" % _manager, _manager_relay)
    return product(server, PORT, protocol = "http", items = made + cluster, on = on, access = access, made = made,
                   cluster = struct(port = PORT, label = "replication and recovery"), healthy = struct(path = "/", port = PORT))
