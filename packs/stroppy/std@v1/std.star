# What products share: what each answers, how a test puts them together, and
# the kernel of a machine a database runs on.
load("@stand", "host", "link")

def to(other, protocol = None, port = None, label = None, local = False):
    """A connection to another product. local: to its instance on the same
    machine, what a config calls 127.0.0.1."""
    return struct(service = other.service, protocol = protocol or other.protocol, port = port or other.port, label = label, local = local)

def _link(start, t):
    return link(start, t.service, protocol = t.protocol, port = t.port, label = t.label, local = t.local)

def product(service, port, protocol = "tcp", items = [], talks = [], cluster = None, **facts):
    """One product on the stand.

    service: what others connect to, on `port`, speaking `protocol`. items:
    what comes with it (its exporter, its setup jobs). talks: to(...) of
    every product it was given: being handed one is the connection, and the
    topology needs no other word. cluster: struct(port, label) when its
    instances talk to each other."""
    links = [_link(service, t) for t in talks]
    if cluster != None:
        links.append(link(service, service, protocol = protocol, port = cluster.port, label = cluster.label))
    return struct(service = service, port = port, protocol = protocol, items = [service] + items + links, **facts)

def assemble(roles, products, generator = None, talks = [], extra = []):
    """The stand's list: the roles, everything the products brought, whom
    the load generator talks to, and the test's own items."""
    out = list(roles) + list(extra)
    for one in products:
        out += one.items
    return out + [_link(generator, t) for t in talks]

# -- The kernel of a database's machine. A test that wants its machines
# prepared adds database_host(...) to the stand; without it they stay as the
# image boots them. --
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
