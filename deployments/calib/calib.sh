#!/bin/bash
# The calibration (design §10.2): CPU on one thread and all threads, memory
# bandwidth, the disk's random 4k and sequential throughput. Each tool's
# result is one JSON line on stdout, read by the pipeline's activity.
#
# CALIB_PATH is the directory measured (a data disk's mount, or a scratch
# directory on the boot disk); CALIB_CPU, CALIB_MEMORY, CALIB_DISK_RAND and
# CALIB_DISK_SEQ are the durations in seconds.
set -euo pipefail

path="${CALIB_PATH:-/var/tmp/stroppy-calib}"
cpu="${CALIB_CPU:-5}"
memory="${CALIB_MEMORY:-5}"
disk_rand="${CALIB_DISK_RAND:-10}"
disk_seq="${CALIB_DISK_SEQ:-5}"
threads="$(nproc)"
mkdir -p "$path"

line() {
  jq -cn --arg metric "$1" --argjson value "$2" '{metric: $metric, value: $value}'
}

events() {
  sysbench cpu run --cpu-max-prime=10000 --time="$1" --threads="$2" --events=0 2>/dev/null \
    | sed -n 's/^    events per second: *\([0-9.]*\)$/\1/p'
}

line cpu_st "$(events "$cpu" 1)"
line cpu_mt "$(events "$cpu" "$threads")"

line mem_gbps "$(sysbench memory run --memory-block-size=1K --memory-total-size=100G --time="$memory" --memory-oper=read 2>/dev/null \
  | awk '/ MiB transferred / { sub(/^\(/, "", $4); printf "%.3f", $4 * 1048576 / 1e9 }')"

scratch="$(mktemp -d "$path/calib.XXXXXXXX")"
trap 'rm -rf -- "$scratch"' EXIT
cd "$scratch"
line disk_iops "$(fio --name=rand --filename=calib-rand.tmp --size=1G --rw=randrw --bs=4k --iodepth=32 --ioengine=libaio --direct=1 --time_based --runtime="$disk_rand" --output-format=json \
  | jq '{read_iops: .jobs[0].read.iops, write_iops: .jobs[0].write.iops} | .read_iops + .write_iops')"
line disk_mbps "$(fio --name=seq --filename=calib-seq.tmp --size=1G --rw=read --bs=1M --ioengine=libaio --direct=1 --time_based --runtime="$disk_seq" --output-format=json \
  | jq '.jobs[0].read.bw_bytes / 1e6')"
