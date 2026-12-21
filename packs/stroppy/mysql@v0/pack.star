# stroppy/mysql: MySQL and MariaDB as the databases under test, over std.
pack(
    name = "stroppy/mysql",
    version = "0.1.20",
    abi = 1,
    description = "MySQL and MariaDB as the databases under test: plain servers with replicas, Group Replication and Galera behind ProxySQL, MaxScale in front of MariaDB.",
    deps = {"stroppy/std@v0": "0.12.18"},
    exports = ["mysql.star", "mariadb.star"],
    locales = "locales",
)
