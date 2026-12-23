# HAProxy, the same for every product behind it: its metrics and its log
# come along wherever it is put.
load("@stand", "service")
load("stroppy/std@v1", "product", "to")

VERSION = "3.0"
_conf = "/usr/local/etc/haproxy/haproxy.cfg"
# Inactivity timers. A load or an analytic query is silent for hours, and a
# proxy must not cut it: the longest HAProxy takes, just over 24 days.
_idle = 24 * 24 * 3600

def _text(port, metrics_port, target_port, check, peers):
    if check != None:
        # HTTP/1.1 with a Host: some servers answer 400 without one.
        test = ["option httpchk", "http-check send meth GET uri %s ver HTTP/1.1 hdr Host localhost" % check.path, "http-check expect status 200"]
    else:
        test = ["option tcp-check"]
    return "\n".join([
        "global", "    maxconn 20000", "    log stdout format raw local0 info",
        "defaults", "    mode tcp", "    log global", "    option tcplog", "    retries 2", "    timeout connect 4s", "    timeout check 5s",
        "    timeout client %ds" % _idle, "    timeout server %ds" % _idle,
        "listen main", "    bind *:%d" % port, "    balance leastconn",
    ] + ["    " + line for line in test] + ["    default-server inter 3s fall 3 rise 2 on-marked-down shutdown-sessions"] + [
        "    server %s %s:%d check port %d" % (p.machine.name, p.ip, target_port, check.port if check != None else target_port) for p in peers
    ] + ["listen metrics", "    bind 127.0.0.1:%d" % metrics_port, "    mode http", "    no log",
         "    http-request use-service prometheus-exporter if { path /metrics }", ""])

def haproxy(on, target, port, key = "haproxy", check = None, metrics_port = 8405):
    """Listens on `port` of every machine of `on`, over every instance of
    `target`. check: struct(path, port), the HTTP answer that makes an
    instance fit for this listener, by = the program that gives it when it is
    not the target itself; a TCP check without it. metrics_port: a
    second proxy on one machine takes another."""
    def files(m):
        peers = sorted(target.service.on(target.on).instances(), key = lambda p: p.machine.name)
        return {_conf: _text(port, metrics_port, target.port, check, peers)}

    server = service(
        key, on = on, image = "haproxy:" + VERSION, ports = [port], files = files, restart = "always", after = [target.service],
        scrape = ":%d/metrics" % metrics_port,
        # Ready when an instance behind it passed its check, not when it listens.
        ready = ["CMD", "bash", "-ec", ("haproxy -c -f %s >/dev/null; exec 3<>/dev/tcp/127.0.0.1/%d; " +
                 "printf 'GET /metrics HTTP/1.0\\r\\n\\r\\n' >&3; grep -q 'haproxy_backend_active_servers{proxy=\"main\"} [1-9]' <&3") % (_conf, metrics_port)],
    )
    talks = [to(target)]
    if check != None and check.port != target.port:
        talks.append(struct(service = getattr(check, "by", target.service), protocol = "http", port = check.port, label = "health check", local = False))
    return product(server, port, protocol = target.protocol, talks = talks, on = on)
