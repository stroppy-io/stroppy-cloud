# Apache Ranger: who may run which query. Its admin keeps policies in a
# PostgreSQL on the same machine; an engine downloads them.
load("@stand", "service")
load("stroppy/postgres@v1", "login")
load("stroppy/std@v1", "product", "to")
load("ranger_files.star", "install", "services")

VERSION = "2.9.0"
PORT = 6080
_service = "stroppy_trino"
_password = "rangerR0cks!"

def ranger(on, db, key = "ranger"):
    """on: the machine `db` runs on (its image asks for the database there)."""
    server = service(
        key, on = on, image = "apache/ranger:" + VERSION, ports = [PORT], after = [db.service], restart = "always",
        env = {"POSTGRES_PASSWORD": login.password, "RANGER_DB_USER": "rangeradmin", "RANGER_DB_PASSWORD": _password},
        files = {"/home/ranger/scripts/ranger-admin-install.properties": install, "/home/ranger/scripts/create-ranger-services.py": services},
        scrape = ":%d/service/metrics/prometheus" % PORT,
        # Ready once the engine's service exists, not when the web server answers.
        ready = ["curl", "-fso", "/dev/null", "--user", "admin:" + _password,
                 "http://127.0.0.1:%d/service/public/v2/api/service/name/%s" % (PORT, _service)],
    )
    return product(server, PORT, protocol = "http", on = on, talks = [to(db, label = "policies", local = True)])

def _xml(values):
    return "\n".join(["<configuration>"] + ["  <property><name>%s</name><value>%s</value></property>" % kv for kv in values.items()] + ["</configuration>", ""])

def trino_plugin(ip):
    """The files that make a Trino node check its queries here."""
    return {
        "/etc/trino/access-control.properties": "access-control.name=ranger\nranger.service.name=%s\n" % _service +
                                                "ranger.plugin.config.resource=/etc/trino/ranger-trino-security.xml,/etc/trino/ranger-trino-audit.xml\n",
        "/etc/trino/ranger-trino-security.xml": _xml({
            "ranger.plugin.trino.service.name": _service, "ranger.plugin.trino.policy.rest.url": "http://%s:%d" % (ip, PORT),
            "ranger.plugin.trino.policy.source.impl": "org.apache.ranger.admin.client.RangerAdminRESTClient",
            "ranger.plugin.trino.policy.rest.client.username": "admin", "ranger.plugin.trino.policy.rest.client.password": _password,
            "ranger.plugin.trino.policy.pollIntervalMs": "30000", "ranger.plugin.trino.policy.cache.dir": "/tmp/ranger-cache"}),
        "/etc/trino/ranger-trino-audit.xml": _xml({"xasecure.audit.is.enabled": "false"}),
    }
