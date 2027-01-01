# Apache Ranger: who may do what with the tables. Its admin keeps policies in
# a PostgreSQL; a product downloads those of its service.
load("@stand", "service")
load("@test", "pick")
load("stroppy/postgres@v1", "login")
load("stroppy/std@v1", "product", "to")
load("ranger_files.star", "everything", "install", "services")

VERSION = "2.9.0"
PORT = 6080
_admin = "admin"
_password = "rangerR0cks!"

# What the Metrics tab of a run watches on it.
metrics = [
    pick("ranger_requests", expr = "sum(ranger_web_container_active_connections_count)"),
    pick("ranger_threads", expr = "sum(ranger_web_container_active_worker_threads_count)"),
    pick("ranger_memory", expr = "sum(ranger_jvm_memory_current)"),
]

def ranger(on, db, kind, user, key = "ranger"):
    """on: one machine. db: a postgres on it, or a proxy to one: the image asks
    for the database at its own address.
    kind: whose rights it keeps, one of its service types. user: the one who
    may do everything there."""
    name = "stroppy_" + kind
    server = service(
        key, on = on, image = "apache/ranger:" + VERSION, ports = [PORT], after = [db.service], restart = "always",
        env = {"POSTGRES_PASSWORD": login.password, "RANGER_DB_USER": "rangeradmin", "RANGER_DB_PASSWORD": _password},
        files = {"/home/ranger/scripts/ranger-admin-install.properties": install.replace("db_host=127.0.0.1", "db_host=127.0.0.1:%d" % db.port), "/home/ranger/scripts/create-ranger-services.py": services % json.encode([name, kind, user, everything])},
        scrape = ":%d/service/metrics/prometheus" % PORT,
        # Ready once the user has its rights, not when the web server answers.
        ready = ["curl", "-fso", "/dev/null", "--user", _admin + ":" + _password,
                 "http://127.0.0.1:%d/service/public/v2/api/service/%s/policy/%s" % (PORT, name, everything)],
    )
    return product(server, PORT, protocol = "http", on = on, talks = [to(db, label = "policies", local = True)],
                   service_name = name, login = struct(user = _admin, password = _password))
