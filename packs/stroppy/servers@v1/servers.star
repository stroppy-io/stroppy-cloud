# Any database as one server, for a test whose question is the load and not
# the shape of the stand: the test takes SERVERS as the choices of its input.
load("stroppy/cockroach@v1", "cockroach", cockroach_client = "client", cockroach_url = "url")
load("stroppy/mariadb@v1", "mariadb")
load("stroppy/mysql@v1", "mysql", mysql_client = "client", mysql_url = "url")
load("stroppy/orioledb@v1", "DISK_FACTOR", "orioledb")
load("stroppy/pg-noop@v1", "pg_noop", PG_NOOP = "VERSION", pg_noop_url = "url")
load("stroppy/picodata@v1", "picodata", picodata_client = "client", picodata_url = "url")
load("stroppy/std@v1", "database_host")
load("stroppy/postgres@v1", "postgres", postgres_client = "client", postgres_url = "url")
load("stroppy/ydb@v1", "kernel", "ydb", ydb_client = "client", ydb_url = "url")

def _of(name, version, client, url, start, disk = 1.5, least = 20):
    return struct(name = name, version = version, client = client, url = url, start = start, disk = disk, least = least)

def _postgres(version):
    return _of("PostgreSQL", version, postgres_client, postgres_url, lambda on, data, clients, settings: postgres(
        on = on, version = version, data = data, clients = clients, settings = settings))

SERVERS = {
    "postgres-17": _postgres("17"),
    "postgres-18": _postgres("18"),
    "orioledb": _of("OrioleDB", "beta19-pg17", postgres_client, postgres_url, lambda on, data, clients, settings: orioledb(
        on = on, data = data, clients = clients, settings = settings), disk = DISK_FACTOR),
    "mysql": _of("MySQL", "8.4", mysql_client, mysql_url, lambda on, data, clients, settings: mysql(
        on = on, data = data, clients = clients, settings = settings), disk = 2),
    "mariadb": _of("MariaDB", "11.4", mysql_client, mysql_url, lambda on, data, clients, settings: mariadb(
        on = on, data = data, clients = clients, settings = settings), disk = 2),
    "cockroach": _of("CockroachDB", "25.4", cockroach_client, cockroach_url, lambda on, data, clients, settings: cockroach(
        on = on, data = data, settings = settings), disk = 2),
    "picodata": _of("Picodata", "26.2", picodata_client, picodata_url, lambda on, data, clients, settings: picodata(
        on = on, data = data, clients = clients, sql = settings)),
    # Its storage takes a file of 80 GB at the least.
    "ydb": _of("YDB", "26.2", ydb_client, ydb_url, lambda on, data, clients, settings: ydb(
        storage = on, compute = on, data = data), least = 110),
    "pg-noop": _of("pg-noop", PG_NOOP, postgres_client, pg_noop_url, lambda on, data, clients, settings: pg_noop(on = on)),
}

def disk_gb(database, data_gb):
    """The disk one server needs for so much data."""
    chosen = SERVERS[database]
    return data_gb * chosen.disk + chosen.least

def server(database, on, data, clients = 100, settings = {}):
    """One server of SERVERS on `on`, a role of one machine; data: its disk.
    settings: the test's own, in the names of that database."""
    return SERVERS[database].start(on, data, clients, settings)

def server_host(database, on, raised):
    """The kernel of its machine: extra = server_host(...)."""
    if database == "ydb":
        return database_host(on, thp = kernel.thp, sysctl = kernel.sysctl)
    return database_host(on, huge_pages = getattr(raised, "huge_pages", None))
