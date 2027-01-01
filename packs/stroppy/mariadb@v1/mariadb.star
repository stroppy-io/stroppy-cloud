# MariaDB: one server, a primary with replicas, or Galera, over the machines
# of a role. The first machine is the primary.
load("@test", "input")
load("stroppy/mysql@v1", "servers_of", mysql_behind = "replicas_behind", mysql_caught_up = "caught_up", mysql_client = "client", mysql_galera = "galera_metrics", mysql_lag = "lag_metrics", mysql_metrics = "metrics", mysql_url = "url")

VERSIONS = ["11.8", "11.4", "10.11"]
# What stroppy calls its queries where they differ from MySQL's.
DIALECT = "mariadb"
fields = struct(version = input.choice("version", VERSIONS, default = "11.4", facet = "system"))
client, url, metrics, lag_metrics, galera_metrics = mysql_client, mysql_url, mysql_metrics, mysql_lag, mysql_galera
caught_up, replicas_behind = mysql_caught_up, mysql_behind

def mariadb(on, key = "mariadb", version = "11.4", replication = "async", settings = {}, clients = 100, data = None, databases = [], iops = 0, queries = 0, log = None):
    """As mysql(...); replication: async, semi_sync (a commit waits for one
    replica) or galera (three machines or more)."""
    if replication not in ["async", "semi_sync", "galera"]:
        fail("MariaDB replicates async, semi_sync or galera, not " + replication)
    return servers_of(on, key, "mariadb:" + version, True, replication, settings, clients, data, databases, 1, iops, queries, log)
