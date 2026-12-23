# MaxScale in front of MariaDB: it asks the servers who is the primary and
# sends each statement where it belongs.
load("@stand", "service")
load("@test", "pick")
load("maxscale_exporter.star", "SCRIPT")
load("stroppy/mysql@v1", "login")
load("stroppy/std@v1", "PYTHON", "product")

VERSION = "24.02.9"
PORT = 4006
_rest, _exporter_port = 8989, 9104
_conf, _health = "/etc/maxscale.cnf", "/usr/local/bin/stroppy-ready.sh"
_script = "/etc/stroppy/maxscale_exporter.py"

# What the Metrics tab of a run watches on the proxy.
metrics = [
    pick("maxscale_queries", expr = 'sum by (id) (rate(maxscale_service_router_diagnostics_server_query_statistics_total[1m]))'),
    pick("maxscale_connections", expr = 'sum by (server) (maxscale_server_statistics_connections)'),
    pick("maxscale_active", expr = 'sum by (server) (maxscale_server_statistics_active_operations)'),
    pick("maxscale_load", expr = 'max by (thread) (maxscale_thread_load_last_second)'),
    pick("maxscale_state", expr = 'max by (server, value) (maxscale_server_state)'),
]

def _section(name, values):
    return "[%s]\n%s\n" % (name, "".join(["%s=%s\n" % (key, values[key]) for key in values]))

def _text(target, split):
    galera = target.replication == "galera"
    servers = {"server%d" % (n + 1): ip for n, ip in enumerate(target.addresses())}
    who = {"user": login.user, "password": login.password}
    monitor = dict(who, type = "monitor", module = "galeramon" if galera else "mariadbmon", servers = ",".join(servers.keys()),
                   monitor_interval = "2000ms", backend_connect_timeout = "3000ms", backend_read_timeout = "3000ms")
    # The stand's servers keep their parts: the proxy only watches them.
    monitor.update({"use_priority": "true"} if galera else {"auto_failover": "false", "auto_rejoin": "false", "cooperative_monitoring_locks": "none"})
    return "".join([
        _section("maxscale", {"threads": "auto", "admin_host": "127.0.0.1", "admin_port": _rest, "admin_secure_gui": "false", "syslog": "false", "maxlog": "true"}),
    ] + [_section(name, {"type": "server", "address": servers[name], "port": target.port}) for name in servers] + [
        _section("monitor", monitor),
        _section("router", dict(who, type = "service", router = "readwritesplit", servers = ",".join(servers.keys()), enable_root_user = "true",
                                max_slave_connections = 255 if split else 0, master_accept_reads = "false" if split else "true",
                                # A replica answers a read once it has the session's own writes; Galera has no such wait.
                                causal_reads = "global" if split and not galera else "none", transaction_replay = "false")),
        _section("listener", {"type": "listener", "service": "router", "protocol": "mariadb", "address": "0.0.0.0", "port": PORT}),
    ])

def maxscale(on, target, key = "maxscale", split = False):
    """target: mariadb(...). split: a SELECT outside a transaction goes to a
    replica. An exporter beside it reads its REST API."""
    if not target.maria:
        fail("MaxScale stands in front of MariaDB; MySQL takes ProxySQL")

    server = service(
        key, on = on, image = "mariadb/maxscale:" + VERSION, ports = [PORT, _rest], restart = "always", after = [one.service for one in target.servers],
        ulimits = {"nofile": 1048576}, cmd = ["maxscale", "-d", "-U", "maxscale", "-l", "stdout"],
        # Ready when it knows the primary and sees every server.
        files = lambda m: {_conf: _text(target, split), _health: "set -euo pipefail\nstates=\"$(maxctrl --tsv list servers | cut -f5)\"\n" +
                           "grep -qE 'Master|Synced' <<<\"$states\"\ntest \"$(grep -c Running <<<\"$states\")\" -ge %d\n" % len(target.addresses())},
        ready = ["CMD", "bash", _health],
    )
    talks = [struct(service = one.service, protocol = "mysql", port = target.port, label = None, local = False) for one in target.servers]
    exporter = service(
        key + "_exporter", on = on, image = PYTHON, ports = [_exporter_port], restart = "always", after = [server], scrape = ":%d/metrics" % _exporter_port,
        env = {"MAXSCALE_URL": "http://127.0.0.1:%d" % _rest, "MAXSCALE_LOGIN": "admin:mariadb"}, files = {_script: SCRIPT},
        cmd = ["python3", _script, str(_exporter_port)],
    )
    watched = product(exporter, _exporter_port, protocol = "http", talks = [struct(service = server, protocol = "http", port = _rest, label = "metrics", local = True)])
    return product(server, PORT, protocol = "mysql", talks = talks, items = watched.items, on = on)
