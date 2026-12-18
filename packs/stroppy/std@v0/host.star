# The host a database runs on under auto tuning: the kernel profile every
# engine package gives its database machines, so engines are measured on
# hosts set the same way. Stock tuning leaves the machine as the image
# boots it.
load("@stand", "host")

# NOFILE is the open-file limit of a database container under auto tuning.
NOFILE = 1048576

_THP = "/sys/kernel/mm/transparent_hugepage/"

# The kernel profile of a database machine: swap only under pressure,
# writeback in small batches, room for many mappings, files, async I/O and
# connections, keepalives that notice a dead peer in minutes.
_SYSCTL = {
    "vm.swappiness": 1,
    "vm.overcommit_memory": 0,
    "vm.overcommit_ratio": 50,
    "vm.dirty_ratio": 20,
    "vm.dirty_background_ratio": 10,
    "vm.max_map_count": 262144,
    "vm.nr_hugepages": 0,
    "kernel.sem": "250 32000 100 128",
    "fs.file-max": 2097152,
    "fs.aio-max-nr": 1048576,
    "net.core.somaxconn": 4096,
    "net.core.rmem_max": 16777216,
    "net.core.wmem_max": 16777216,
    "net.ipv4.tcp_keepalive_time": 300,
    "net.ipv4.tcp_keepalive_intvl": 30,
    "net.ipv4.tcp_keepalive_probes": 5,
}

def _merged(extra):
    out = dict(_SYSCTL)
    out.update(extra)
    return out

def baseline(where, thp = "never", sysctl = None):
    """The host settings of the database machines `where` under auto tuning.
    `thp` is transparent huge pages ("never" or "madvise"; madvise regions
    are compacted in the background, not on a page fault). `sysctl` adds to
    or overrides the profile: a dict, or a function of the machine (huge
    pages sized to its memory)."""
    if sysctl == None:
        values = _SYSCTL
    elif type(sysctl) == "dict":
        values = _merged(sysctl)
    else:
        values = lambda m: _merged(sysctl(m))
    defrag = "defer+madvise" if thp == "madvise" else thp
    return [
        host.sysctl(values, on = where),
        host.sysfs(_THP + "enabled", thp, on = where),
        host.sysfs(_THP + "defrag", defrag, on = where),
    ]
