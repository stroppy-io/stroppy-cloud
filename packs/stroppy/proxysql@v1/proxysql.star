# ProxySQL in front of MySQL or MariaDB: it follows the primary by itself.
load("@stand", "service")
load("@test", "pick")
load("stroppy/mysql@v1", "login", "monitor")
load("stroppy/std@v1", "product")

VERSION = "2.7.3"
PORT = 6033
_admin, _rest = 6032, 6070
_conf = "/etc/proxysql.cnf"
_writer, _backup, _reader, _offline = 10, 30, 20, 40

# What the Metrics tab of a run watches on the proxy.
metrics = [
    pick("proxysql_queries", expr = 'sum by (hostgroup, endpoint) (rate(proxysql_connpool_conns_queries_total[1m]))'),
    pick("proxysql_connections", expr = 'sum by (endpoint, status) (proxysql_connpool_conns)'),
    pick("proxysql_clients", name = "proxysql_client_connections_connected"),
    pick("proxysql_ping", expr = 'max by (endpoint) (proxysql_connpool_conns_latency_us)'),
    pick("proxysql_errors", expr = 'sum by (code, address) (rate(mysql_error_total[1m]))'),
]

def _block(name, rows):
    return "%s =\n(\n%s\n)\n" % (name, ",\n".join(["    { " + ", ".join(["%s=%s" % (k, json.encode(row[k])) for k in row]) + " }" for row in rows]))

def _lent(m, target, on):
    """Connections one proxy lends to a server: four per core of its machine,
    as PgBouncer's pool, over all the proxies. More only fight for the same
    cores: a thousand threads spent 45 of 48 on switching and committed a
    fifth of what a few did."""
    peers, proxies = target.service.on(target.on).instances(), on.count if hasattr(on, "count") else 1
    whole = 4 * int((peers[0].machine if peers else m).hardware.cpu)
    whole = 20 if whole < 20 else (256 if whole > 256 else whole)
    return (whole + proxies - 1) // proxies

def _text(m, target, on, clients, split):
    where = {"writer_hostgroup": _writer, "reader_hostgroup": _reader}
    clustered = dict(where, backup_writer_hostgroup = _backup, offline_hostgroup = _offline, active = 1, max_writers = 1, writer_is_also_reader = 1, max_transactions_behind = 100)
    threads, lent = int(m.hardware.cpu), _lent(m, target, on)
    out = [
        'datadir="/var/lib/proxysql"',
        'admin_variables=\n{\n    admin_credentials="admin:admin"\n    mysql_ifaces="127.0.0.1:%d"\n    restapi_enabled=true\n    restapi_port=%d\n}' % (_admin, _rest),
        "\n    ".join([
            "mysql_variables=\n{", 'interfaces="0.0.0.0:%d"' % PORT, "threads=%d" % (threads if threads < 16 else 16), "max_connections=%d" % (2 * clients if clients > 1024 else 2048),
            # A statement a stalled server may have applied is not sent again.
            "query_retries_on_failure=0", "default_query_timeout=36000000", "connect_timeout_server=3000",
            # How long a client waits for a connection, PgBouncer's two minutes, and no idle one is closed.
            "connect_timeout_server_max=120000", "free_connections_pct=100",
            'server_version="%s"' % ("11.4.0-MariaDB" if target.maria else "8.0.36"), 'default_charset="utf8mb4"', "commands_stats=true",
            'monitor_username="%s"' % monitor.user, 'monitor_password="%s"' % monitor.password, "monitor_read_only_interval=1500",
            "monitor_groupreplication_healthcheck_timeout=5000", "monitor_galera_healthcheck_timeout=5000",
        ]) + "\n}",
        _block("mysql_servers", [{"address": ip, "port": target.port, "hostgroup": _writer if n == 0 or target.replication == "galera" else _reader,
                                  "max_connections": lent, "use_ssl": 0 if target.maria else 1} for n, ip in enumerate(target.addresses())]),
        _block("mysql_users", [{"username": login.user, "password": login.password, "default_hostgroup": _writer, "transaction_persistent": 1, "max_connections": 10000, "active": 1}]),
        _block({"group": "mysql_group_replication_hostgroups", "galera": "mysql_galera_hostgroups"}.get(target.replication, "mysql_replication_hostgroups"),
               [clustered if target.replication in ["group", "galera"] else dict(where, check_type = "read_only")]),
    ]
    if split:
        out.append(_block("mysql_query_rules", [
            {"rule_id": 1, "active": 1, "match_digest": "^SELECT .* FOR UPDATE", "destination_hostgroup": _writer, "apply": 1},
            {"rule_id": 2, "active": 1, "match_digest": "^SELECT", "destination_hostgroup": _reader, "apply": 1}]))
    return "\n".join(out)

def proxysql(on, target, key = "proxysql", clients = 100, split = False):
    """target: mysql(...) or mariadb(...). clients: how many connect; they
    share a few connections to a server, each lent for one transaction. split:
    a SELECT outside a
    transaction goes to a replica, which may lag behind."""
    server = service(
        key, on = on, image = "proxysql/proxysql:" + VERSION, ports = [PORT, _rest], restart = "always", after = [one.service for one in target.servers],
        cmd = ["bash", "-ec", 'ulimit -Sn "$(ulimit -Hn)"; exec proxysql -f --idle-threads -D /var/lib/proxysql'],
        files = lambda m: {_conf: _text(m, target, on, clients, split)}, scrape = ":%d/metrics" % _rest,
        # Ready when a statement passes through to the primary.
        ready = ["CMD-SHELL", 'test "$(mysql --skip-ssl --connect-timeout=3 -h127.0.0.1 -P%d -u%s -p%s -D%s -Nse \'SELECT 1\')" = 1' % (
            PORT, login.user, login.password, login.database)],
    )
    talks = [struct(service = one.service, protocol = "mysql", port = target.port, label = None, local = False) for one in target.servers]
    return product(server, PORT, protocol = "mysql", talks = talks, on = on)
