# The kernel of a machine a database runs on. A test that wants its machines
# prepared adds database_host(...) to the stand; without it they stay as the
# image boots them.
load("@stand", "host")

_THP = "/sys/kernel/mm/transparent_hugepage/"
# Swap only under pressure, writeback in small batches, room for mappings,
# files, async I/O and connections, a dead peer noticed in minutes.
_PROFILE = {
    "vm.swappiness": 1, "vm.dirty_ratio": 20, "vm.dirty_background_ratio": 10, "vm.max_map_count": 262144,
    "fs.file-max": 2097152, "fs.aio-max-nr": 1048576, "net.core.somaxconn": 4096,
    "net.core.rmem_max": 16777216, "net.core.wmem_max": 16777216,
    "net.ipv4.tcp_keepalive_time": 300, "net.ipv4.tcp_keepalive_intvl": 30, "net.ipv4.tcp_keepalive_probes": 5,
}

def database_host(on, huge_pages = None, sysctl = {}, thp = "never"):
    """huge_pages: a function of the machine, how many 2 MB pages its
    server's shared memory takes (a product offers it). thp: transparent
    huge pages, never or madvise."""
    def values(m):
        out = dict(_PROFILE, **sysctl)
        out["vm.nr_hugepages"] = huge_pages(m) if huge_pages else 0
        return out

    return [host.sysctl(values, on = on), host.sysfs(_THP + "enabled", thp, on = on),
            host.sysfs(_THP + "defrag", "defer+madvise" if thp == "madvise" else thp, on = on)]
