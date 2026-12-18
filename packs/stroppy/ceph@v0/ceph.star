load("@stand", "service")
load("stroppy/s3@v0/s3.star", "ACCESS_KEY", "PORT", "SECRET_KEY", "drives", "peers", "s3")

VERSION = "v21.2.0"
IMAGE = "quay.io/ceph/ceph:" + VERSION
# Monitors need an odd number: three of the four nodes.
MONITORS = 3
# The stand is disposable and private to its run.
_fsid = "5b0c2a7e-7d2e-4c55-9e0f-5374726f7079"
_admin_key = "AgAxtyJrG7MRMCAAWud5eX9ZYsnE1FP3AiWEhHUQrMKCJMwM53LdramBmys="
_mon_key = "AgAxtyJr5ILEMCAAqu8Ymxa3U/E/THiGdCmRcUU0T5L3qS8INxHBmF4S/cM="
# Four OSDs share a 64 GiB node with a monitor and a gateway.
_osd_memory_bytes = 6 * 1024 * 1024 * 1024

_node_sh = """#!/bin/bash
# One Ceph node of the stand: a monitor on the first three nodes, the manager
# on the first, an OSD per data disk on a BlueStore file, and a RADOS
# gateway. The first node also lays out the erasure-coded data pool and the
# stand's S3 user. Every step is skipped when its state is already on disk,
# so a restarted container resumes the same cluster.
set -euo pipefail
rm -f /tmp/ready
: "${FSID:?}" "${MON_IPS:?}" "${MY_IP:?}" "${NODE:?}" "${NODES:?}" "${DISKS:?}" "${BLOCK_GB:?}" "${MEMORY_BYTES:?}"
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
  echo "[mon]"
  echo "mon_data = /data1/mon"
  echo "[mgr]"
  echo "mgr_data = /data1/mgr"
} > /etc/ceph/ceph.conf
printf '[client.admin]\\n\\tkey = %s\\n\\tcaps mds = "allow *"\\n\\tcaps mgr = "allow *"\\n\\tcaps mon = "allow *"\\n\\tcaps osd = "allow *"\\n' "$ADMIN_KEY" > /etc/ceph/ceph.client.admin.keyring

pids=()
mon_index=-1
for n in "${!mons[@]}"; do [ "${mons[$n]}" = "$MY_IP" ] && mon_index=$n; done
if [ "$mon_index" -ge 0 ]; then
  if [ ! -e /data1/mon/store.db ]; then
    mkdir -p /data1/mon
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
  mkdir -p /data1/mgr
  ceph auth get-or-create mgr.x mon 'allow profile mgr' osd 'allow *' mds 'allow *' > /data1/mgr/keyring
  ceph-mgr -f -i x & pids+=($!)
fi

for d in $(seq 1 "$DISKS"); do
  id=$((NODE * DISKS + d - 1))
  dir=/data$d/osd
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
  # Two data and two coding chunks, one per host: any one host may be lost.
  ceph osd erasure-code-profile set s3 k=2 m=2 crush-failure-domain=host
  ceph osd pool ls | grep -qx default.rgw.buckets.data || {
    ceph osd pool create default.rgw.buckets.data erasure s3
    ceph osd pool application enable default.rgw.buckets.data rgw
    ceph osd pool set default.rgw.buckets.data bulk true
  }
fi
until ceph osd pool ls | grep -qx default.rgw.buckets.data; do sleep 2; done

mkdir -p /data1/rgw
ceph auth get-or-create "client.rgw.$NODE" mon 'allow rw' osd 'allow rwx' mgr 'allow rw' > /data1/rgw/keyring
radosgw -f -n "client.rgw.$NODE" --keyring /data1/rgw/keyring --rgw-frontends "beast port=$PORT" & pids+=($!)
until curl -fsS -o /dev/null "http://127.0.0.1:$PORT/"; do sleep 2; done
if [ "$NODE" = 0 ] && ! radosgw-admin user info --uid stand >/dev/null 2>&1; then
  radosgw-admin user create --uid stand --display-name stand --access-key "$ACCESS_KEY" --secret-key "$SECRET_KEY" >/dev/null
fi
touch /tmp/ready
wait -n "${pids[@]}"
"""

def node_env(ip, ips, disk_gb):
    """The environment of one node's script."""
    return {
        "FSID": _fsid, "MON_IPS": ",".join(ips[:MONITORS]), "MY_IP": ip,
        "NODE": str(ips.index(ip)), "NODES": str(len(ips)), "DISKS": str(len(drives())),
        # The BlueStore file leaves a twentieth of the disk to the filesystem.
        "BLOCK_GB": str(disk_gb * 19 // 20), "MEMORY_BYTES": str(_osd_memory_bytes),
        "ADMIN_KEY": _admin_key, "MON_KEY": _mon_key,
        "ACCESS_KEY": ACCESS_KEY, "SECRET_KEY": SECRET_KEY, "PORT": str(PORT),
    }

def _deploy(i, storage):
    svc = service(
        "ceph", on = storage, image = IMAGE, ports = [PORT, 3300, 6789],
        entrypoint = ["/bin/bash"], cmd = ["/node.sh"],
        files = {"/node.sh": _node_sh},
        env = lambda m: node_env(m.ip, [p.ip for p in peers(svc, storage)], int(m.disk("d1").gb)),
        mounts = {path: key + "/ceph" for path, key in drives()},
        ready = ["bash", "-c", "test -f /tmp/ready && curl -fsS -o /dev/null http://127.0.0.1:%d/" % PORT],
        ulimits = {"nofile": 1048576},
        restart = "always",
    )
    return s3.deployed(svc, [svc])

ceph = s3.storage("Ceph RGW", VERSION, "'Ceph RGW " + VERSION + " · EC 2+2'", _deploy,
                  check_path = "/", redundancy = "ec_2_2")
