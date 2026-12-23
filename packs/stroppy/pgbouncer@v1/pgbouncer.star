# PgBouncer in front of PostgreSQL: many clients over a few server
# connections, each lent for one transaction.
load("@stand", "service")
load("@test", "pick")
load("stroppy/postgres@v1", "login")
load("stroppy/std@v1", "product")

VERSION = "1.24.1"
PORT = 6432
_exporter_port = 9127

metrics = [
    pick("pgb_waiting", expr = "sum(pgbouncer_pools_client_waiting_connections)"),
    pick("pgb_wait", expr = "sum(rate(pgbouncer_stats_totals_client_wait_seconds_total[1m])) / sum(rate(pgbouncer_stats_totals_sql_transactions_pooled_total[1m]))"),
    pick("pgb_servers", expr = " or ".join([
         'label_replace(sum(pgbouncer_pools_server_active_connections), "connections", "active", "", "")',
         'label_replace(sum(pgbouncer_pools_server_idle_connections), "connections", "idle", "", "")'])),
]

_conf, _users = "/etc/pgbouncer/pgbouncer.ini", "/etc/pgbouncer/userlist.txt"

def _within(value, low, high):
    return low if value < low else (high if value > high else value)

def pool_for(vcpu):
    """Server connections that keep the database's machine busy: four per
    core. More only queue inside the server. vcpu: of env.machine(role), None
    before a launch. The server behind it makes room for as many clients."""
    return _within(4 * int(vcpu or 8), 20, 256)

def _text(m, target, clients, pool):
    peers = target.service.on(target.on).instances()
    size = pool or pool_for((peers[0].machine if peers else m).hardware.cpu)
    host = peers[0].ip if peers else m.ip
    own = {
        "listen_addr": "*", "listen_port": PORT, "auth_type": "scram-sha-256", "auth_file": _users,
        # The console answers the exporter only when it knows who asks.
        "stats_users": login.user, "pool_mode": "transaction",
        "ignore_startup_parameters": "extra_float_digits", "max_client_conn": _within(4 * clients, 1000, 100000),
        # The pool is warm before the measurement and has a little to spare.
        "default_pool_size": size, "min_pool_size": size, "reserve_pool_size": 5, "listen_backlog": 4096, "max_db_connections": size + 5,
        # stroppy's statements are prepared: the pooler carries them between connections.
        "max_prepared_statements": 200,
    }
    return "[databases]\n%s = host=%s port=%d dbname=%s\n\n[pgbouncer]\n" % (login.database, host, target.port, login.database) + "".join(
        ["%s = %s\n" % (name, own[name]) for name in sorted(own)])

def pgbouncer(on, target, key = "pgbouncer", clients = 100, pool = 0):
    """target: what it lends connections to: postgres(...), or a haproxy(...)
    in front of a cluster. clients: how many connect to it. pool: server
    connections, four per core of the target's machine without it; behind a
    proxy the test says it. One process on one core: a load that fills that
    core wants a second pooler."""
    server = service(
        key, on = on, image = "edoburu/pgbouncer:v%s-p1" % VERSION, ports = [PORT], restart = "always", after = [target.service], ulimits = {"nofile": 1048576},
        files = lambda m: {_conf: _text(m, target, clients, pool), _users: '"%s" "%s"\n' % (login.user, login.password)},
        # Ready when a statement passes through to the server.
        ready = ["CMD-SHELL", "PGPASSWORD=%s psql -h 127.0.0.1 -p %d -U %s -d %s -Atc 'SELECT 1'" % (login.password, PORT, login.user, login.database)],
    )
    exporter = service(
        key + "_exporter", on = on, image = "quay.io/prometheuscommunity/pgbouncer-exporter:v0.12.1", ports = [_exporter_port], scrape = ":%d/metrics" % _exporter_port,
        restart = "always", after = [server],
        cmd = ["--pgBouncer.connectionString=postgresql://%s:%s@127.0.0.1:%d/pgbouncer?sslmode=disable" % (login.user, login.password, PORT)],
    )
    watched = product(exporter, _exporter_port, protocol = "http", talks = [struct(service = server, protocol = "postgres", port = PORT, label = "metrics", local = True)])
    return product(server, PORT, protocol = "postgres", items = watched.items, on = on,
                   talks = [struct(service = target.service, protocol = "postgres", port = target.port, label = "server connections", local = False)])
