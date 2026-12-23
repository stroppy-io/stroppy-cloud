# Any database as one server, for a test whose question is the load and not
# the shape of the stand. The test names its input `database`, takes the
# choices from SERVERS, and adds brought(...) when it offers a database of
# the launch: one that runs elsewhere, or an image.
load("@test", "input")
load("stroppy/cockroach@v1", "cockroach", cockroach_client = "client", cockroach_url = "url")
load("stroppy/external@v1", "external", external_client = "client", external_fields = "fields")
load("stroppy/mariadb@v1", "mariadb")
load("stroppy/mysql@v1", "mysql", mysql_client = "client", mysql_url = "url")
load("stroppy/orioledb@v1", "DISK_FACTOR", "orioledb")
load("stroppy/own-image@v1", "own_image", "own_url", image_fields = "fields")
load("stroppy/pg-noop@v1", "pg_noop", PG_NOOP = "VERSION", pg_noop_url = "url")
load("stroppy/picodata@v1", "picodata", picodata_client = "client", picodata_url = "url")
load("stroppy/std@v1", "database_host", "to")
load("stroppy/protocols@v1", "CLIENTS")
load("stroppy/postgres@v1", "postgres", postgres_client = "client", postgres_url = "url")
load("stroppy/ydb@v1", "kernel", "ydb", ydb_client = "client", ydb_url = "url")

_NAMES = {"postgres": "PostgreSQL", "mysql": "MySQL", "cockroach": "CockroachDB", "picodata": "Picodata", "ydb": "YDB"}

def brought(protocols = ["postgres", "mysql", "cockroach", "picodata", "ydb"]):
    """The fields of a database of the launch's own, shown when `database`
    asks for one. protocols: those the test's load runs on."""
    outside, image = external_fields("root.database == 'external'"), image_fields("root.database == 'own-image'")
    return [
        input.choice("protocol", protocols, default = protocols[0], facet = "system", when = "root.database in ['external', 'own-image']"),
        outside.dsn, outside.drop_tables,
        image.image, image.port, image.user, image.password, image.base, image.env, image.cmd, image.data, image.ready, image.metrics,
    ]

def speaks(databases):
    """CEL for a rule of the test: the database is one of these, or the
    launch's own speaks the protocol of one."""
    return "(root.database in %s || (root.database in ['external', 'own-image'] && root.protocol in %s))" % (databases, databases)

def _of(name, version, client, url, start, disk = 1.5, least = 20):
    return struct(name = name, version = version, client = client, url = url, start = start, disk = disk, least = least)

def _postgres(version):
    return _of("PostgreSQL", version, postgres_client, postgres_url, lambda on, data, clients, settings, queries: postgres(
        on = on, version = version, data = data, clients = clients, settings = settings, queries = queries))

SERVERS = {
    "postgres-17": _postgres("17"),
    "postgres-18": _postgres("18"),
    "orioledb": _of("OrioleDB", "beta19-pg17", postgres_client, postgres_url, lambda on, data, clients, settings, queries: orioledb(
        on = on, data = data, clients = clients, settings = settings, queries = queries), disk = DISK_FACTOR),
    "mysql": _of("MySQL", "8.4", mysql_client, mysql_url, lambda on, data, clients, settings, queries: mysql(
        on = on, data = data, clients = clients, settings = settings, queries = queries), disk = 2),
    "mariadb": _of("MariaDB", "11.4", mysql_client, mysql_url, lambda on, data, clients, settings, queries: mariadb(
        on = on, data = data, clients = clients, settings = settings, queries = queries), disk = 2),
    "cockroach": _of("CockroachDB", "25.4", cockroach_client, cockroach_url, lambda on, data, clients, settings, queries: cockroach(
        on = on, data = data, settings = settings), disk = 2),
    "picodata": _of("Picodata", "26.2", picodata_client, picodata_url, lambda on, data, clients, settings, queries: picodata(
        on = on, data = data, clients = clients, sql = settings)),
    # Its storage takes a file of 80 GB at the least.
    "ydb": _of("YDB", "26.2", ydb_client, ydb_url, lambda on, data, clients, settings, queries: ydb(
        storage = on, compute = on, data = data), least = 110),
    # The launch's own; server(...) and reach(...) read its fields.
    "external": _of("", "", None, None, None),
    "own-image": _of("", "", None, None, None, disk = 2),
    "pg-noop": _of("pg-noop", PG_NOOP, postgres_client, pg_noop_url, lambda on, data, clients, settings, queries: pg_noop(on = on)),
    # stroppy alone: every query is answered by nobody, at once.
    "noop": _of("noop", "", struct(driver = "noop", pool = None, options = {}), lambda host: "noop://localhost", None),
}

def disk_gb(database, data_gb):
    """The disk one server needs for so much data."""
    chosen = SERVERS[database]
    return data_gb * chosen.disk + chosen.least

def machines(i):
    """How many machines the database takes: none when it is not raised."""
    return 0 if i.database in ["external", "noop"] else 1

def server(i, on, runner, data, clients = 100, settings = {}, queries = 0):
    """The database the launch chose, on `on`: a role of machines(i). runner:
    the machine of the load, which watches a database that runs elsewhere.
    data: the disk of `on`. settings: the test's own, in the names of that
    database. queries: analytic ones at once, for a load that is not
    transactions."""
    if i.database == "external":
        return external(runner, i.protocol, i.dsn)
    if i.database == "own-image":
        return own_image(on, i.protocol, i, data = data)
    if i.database == "noop":
        return struct(items = [])
    return SERVERS[i.database].start(on, data, clients, settings, queries)

def talks_to(raised, label):
    """assemble(talks = ...): the load's line to a database of the stand."""
    return [to(raised, label = label)] if hasattr(raised, "service") else []

def reach(i, db):
    """How the load gets to it: struct(url, client). db: st.<role> of it."""
    if i.database == "external":
        return struct(url = i.dsn, client = external_client(i.protocol, i.drop_tables))
    if i.database == "own-image":
        return struct(url = own_url(i.protocol, i, db.first().ip), client = CLIENTS[i.protocol])
    chosen = SERVERS[i.database]
    return struct(url = chosen.url(db.first().ip if machines(i) else ""), client = chosen.client)

def system_of(i):
    """What is under test: test(system = system_of)."""
    if i.database == "external":
        return {_NAMES[i.protocol]: "external"}
    if i.database == "own-image":
        return {_NAMES[i.protocol]: i.image[-64:]}
    return {SERVERS[i.database].name: SERVERS[i.database].version}

def server_host(i, on, raised):
    """The kernel of its machine: extra = server_host(...)."""
    if machines(i) == 0:
        return []
    if i.database == "ydb":
        return database_host(on, thp = kernel.thp, sysctl = kernel.sysctl)
    return database_host(on, huge_pages = getattr(raised, "huge_pages", None))
