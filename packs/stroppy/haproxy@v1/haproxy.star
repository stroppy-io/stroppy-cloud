# HAProxy, the same for every product behind it: its metrics and its log
# come along wherever it is put.
load("@stand", "service")
load("@test", "pick")
load("stroppy/std@v1", "product", "to")

VERSION = "3.0"
_conf = "/usr/local/etc/haproxy/haproxy.cfg"
# Inactivity timers. A load or an analytic query is silent for hours, and a
# proxy must not cut it: the longest HAProxy takes, just over 24 days.
_idle = 24 * 24 * 3600

# What the Metrics tab of a run watches on the balancer.
metrics = [
    pick("haproxy_sessions", expr = 'sum by (server) (haproxy_server_current_sessions{proxy="main"})'),
    pick("haproxy_bytes", expr = 'sum by (server) (rate(haproxy_server_bytes_in_total{proxy="main"}[1m]) + rate(haproxy_server_bytes_out_total{proxy="main"}[1m]))'),
    pick("haproxy_queue", expr = 'max(haproxy_backend_current_queue{proxy="main"})'),
    pick("haproxy_connect", expr = 'max by (server) (haproxy_server_connect_time_average_seconds{proxy="main"})'),
    pick("haproxy_up", expr = 'max by (server) (haproxy_server_status{proxy="main",state="UP"})'),
]

def _text(port, metrics_port, check, peers):
    if check != None:
        # HTTP/1.1 with a Host: some servers answer 400 without one.
        test = ["option httpchk", "http-check send meth GET uri %s ver HTTP/1.1 hdr Host localhost" % check.path, "http-check expect status 200"]
    else:
        test = ["option tcp-check"]
    return "\n".join([
        "global", "    maxconn 20000", "    log stdout format raw local0 info",
        "defaults", "    mode tcp", "    log global", "    option tcplog", "    retries 2", "    timeout connect 4s", "    timeout check 5s",
        "    timeout client %ds" % _idle, "    timeout server %ds" % _idle,
        "listen main", "    bind *:%d" % port, "    balance leastconn", "    option socket-stats",
    ] + ["    " + line for line in test] + ["    default-server inter 3s fall 3 rise 2 on-marked-down shutdown-sessions"] + [
        "    server %s %s:%d check port %d" % (name, ip, target, check.port if check != None else target) for name, ip, target in peers
    ] + ["listen metrics", "    bind 127.0.0.1:%d" % metrics_port, "    mode http", "    no log",
         "    http-request use-service prometheus-exporter if { path /metrics }", ""])

def doors(roles, target, port, key, check = None, metrics_port = 8405):
    """A proxy on every machine of every role that asks `target`, which reaches
    it at its own address and outlives any node behind it. Answers
    struct(port, protocol, items, at): at(role) is the one on that role."""
    made = [(role, haproxy(role, target, port, key = "%s_%s" % (key, role.key), check = check, metrics_port = metrics_port)) for role in roles]

    def at(role):
        for one, door in made:
            if one == role:
                return door
        fail("%s has no door on %s" % (key, role.key))

    return struct(port = port, protocol = target.protocol, items = [item for _, door in made for item in door.items], at = at)

def haproxy(on, target, port, key = "haproxy", check = None, metrics_port = 8405):
    """Listens on `port` of every machine of `on`, over every instance of
    `target`. check: struct(path, port), the HTTP answer that makes an
    instance fit for this listener, by = the program that gives it when it is
    not the target itself; a TCP check without it. metrics_port: a
    second proxy on one machine takes another."""
    # A product may keep several servers on a machine, each on its own port.
    targets = [target] + getattr(target, "beside", [])

    def files(m):
        peers = []
        for n, one in enumerate(targets):
            tail = "" if n == 0 else "-%d" % (n + 1)
            peers += [(p.machine.name + tail, p.ip, one.port) for p in sorted(one.service.on(target.on).instances(), key = lambda p: p.machine.name)]
        return {_conf: _text(port, metrics_port, check, peers)}

    server = service(
        key, on = on, image = "haproxy:" + VERSION, ports = [port], files = files, restart = "always", after = [one.service for one in targets],
        scrape = ":%d/metrics" % metrics_port,
        # Ready when an instance behind it passed its check, not when it listens.
        ready = ["CMD", "bash", "-ec", ("haproxy -c -f %s >/dev/null; exec 3<>/dev/tcp/127.0.0.1/%d; " +
                 "printf 'GET /metrics HTTP/1.0\\r\\n\\r\\n' >&3; grep -q 'haproxy_backend_active_servers{proxy=\"main\"} [1-9]' <&3") % (_conf, metrics_port)],
    )
    talks = [to(target)] + [struct(service = one.service, protocol = target.protocol, port = one.port, label = None, local = False) for one in targets[1:]]
    if check != None and check.port != target.port:
        talks.append(struct(service = getattr(check, "by", target.service), protocol = "http", port = check.port, label = "health check", local = False))
    return product(server, port, protocol = target.protocol, talks = talks, on = on)
