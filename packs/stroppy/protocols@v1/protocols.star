# A database that is not one of the packages is known by the protocol it
# answers: how stroppy speaks it, how an address is spelled, what reads its
# metrics.
load("stroppy/cockroach@v1", cockroach_client = "client")
load("stroppy/mysql@v1", mysql_client = "client", mysql_exporter = "exporter_of")
load("stroppy/picodata@v1", picodata_client = "client")
load("stroppy/postgres@v1", postgres_client = "client", postgres_exporter = "exporter_of")
load("stroppy/ydb@v1", ydb_client = "client")

CLIENTS = {
    "postgres": postgres_client,
    "mysql": mysql_client,
    "cockroach": cockroach_client,
    "picodata": picodata_client,
    "ydb": ydb_client,
}

# What a run is called in the list and on the rating.
NAMES = {"postgres": "PostgreSQL", "mysql": "MySQL", "cockroach": "CockroachDB", "picodata": "Picodata", "ydb": "YDB"}

def address(protocol, host, port, user, password, database):
    """The address stroppy takes, spelled the protocol's way."""
    who = user + (":" + password if password else "")
    if protocol == "mysql":
        return "%s@tcp(%s:%d)/%s?interpolateParams=true" % (who, host, port, database)
    if protocol == "ydb":
        return "grpc://%s:%d/%s" % (host, port, database.removeprefix("/"))
    if protocol == "picodata":
        return "postgres://%s@%s:%d?sslmode=disable" % (who, host, port)
    return "postgresql://%s@%s:%d/%s?sslmode=disable" % (who, host, port, database)

def exporter(protocol, key, on, url, server = None, port = None):
    """What reads the metrics of PostgreSQL and MySQL at `url`; nothing for
    the other protocols. server: the database, when it is on the stand."""
    if protocol == "postgres":
        return postgres_exporter(key, on, server, url, port = port)
    if protocol == "mysql":
        # user[:password]@tcp(host:port)/database, as stroppy takes it.
        who, found, rest = url.partition("@tcp(")
        user, _, password = who.partition(":")
        return mysql_exporter(key, on, server, rest.partition(")")[0], user, password, port = port) if found else []
    return []
