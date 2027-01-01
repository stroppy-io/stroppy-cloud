# What products share: what each answers, how a test puts them together, and
# the kernel of a machine a database runs on.
load("@stand", "host", "link")

def to(other, protocol = None, port = None, label = None, local = False):
    """A connection to another product. local: to its instance on the same
    machine, what a config calls 127.0.0.1."""
    return struct(service = other.service, protocol = protocol or other.protocol, port = port or other.port, label = label, local = local)

def _link(start, t):
    return link(start, t.service, protocol = t.protocol, port = t.port, label = t.label, local = t.local)

# What small helpers in Python run on.
PYTHON = "python:3.13-alpine"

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

# -- A second metrics endpoint. The agent reads one per container; a server
# that spreads its metrics over two gets a neighbour that passes the other on. --
_RELAY = """
import http.server, sys, urllib.error, urllib.request

class Relay(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        try:
            with urllib.request.urlopen(sys.argv[2], timeout=8) as answer:
                status, kind, body = answer.status, answer.headers.get("Content-Type", "text/plain"), answer.read()
        except (OSError, urllib.error.URLError) as error:
            status, kind, body = 502, "text/plain", str(error).encode()
        self.send_response(status)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass

http.server.ThreadingHTTPServer(("127.0.0.1", int(sys.argv[1])), Relay).serve_forever()
"""

def metrics_relay(key, on, server, address, port):
    """What `server` answers at `address`, :port/path on its own machine, read
    as this service's metrics. port: a free one of the machine."""
    script = "/etc/stroppy/relay.py"
    relay = service(key, on = on, image = PYTHON, ports = [port], restart = "always", after = [server], scrape = ":%d/metrics" % port,
                    files = {script: _RELAY}, cmd = ["python3", script, str(port), "http://127.0.0.1" + address])
    return product(relay, port, protocol = "http", talks = [struct(service = server, protocol = "http", port = int(address[1:].partition("/")[0]), label = "metrics", local = True)]).items

# -- The kernel of a database's machine. A test that wants its machines
# prepared adds database_host(...) to the stand; without it they stay as the
# image boots them. --
_THP = "/sys/kernel/mm/transparent_hugepage/"
# Swap only under pressure, writeback in small batches, room for mappings,
# files, async I/O and connections, a dead peer noticed in minutes. The cloud
# forgets a connection that was silent for 180 seconds: keepalive comes sooner.
_PROFILE = {
    "vm.swappiness": 1, "vm.dirty_ratio": 20, "vm.dirty_background_ratio": 10, "vm.max_map_count": 262144,
    "fs.file-max": 2097152, "fs.aio-max-nr": 1048576, "net.core.somaxconn": 4096,
    "net.core.rmem_max": 16777216, "net.core.wmem_max": 16777216,
    "net.ipv4.tcp_keepalive_time": 60, "net.ipv4.tcp_keepalive_intvl": 30, "net.ipv4.tcp_keepalive_probes": 5,
}

# The kernel reads 128 KB ahead. A standby that fell behind the load is sent
# the journal from the disk, and a busy network disk answers in milliseconds:
# that is 60-150 MB/s, less than the load writes, so it never catches up. At
# 4 MB, the size the cloud asks for its full bandwidth, it does.
_read_ahead_sectors = 8192
_READ_AHEAD = """[Unit]
Description=Read ahead of the journal disk

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/bin/sh -ec "findmnt -nvo SOURCE --target {mount} | xargs blockdev --getra > /run/stroppy-read-ahead"
ExecStart=/bin/sh -ec "findmnt -nvo SOURCE --target {mount} | xargs blockdev --setra {sectors}"
ExecStop=/bin/sh -ec "{{ cat /run/stroppy-read-ahead; findmnt -nvo SOURCE --target {mount} ; }} | xargs blockdev --setra"

[Install]
WantedBy=multi-user.target
"""

def database_host(on, huge_pages = None, sysctl = {}, thp = "never", journal = None):
    """huge_pages: a function of the machine, how many 2 MB pages its
    server's shared memory takes (a product offers it). thp: transparent
    huge pages, never or madvise. journal: where the disk that holds only
    the journal is mounted; it is then read ahead for the standbys."""
    def values(m):
        out = dict(_PROFILE, **sysctl)
        out["vm.nr_hugepages"] = huge_pages(m) if huge_pages else 0
        return out

    ahead = [host.unit("stroppy-read-ahead.service", _READ_AHEAD.format(mount = journal, sectors = _read_ahead_sectors), on = on)] if journal else []
    return ahead + [host.sysctl(values, on = on), host.sysfs(_THP + "enabled", thp, on = on),
                    host.sysfs(_THP + "defrag", "defer+madvise" if thp == "madvise" else thp, on = on)]
