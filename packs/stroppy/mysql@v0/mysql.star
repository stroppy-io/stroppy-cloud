# MySQL as the database under test, and the family's pieces MariaDB shares:
# the server container, streaming replicas, the InnoDB profile, the
# exporter, ProxySQL and the group start script. Plain Starlark over @test
# and @stand.

load("@stand", "disk", "host", "link", "role", "service")
load("@test", "input", "rule", "pick")
load("cluster_scripts.star", "mariadb_galera_start", "mysql_group_start")
load("stroppy/std@v0/machines.star", "machines")

# doc: hub.docker.com/_/mysql, hub.docker.com/_/mariadb — env, conf.d,
# docker-entrypoint-initdb.d
versions = ["8.4", "8.0"]
images = {"8.4": "mysql:8.4", "8.0": "mysql:8.0"}
exporter_image = "prom/mysqld-exporter:v0.19.0"
proxysql_image = "proxysql/proxysql:2.7.3"
maxscale_image = "mariadb/maxscale:24.02.9"

# The root user and the database every stand is created with, and the
# exporter's user. A stand is throwaway: nothing here is a secret.
login = struct(user = "root", password = "stroppy_mysql", database = "stroppy")
exporter = struct(user = "exporter", password = "stroppy_exporter")
recovery = struct(user = "stroppy_recovery", password = "stroppy_recovery")

# Paths inside the containers, and the port of every service.
conf_path = "/etc/mysql/conf.d/zz-stroppy.cnf"
init_path = "/docker-entrypoint-initdb.d/10-stroppy.sql"
data_inner = "/var/lib/mysql"
proxysql_path = "/etc/proxysql.cnf"
proxy_health_path = "/etc/stroppy/proxy-health.sh"
cluster_start_path = "/usr/local/bin/stroppy-cluster-start.sh"

port = 3306
group_port = 33061
proxysql_port = 6033
proxysql_admin_port = 6032
proxysql_restapi_port = 6070
exporter_port = 9104
galera_ports = [4567, 4568, 4444]

# The open files of a database container: connections, tables and sockets.
nofile = 1048576

# ProxySQL's hostgroups: the writer, the backup writers, the readers, the
# offline members.
writer_hostgroup, backup_hostgroup, reader_hostgroup, offline_hostgroup = 10, 30, 20, 40

# The scripts the engine runs; a workload refuses the others.
scripts = [
    "tpcc/tx",
    "tpcc/procs",
    "tpcb/tx",
    "tpcb/procs",
    "tpch/tx",
    "tpcds",
    "simple",
    "execute_sql",
    "baseline",
    "banking",
]

# -- Inputs: the old launch form's names --
version = input.choice("version", versions, default = "8.4")
replicas = input.int("replicas", min = 0, max = 8, default = 0)
replication = input.choice("replication", ["async", "semi_sync", "group"], default = "async")
single_primary = input.bool("single_primary", default = True)
semi_sync_wait_for_slave_count = input.int("semi_sync_wait_for_slave_count", min = 1, max = 8, default = 1)
buffer_pool = input.choice("buffer_pool", ["auto", "fixed", "stock"], default = "auto")
buffer_pool_mb = input.int("buffer_pool_mb", min = 128, max = 4194304, default = 4096)
proxysql = input.int("proxysql", min = 0, max = 2, default = 0)
tuning = input.choice("tuning", ["auto", "stock"], default = "auto")
init_sql = input.string("init_sql", default = "", max_len = 65536)

inputs = [
    version,
    replicas,
    replication,
    single_primary,
    semi_sync_wait_for_slave_count,
    buffer_pool,
    buffer_pool_mb,
    proxysql,
    init_sql,
    tuning,
] + machines.inputs(["db", "db_replica", "proxy"], disks = ["db", "db_replica"])

# -- Arithmetic of the auto profile (docs/tuning/mysql.md) --
def _max(a, b):
    return a if a > b else b

def _min(a, b):
    return a if a < b else b

def clamp(v, lo, hi):
    return _max(lo, _min(v, hi))

def ceil_to(v, step):
    return -(-v // step) * step

def share(total, fraction):
    return int(total * fraction)

def auto_tuning(i):
    # Stock tuning is the server's own; auto and a fixed pool are the profile's.
    return i.tuning == "auto" and i.buffer_pool != "stock"

def on_off(enabled):
    return "ON" if enabled else "OFF"

# Yandex disk and VM write limits, in IOPS and MB/s. Other providers keep
# server defaults when no compatible performance model is available.
_disk_limits = {
    "network-ssd": (32, 1000, 15, 40000, 450, 3500, 45),
    "network-ssd-nonreplicated": (93, 5600, 82, 75000, 1024, 10000, 100),
    "network-ssd-io-m3": (93, 5600, 82, 40000, 1024, 10000, 100),
    "network-hdd": (256, 300, 30, 11000, 240, 3500, 45),
}

def write_limits(m, env):
    disk_type = env.disk_classes.get("ssd", "network-ssd")
    if env.provider != "yandex" or disk_type not in _disk_limits:
        return 0, 0
    unit, iops, mbps, max_iops, max_mbps, vm_iops, vm_mbps = _disk_limits[disk_type]
    units = ceil_to(int(m.disk("data").gb), unit) // unit
    return _min(_min(iops * units, max_iops), vm_iops * m.hardware.cpu), _min(_min(mbps * units, max_mbps), vm_mbps * m.hardware.cpu)

def connection_limit(workload, cpu, maria):
    peak = _max(workload.vus, getattr(workload, "load_workers", 0))
    connections = _min(peak, 8 * cpu) if cpu > 0 else peak
    return _max(300 if maria else 500, ceil_to(connections * 3, 2) // 2 + (64 if maria else 100))

# -- The InnoDB profile of one server --
# innodb_settings is the auto profile of one server (docs/tuning/innodb.md):
# the buffer pool at 70% of RAM or the size given, the redo log a quarter of
# the pool within the disk, the I/O capacity from the disk's own, and the
# connection limit from the workload.
# doc: dev.mysql.com/doc/refman/8.4/en/innodb-parameters.html
def innodb_settings(m, i, env, workload, primary_cpu, maria):
    out = {}
    if not auto_tuning(i):
        return out

    ram = int(m.hardware.ram_gb * 1024)
    cpu = m.hardware.cpu
    data_gb = int(m.disk("data").gb)
    mode = i.replication

    # Memory: 70% of RAM, or the fixed size; the pool splits into instances
    # of 128 MB each so it can resize.
    pool = 0
    auto = False
    if i.buffer_pool == "fixed":
        pool = i.buffer_pool_mb
    elif ram > 0:
        pool, auto = share(ram, 0.7), True
    if pool > 0:
        if not maria and cpu > 0:
            instances = 1 if pool <= 1024 else _max(1, _min(clamp((cpu + 1) // 2, 2, 16), pool // 1024))
            if auto:
                pool -= pool % (128 * instances)
            out["innodb_buffer_pool_instances"] = instances
            out["innodb_page_cleaners"] = instances
        out["innodb_buffer_pool_size"] = "%dM" % pool
        if pool > 0:
            redo = clamp(pool // 4, 2048, 16384 if maria else 32768)
            if data_gb > 0:
                redo = _max(8, _min(redo, data_gb * 1024 // 10))
            out["innodb_log_file_size" if maria else "innodb_redo_log_capacity"] = "%dM" % redo

    # I/O: half of sustained write IOPS or two fifths of throughput in
    # 16 KB pages, whichever is less; the maximum uses the disk's full IOPS.
    iops, mbps = write_limits(m, env)
    if iops > 0 and mbps > 0:
        pages = mbps * 1024 / 16
        out["innodb_io_capacity"] = _max(100, int(_min(0.5 * iops, 0.4 * pages)) // 100 * 100)
        out["innodb_io_capacity_max"] = _max(out["innodb_io_capacity"], _max(100, int(_min(iops, 0.7 * pages)) // 100 * 100))

    out["innodb_log_buffer_size"] = "64M"
    out["max_connections"] = connection_limit(workload, primary_cpu, maria)
    out["skip_name_resolve"] = "ON"
    out["binlog_expire_logs_seconds"] = 86400

    if maria:
        out["sync_binlog"] = 1
        if mode == "semi_sync":
            out["rpl_semi_sync_master_wait_point"] = "AFTER_SYNC"
        elif mode == "galera":
            out["wsrep_slave_threads"] = clamp(cpu, 1, 64)
            cache_mb = data_gb * 1024 // 20
            gcache = "%dM" % _max(128, cache_mb) if data_gb > 0 and cache_mb < 2048 else "2G"
            out["wsrep_provider_options"] = ('"gcache.size=%s; gcs.fc_limit=128; gcs.fc_factor=0.8; gcs.fc_single_primary=yes; ' +
                                             'evs.suspect_timeout=PT10S; evs.inactive_timeout=PT30S; evs.install_timeout=PT15S"') % gcache
        return out

    if cpu > 0:
        out["innodb_purge_threads"] = 4 if cpu >= 8 else _max(1, cpu // 2)
    out["innodb_adaptive_hash_index"] = "OFF"
    out["innodb_change_buffering"] = "none"
    out["innodb_use_fdatasync"] = "ON"
    out["innodb_flush_neighbors"] = 0
    out["open_files_limit"] = _min(nofile, _max(65535, 10 + out["max_connections"] + 2 * 4000))
    if mode == "semi_sync":
        out["rpl_semi_sync_source_wait_point"] = "AFTER_SYNC"
    elif mode == "group":
        out["group_replication_consistency"] = "BEFORE"
        out["group_replication_exit_state_action"] = "READ_ONLY"
    return out

# -- The files of a server --
# my_conf_text is the [mysqld] file: the image's defaults as the old stand
# wrote them, then the profile's values over them, then the topology's.
def my_conf_text(m, i, index, settings, peers, run_id):
    is80 = i.version == "8.0"
    lines = {
        "innodb_buffer_pool_size": "128M",
        "innodb_redo_log_capacity": "100M",
        "innodb_log_buffer_size": "16M" if is80 else "64M",
        "innodb_flush_log_at_trx_commit": "1",
        "innodb_flush_method": "O_DIRECT",
        "innodb_io_capacity": 200 if is80 else 10000,
        "innodb_io_capacity_max": 2000 if is80 else 20000,
        "innodb_read_io_threads": "4",
        "innodb_write_io_threads": "4",
        "innodb_thread_concurrency": "0",
        "innodb_lock_wait_timeout": "50",
        "innodb_doublewrite": "ON",
        "innodb_file_per_table": "ON",
        "innodb_dedicated_server": "OFF",
        "innodb_adaptive_hash_index": on_off(is80),
        "innodb_change_buffering": "all" if is80 else "none",
        "innodb_use_fdatasync": on_off(not is80),
        "innodb_flush_neighbors": "0",
        "binlog_expire_logs_seconds": 2592000,
        "max_connections": 151,
        "skip_name_resolve": "OFF",
        "open_files_limit": 5000,
    }
    lines.update(settings)
    text = "# MySQL %s - the package's [mysqld] settings.\n[mysqld]\n\n# InnoDB\n" % i.version
    text += "innodb_buffer_pool_size = %s\n" % lines["innodb_buffer_pool_size"]
    for key in ["innodb_buffer_pool_instances", "innodb_page_cleaners", "innodb_purge_threads"]:
        if key in lines:
            text += "%s = %s\n" % (key, lines[key])
    for key in [
        "innodb_redo_log_capacity",
        "innodb_log_buffer_size",
        "innodb_flush_log_at_trx_commit",
        "innodb_flush_method",
        "innodb_io_capacity",
        "innodb_io_capacity_max",
        "innodb_read_io_threads",
        "innodb_write_io_threads",
        "innodb_thread_concurrency",
        "innodb_lock_wait_timeout",
        "innodb_doublewrite",
        "innodb_file_per_table",
        "innodb_dedicated_server",
        "innodb_adaptive_hash_index",
        "innodb_change_buffering",
        "innodb_use_fdatasync",
        "innodb_flush_neighbors",
    ]:
        text += "%s = %s\n" % (key, lines[key])
    text += "\n# Binary log and GTID\nlog_bin = binlog\nbinlog_format = ROW\nbinlog_row_image = full\nsync_binlog = 1\n"
    text += "binlog_expire_logs_seconds = %s\ngtid_mode = ON\nenforce_gtid_consistency = ON\nlog_replica_updates = ON\n" % lines["binlog_expire_logs_seconds"]
    text += cluster_lines(m, index)
    if is80:
        text += "transaction_write_set_extraction = XXHASH64\nbinlog_transaction_dependency_tracking = WRITESET\n"
    text += "\n# Replication\nreplica_parallel_workers = 4\nreplica_preserve_commit_order = ON\n"
    if is80:
        text += "replica_parallel_type = LOGICAL_CLOCK\n"
    text += "read_only = %s\nsuper_read_only = OFF\n" % on_off(index > 1 and i.replication != "group")
    text += semisync_lines(i, index == 1, settings)
    if i.replication == "group":
        text += group_conf_lines(m, peers, i.single_primary, settings, run_id)
    text += "\n# Connections\nbind_address = 0.0.0.0\nport = %d\nmax_connections = %s\nskip_name_resolve = %s\n" % (
        port,
        lines["max_connections"],
        lines["skip_name_resolve"],
    )
    text += "max_connect_errors = 100\nthread_cache_size = 9\nwait_timeout = 28800\ninteractive_timeout = 28800\nmax_allowed_packet = 64M\n"
    text += "\n# Tables and caches\ntable_open_cache = 4000\ntable_definition_cache = 2000\ntmp_table_size = 16M\nmax_heap_table_size = 16M\n"
    text += "open_files_limit = %s\n" % lines["open_files_limit"]
    text += "\n# SQL\nsql_mode = ONLY_FULL_GROUP_BY,STRICT_TRANS_TABLES,NO_ZERO_IN_DATE,NO_ZERO_DATE,ERROR_FOR_DIVISION_BY_ZERO,NO_ENGINE_SUBSTITUTION\n"
    text += "character_set_server = utf8mb4\ncollation_server = utf8mb4_0900_ai_ci\ndefault_time_zone = +00:00\nlower_case_table_names = 0\n"
    text += "transaction_isolation = REPEATABLE-READ\n"
    if is80:
        text += "default_authentication_plugin = caching_sha2_password\n"
    else:
        text += "authentication_policy = *,,\nmysql_native_password = OFF\n"
    text += "\n# Performance schema\nperformance_schema = ON\nperformance_schema_max_digest_length = 1024\n"
    text += "\n# Logging\ngeneral_log = OFF\nslow_query_log = OFF\nlong_query_time = 10\nlog_slow_extra = OFF\nlog_error_verbosity = 2\n"
    if i.replication == "group":
        text += "\nloose-group_replication_communication_stack = XCOM\nloose-group_replication_ssl_mode = REQUIRED\n"
        text += "loose-group_replication_recovery_use_ssl = ON\nloose-group_replication_ip_allowlist = %s\n" % ",".join(peers)
        text += "sql_generate_invisible_primary_key = ON\n"
    if i.replication == "semi_sync" and index == 1:
        text += "\nloose-rpl_semi_sync_source_wait_for_replica_count = %d\n" % i.semi_sync_wait_for_slave_count
    return text

# semisync_lines loads the plugin of the role under semi-synchronous
# replication; the primary waits for the acks at commit.
def semisync_lines(i, primary, settings):
    if i.replication != "semi_sync":
        return ""
    if primary:
        return ("plugin_load_add = semisync_source.so\nloose-rpl_semi_sync_source_enabled = ON\nloose-rpl_semi_sync_source_timeout = 10000\n" +
                "loose-rpl_semi_sync_source_wait_point = %s\n" % settings.get("rpl_semi_sync_source_wait_point", "AFTER_SYNC"))
    return "plugin_load_add = semisync_replica.so\nloose-rpl_semi_sync_replica_enabled = ON\n"

# cluster_lines name the server: its id in the topology and the address it
# reports to its source or its group.
def cluster_lines(m, index):
    return "server_id = %d\nreport_host = %s\n" % (index, m.ip)

def init_sql_text(i, maria):
    text = ("CREATE USER IF NOT EXISTS '%s'@'%%' IDENTIFIED BY '%s';\n" % (exporter.user, exporter.password) +
            "GRANT PROCESS, REPLICATION CLIENT, SELECT ON *.* TO '%s'@'%%';\n" % exporter.user +
            "GRANT %s ON *.* TO '%s'@'%%';\n" % ("SLAVE MONITOR, REPLICATION MASTER ADMIN" if maria else "REPLICATION SLAVE", exporter.user) +
            "FLUSH PRIVILEGES;\n")
    if i.init_sql:
        text += i.init_sql.strip() + "\n"
    return text

# replica_sql_text points a fresh replica at the primary; GTID positioning
# replays everything the primary did, the database included. super_read_only
# is persisted so the image's init server is not bound by it.
def replica_sql_text(i, primary_ip, maria):
    if maria:
        return ("CHANGE MASTER TO MASTER_HOST='%s', MASTER_PORT=%d, MASTER_USER='%s', MASTER_PASSWORD='%s', MASTER_USE_GTID=slave_pos;\n" +
                "START SLAVE;\nSET GLOBAL read_only = ON;\n") % (primary_ip, port, login.user, login.password)
    text = ("CHANGE REPLICATION SOURCE TO SOURCE_HOST='%s', SOURCE_PORT=%d, SOURCE_USER='%s', SOURCE_PASSWORD='%s', " +
            "SOURCE_AUTO_POSITION=1, GET_SOURCE_PUBLIC_KEY=1;\nSTART REPLICA;\nSET GLOBAL read_only = ON;\n") % (primary_ip, port, login.user, login.password)
    return text + ("SET PERSIST super_read_only = ON;\n" if auto_tuning(i) else "")

# server_ready is the primary's readiness; under semi-sync its plugin must
# be on. MySQL and MariaDB name the plugin's variables differently.
def server_ready(i, maria):
    check = "%s %s -e 'SELECT 1'" % (_client(maria), _login())
    if i.replication == "semi_sync":
        enabled = "rpl_semi_sync_master_enabled" if maria else "rpl_semi_sync_source_enabled"
        check = 'test "$(%s %s -Nse \'SELECT @@GLOBAL.%s\')" = 1' % (_client(maria), _login(), enabled)
    return ["CMD-SHELL", check]

# _client and _login are how a container's check reaches its own server as
# root.
def _client(maria):
    return "mariadb" if maria else "mysql"

def _login():
    return "-h127.0.0.1 -uroot -p%s" % login.password

# _schema_arrived tells that the primary's database was replayed.
def _schema_arrived():
    return "EXISTS(SELECT 1 FROM information_schema.SCHEMATA WHERE SCHEMA_NAME='%s')" % login.database

# _semi_sync_ack tells that the replica has sent an acknowledgement to its
# primary. MariaDB has the plugin built in (10.3.3+), keeps no performance
# schema here and spells the status variable its own way.
def _semi_sync_ack():
    return ("EXISTS(SELECT 1 FROM information_schema.GLOBAL_STATUS WHERE VARIABLE_NAME='RPL_SEMI_SYNC_SLAVE_STATUS' AND " +
            "VARIABLE_VALUE='ON')")

# replica_ready waits for both the receiver and the applier and for the
# primary's database to arrive; under semi-sync for the ack too. MariaDB
# runs without the performance schema: its threads are read from SHOW SLAVE
# STATUS.
def replica_ready(i, maria):
    semi_sync = i.replication == "semi_sync"
    client, login_ = _client(maria), _login()
    if maria:
        status = 'status="$(%s %s -e \'SHOW SLAVE STATUS\\G\')"' % (client, login_)
        check = (status + " && echo \"$status\" | grep -q 'Slave_IO_Running: Yes'" +
                 " && echo \"$status\" | grep -q 'Slave_SQL_Running: Yes'")
        check += ' && [ "$(%s %s -Nse "SELECT %s")" = 1 ]' % (client, login_, _schema_arrived())
        if semi_sync:
            # MariaDB has the plugin built in (10.3.3+) and reports the ack
            # as a status variable, not a system one.
            check += ' && [ "$(%s %s -Nse "SELECT %s")" = 1 ]' % (client, login_, _semi_sync_ack())

        return ["CMD-SHELL", check]

    query = ("SELECT @@GLOBAL.read_only = 1 AND " +
             "EXISTS(SELECT 1 FROM performance_schema.replication_connection_status WHERE CHANNEL_NAME='' AND SERVICE_STATE='ON') AND " +
             "EXISTS(SELECT 1 FROM performance_schema.replication_applier_status WHERE CHANNEL_NAME='' AND SERVICE_STATE='ON') AND " +
             _schema_arrived())
    if semi_sync:
        query += (" AND @@GLOBAL.rpl_semi_sync_replica_enabled = 1 AND " +
                  "EXISTS(SELECT 1 FROM performance_schema.global_status WHERE VARIABLE_NAME='Rpl_semi_sync_replica_status' AND VARIABLE_VALUE='ON')")
    return ["CMD-SHELL", 'test "$(%s %s -Nse "%s")" = 1' % (client, login_, query)]

def server_env(primary):
    env = {
        "MYSQL_ROOT_PASSWORD": login.password,
        "MYSQL_ROOT_HOST": "%",
        "MARIADB_ROOT_PASSWORD": login.password,
        "MARIADB_ROOT_HOST": "%",
    }
    if primary:
        env.update({"MYSQL_DATABASE": login.database, "MARIADB_DATABASE": login.database})
    return env

def exporter_cmd(group):
    cmd = ["--mysqld.address=127.0.0.1:%d" % port, "--mysqld.username=%s" % exporter.user, "--web.listen-address=:%d" % exporter_port]
    for collector in [
        "auto_increment.columns",
        "binlog_size",
        "engine_innodb_status",
        "global_status",
        "global_variables",
        "slave_status",
        "slave_hosts",
        "info_schema.clientstats",
        "info_schema.innodb_cmp",
        "info_schema.innodb_cmpmem",
        "info_schema.innodb_metrics",
        "info_schema.innodb_tablespaces",
        "info_schema.processlist",
        "info_schema.query_response_time",
        "info_schema.replica_host",
        "info_schema.schemastats",
        "info_schema.tables",
        "info_schema.tablestats",
        "info_schema.userstats",
        "mysql.user",
        "sys.user_summary",
        "perf_schema.eventsstatements",
        "perf_schema.eventsstatementssum",
        "perf_schema.eventswaits",
        "perf_schema.file_events",
        "perf_schema.file_instances",
        "perf_schema.indexiowaits",
        "perf_schema.memory_events",
        "perf_schema.replication_applier_status_by_worker",
        "perf_schema.tableiowaits",
        "perf_schema.tablelocks",
    ]:
        cmd.append("--collect." + collector)
    if group:
        cmd += ["--collect.perf_schema.replication_group_members", "--collect.perf_schema.replication_group_member_stats"]
    return cmd

def exporter_service(key, where, server, group):
    return service(
        key,
        on = where,
        image = exporter_image,
        ports = [exporter_port],
        scrape = "/metrics",
        env = {"MYSQLD_EXPORTER_PASSWORD": exporter.password},
        cmd = exporter_cmd(group),
        restart = "always",
        after = [server],
    )

def member_ips(services, selectors):
    return [inst.ip for server, where in zip(services, selectors) for inst in server.on(where).instances()]

def primary_cpus(services, selectors):
    cpu = 0
    for server, where in zip(services, selectors):
        for instance in server.on(where).instances():
            cpu += instance.machine.hardware.cpu
    return cpu

def uses_io_uring(i, maria):
    return maria and i.tuning == "auto" and i.buffer_pool != "stock"

def limits(i, maria):
    limits = {"nofile": nofile} if i.tuning == "auto" else {}
    if uses_io_uring(i, maria):
        limits["memlock"] = -1
    return limits

# -- The plain topologies: a primary and streaming replicas --
def plain_services(i, env, workload, db, db_replica, maria, image, conf_text, init):
    seed = db.first()

    def conf(m, index, cpu):
        return conf_text(m, i, index, innodb_settings(m, i, env, workload, cpu, maria), [], "")

    primary = service(
        "server",
        on = seed,
        image = image,
        ports = [port],
        env = server_env(True),
        mounts = {data_inner: "data/mysql"},
        restart = "always",
        ulimits = limits(i, maria),
        security_opt = ["seccomp=unconfined"] if uses_io_uring(i, maria) else [],
        files = lambda m: {conf_path: conf(m, 1, m.hardware.cpu), init_path: init},
        ready = server_ready(i, maria),
    )

    def stream(where, index):
        def files(m):
            # A preview before the machines are bound has no primary yet: the
            # replica then takes its own machine for the source's size and
            # address.
            sources = primary.on(seed).instances()
            source = sources[0].machine if sources else m
            source_ip = sources[0].ip if sources else m.ip
            return {conf_path: conf(m, index, source.hardware.cpu), init_path: replica_sql_text(i, source_ip, maria)}

        return service(
            "replica_%d" % index,
            on = where,
            image = image,
            ports = [port],
            env = server_env(False),
            mounts = {data_inner: "data/mysql"},
            restart = "always",
            after = [primary],
            ulimits = limits(i, maria),
            security_opt = ["seccomp=unconfined"] if uses_io_uring(i, maria) else [],
            files = files,
            ready = replica_ready(i, maria),
        )

    members, selectors = [primary], [seed]
    out = [primary, exporter_service("exporter", seed, primary, False)]
    for offset in range(i.replicas):
        where, index = db_replica.at(offset), offset + 2
        replica = stream(where, index)
        members.append(replica)
        selectors.append(where)
        out += [replica, exporter_service("exporter_%d" % index, where, replica, False), link(replica, primary)]
    return out, members, selectors

# -- ProxySQL in front --
# proxysql_conf is the proxy's file: the primary in the writer hostgroup and
# the replicas in the reader hostgroup; under auto tuning one thread per
# core, connections for twice the workload's peak, and no retry of a
# statement a stalled backend may have applied.
def proxysql_conf(i, workload, addresses, cpu, primary_cpu, maria):
    servers = []
    for index, address in enumerate(addresses):
        hostgroup = writer_hostgroup if index == 0 or i.replication == "galera" else reader_hostgroup
        limit = connection_limit(workload, primary_cpu, maria) - 50 if auto_tuning(i) else 1000
        servers.append('    { address="%s", port=%d, hostgroup=%d, weight=1, max_connections=%d, use_ssl=%d }' % (address, port, hostgroup, limit, 0 if maria else 1))
    threads = clamp(cpu, 1, 16) if auto_tuning(i) and cpu > 0 else 4
    max_connections = _max(2048, 2 * workload.vus) if auto_tuning(i) else 2048
    group_auto = i.replication == "group" and auto_tuning(i)
    galera_auto = i.replication == "galera" and auto_tuning(i)
    hostgroups = ""
    rules = """mysql_query_rules =
(
    { rule_id=1, active=1, match_digest="^SELECT .* FOR UPDATE", destination_hostgroup=%d, apply=1 },
    { rule_id=2, active=1, match_digest="^SELECT", destination_hostgroup=%d, apply=1 }
)
""" % (writer_hostgroup, reader_hostgroup)
    if i.replication in ["group", "galera"]:
        topology = "group_replication" if i.replication == "group" else "galera"
        hostgroups = """mysql_%s_hostgroups =
(
    { writer_hostgroup=%d, backup_writer_hostgroup=%d, reader_hostgroup=%d, offline_hostgroup=%d, active=1, max_writers=1, writer_is_also_reader=1, max_transactions_behind=100 }
)
""" % (topology, writer_hostgroup, backup_hostgroup, reader_hostgroup, offline_hostgroup)
        if i.replication == "galera":
            rules = ""
    else:
        hostgroups = """mysql_replication_hostgroups =
(
    { writer_hostgroup=%d, reader_hostgroup=%d, check_type="read_only" }
)
""" % (writer_hostgroup, reader_hostgroup)
    return """# ProxySQL - the package's proxy.
# Only parsed on a clean datadir or with --initial.
datadir="/var/lib/proxysql"
errorlog="/var/lib/proxysql/proxysql.log"

admin_variables=
{
    admin_credentials="admin:admin"
    mysql_ifaces="127.0.0.1:%d"
    restapi_enabled=true
    restapi_port=%d
}

mysql_variables=
{
    interfaces="0.0.0.0:%d"
    threads=%d
    max_connections=%d
    stacksize=1048576
    poll_timeout=2000
    default_query_delay=0
    default_query_timeout=36000000
    connect_timeout_server=3000
    query_retries_on_failure=%d
    server_version="%s"
    default_schema="information_schema"
    default_charset="utf8mb4"
    default_collation_connection="utf8mb4_general_ci"
    sessions_sort=true
    commands_stats=true
    monitor_username="%s"
    monitor_password="%s"
    monitor_history=600000
    monitor_connect_interval=60000
    monitor_ping_interval=10000
    monitor_read_only_interval=1500
    monitor_read_only_timeout=500
    monitor_groupreplication_healthcheck_timeout=%d
    monitor_groupreplication_healthcheck_max_timeout_count=%d
    monitor_galera_healthcheck_timeout=%d
    monitor_galera_healthcheck_max_timeout_count=%d
    ping_interval_server_msec=120000
    ping_timeout_server=500
}

mysql_servers =
(
%s
)

mysql_users =
(
    { username="%s", password="%s", default_hostgroup=%d, transaction_persistent=1, max_connections=10000, active=1 }
)

%s
%s
""" % (
        proxysql_admin_port,
        proxysql_restapi_port,
        proxysql_port,
        threads,
        max_connections,
        0 if auto_tuning(i) else 1,
        i.version + ".0-MariaDB" if maria else "8.0.36",
        exporter.user,
        exporter.password,
        5000 if group_auto else 800,
        10 if group_auto else 3,
        5000 if galera_auto else 800,
        10 if galera_auto else 3,
        ",\n".join(servers),
        login.user,
        login.password,
        writer_hostgroup,
        rules,
        hostgroups,
    )

def proxy_health_text(members):
    text = ("#!/usr/bin/env bash\nset -euo pipefail\n" +
            "test \"$(mysql --skip-ssl --connect-timeout=3 -h127.0.0.1 -P%d -u%s -p%s -D%s -Nse 'SELECT 1')\" = 1" % (
                proxysql_port,
                login.user,
                login.password,
                login.database,
            ))
    for check in members:
        text += " && " + check
    return text + "\n"

def proxy_service(i, workload, members, selectors, primary_selectors, proxy, maria):
    def files(m):
        addresses = member_ips(members, selectors)
        checks = [cluster_sql_check(maria, address, len(addresses), True) for address in addresses] if i.replication in ["group", "galera"] else []
        cpus = primary_cpus(members[:len(primary_selectors)], primary_selectors)
        return {
            proxysql_path: proxysql_conf(i, workload, addresses, m.hardware.cpu, cpus, maria),
            proxy_health_path: proxy_health_text(checks),
        }

    return service(
        "proxysql",
        on = proxy,
        image = proxysql_image,
        ports = [proxysql_restapi_port, proxysql_port],
        cmd = ["bash", "-ec", 'ulimit -Sn "$(ulimit -Hn)"; exec proxysql -f --idle-threads -D /var/lib/proxysql'],
        files = files,
        ready = ["CMD", "bash", proxy_health_path],
        scrape = "/metrics",
        restart = "always",
        after = members,
    )

# -- Group Replication --
# The group's name is the run ID, and each seed points at a member of this run.
def group_conf_lines(m, peers, single_primary, settings, run_id):
    seeds = ",".join(["%s:%d" % (peer, group_port) for peer in peers])
    text = (
        "plugin_load_add = group_replication.so\n" +
        "loose-group_replication_group_name = %s\n" % run_id +
        "loose-group_replication_start_on_boot = OFF\nloose-group_replication_bootstrap_group = OFF\n" +
        "loose-group_replication_single_primary_mode = %s\n" % on_off(single_primary) +
        "loose-group_replication_enforce_update_everywhere_checks = %s\n" % on_off(not single_primary) +
        "loose-group_replication_local_address = %s:%d\n" % (m.ip, group_port) +
        "loose-group_replication_group_seeds = %s\n" % seeds
    )
    text += "loose-group_replication_consistency = %s\n" % settings.get("group_replication_consistency", "BEFORE")
    if "group_replication_exit_state_action" in settings:
        text += "loose-group_replication_exit_state_action = %s\n" % settings["group_replication_exit_state_action"]
    return text

def cluster_sql_check(maria, address, members, proxy_client):
    if maria:
        client, tls = "mariadb", "--skip-ssl"
        query = ("SELECT (SELECT VARIABLE_VALUE FROM information_schema.GLOBAL_STATUS WHERE VARIABLE_NAME='WSREP_CLUSTER_SIZE') >= %d " +
                 "AND (SELECT VARIABLE_VALUE FROM information_schema.GLOBAL_STATUS WHERE VARIABLE_NAME='WSREP_LOCAL_STATE')='4' " +
                 "AND (SELECT VARIABLE_VALUE FROM information_schema.GLOBAL_STATUS WHERE VARIABLE_NAME='WSREP_READY')='ON' " +
                 "AND (SELECT VARIABLE_VALUE FROM information_schema.GLOBAL_STATUS WHERE VARIABLE_NAME='WSREP_CLUSTER_STATUS')='Primary'") % members
    else:
        client = "mysql"
        tls = "--ssl --ssl-verify-server-cert=0" if proxy_client else "--ssl-mode=REQUIRED"
        query = "SELECT COUNT(*) >= %d AND SUM(MEMBER_STATE='ONLINE')=COUNT(*) FROM performance_schema.replication_group_members" % members
    return 'test "$(%s %s --connect-timeout=3 -h%s -uroot -p%s -Nse "%s")" = 1' % (client, tls, address, login.password, query)

def cluster_env(seed, maria):
    env = server_env(seed)
    env.update({"STROPPY_CLUSTER_SEED": "1" if seed else "0", "STROPPY_RECOVERY_PASSWORD": recovery.password})
    if not seed and not maria:
        env["MYSQL_INITDB_SKIP_TZINFO"] = "1"
    return env

def recovery_sql():
    return ("SET SESSION SQL_LOG_BIN=0;\nCREATE USER '%s'@'%%' IDENTIFIED BY '%s';\n" +
            "GRANT REPLICATION SLAVE, CONNECTION_ADMIN ON *.* TO '%s'@'%%';\nSET SESSION SQL_LOG_BIN=1;\n") % (recovery.user, recovery.password, recovery.user)

def cluster_files(m, i, env, workload, index, members, selectors, primary_count, maria, conf_text, init):
    cpus = primary_cpus(members[:primary_count], selectors[:primary_count])
    settings = innodb_settings(m, i, env, workload, cpus, maria)
    peers = member_ips(members, selectors)
    files = {
        conf_path: conf_text(m, i, index, settings, peers, env.run_id),
        cluster_start_path: mariadb_galera_start if maria else mysql_group_start,
    }
    sql = "" if maria else recovery_sql()
    if index == 1:
        sql += init
    if sql:
        files[init_path] = sql
    return files

def cluster_services(i, env, workload, db, db_replica, primary_count, maria, image, conf_text, init):
    members, selectors, out = [], [], []
    for offset in range(primary_count + (0 if maria else i.replicas)):
        where = db.at(offset) if maria else (db.first() if offset == 0 else db_replica.at(offset - 1))
        selectors.append(where)
        key = "server" if offset == 0 else "member_%d" % (offset + 1)
        member = cluster_service(i, env, workload, where, key, offset + 1, members, selectors, primary_count, maria, image, conf_text, init)
        members.append(member)
        out += [member, exporter_service("exporter_%d" % (offset + 1), where, member, not maria)]
    for member in members:
        for peer in members:
            if member != peer:
                out.append(link(member, peer))
    return out, members, selectors

def cluster_service(i, env, workload, where, key, index, members, selectors, primary_count, maria, image, conf_text, init):
    return service(
        key,
        on = where,
        image = image,
        ports = [port] + (galera_ports if maria else [group_port]),
        cmd = ["bash", cluster_start_path],
        env = cluster_env(index == 1, maria),
        mounts = {data_inner: "data/mysql"},
        restart = "always",
        ulimits = limits(i, maria),
        security_opt = ["seccomp=unconfined"] if uses_io_uring(i, maria) else [],
        after = members[-1:],
        files = lambda m: cluster_files(m, i, env, workload, index, members, selectors, primary_count, maria, conf_text, init),
        ready = ["CMD-SHELL", cluster_sql_check(maria, "127.0.0.1", index, False)],
    )

# Auto tuning keeps the host baseline the legacy compiler uses for every DB
# machine. The platform applies it before deploying services and reverts it.
def host_settings(where):
    thp = "/sys/kernel/mm/transparent_hugepage/"
    return [
        host.sysctl({
            "vm.swappiness": 1,
            "vm.overcommit_memory": 0,
            "vm.overcommit_ratio": 50,
            "vm.dirty_ratio": 20,
            "vm.dirty_background_ratio": 10,
            "vm.max_map_count": 262144,
            "vm.nr_hugepages": 0,
            "kernel.sem": "250 32000 100 128",
            "fs.file-max": 2097152,
            "fs.aio-max-nr": 1048576,
            "net.core.somaxconn": 4096,
            "net.core.rmem_max": 16777216,
            "net.core.wmem_max": 16777216,
            "net.ipv4.tcp_keepalive_time": 300,
            "net.ipv4.tcp_keepalive_intvl": 30,
            "net.ipv4.tcp_keepalive_probes": 5,
        }, on = where),
        host.sysfs(thp + "enabled", "never", on = where),
        host.sysfs(thp + "defrag", "never", on = where),
    ]

def family_stand(i, env, workload, primary_count, maria, image, conf_text, init, maxscale_service = None):
    db = role("db", count = primary_count, size = machines.size(i, "db", "m"),
              disks = [disk("data", gb = machines.disk_gb(i, "db"), need = workload.data_gb, cls = "ssd", mount = "/data")])
    db_replica = role("db_replica", count = i.replicas, size = machines.size(i, "db_replica", "m"),
                      disks = [disk("data", gb = machines.disk_gb(i, "db_replica"), need = workload.data_gb, cls = "ssd", mount = "/data")])
    if i.replication in ["group", "galera"]:
        out, members, selectors = cluster_services(i, env, workload, db, db_replica, primary_count, maria, image, conf_text, init)
    else:
        out, members, selectors = plain_services(i, env, workload, db, db_replica, maria, image, conf_text, init)
    out = [db, db_replica] + out
    if i.tuning == "auto":
        out += host_settings(db)
        if i.replicas > 0:
            out += host_settings(db_replica)
    if i.proxysql > 0 or maxscale_service != None:
        proxy = role("proxy", count = i.proxysql if i.proxysql > 0 else 1, size = machines.size(i, "proxy", "m"))
        router = (maxscale_service(i, members, selectors, proxy) if maxscale_service != None else proxy_service(i, workload, members, selectors, selectors[:primary_count], proxy, maria))
        out += [proxy, router] + [link(router, member) for member in members]
    return out

# The topologies the stand has no shape for, said by the form: a replication
# other than asynchronous needs its replica, Group Replication its three
# members, and semi-sync waits for no more acknowledgements than replicas.
_rules = [
    rule("root.replication == 'async' || root.replicas >= 1", "replication_needs_replica"),
    rule("root.replication != 'group' || root.replicas >= 2", "group_needs_three_members"),
    rule("root.replication != 'semi_sync' || root.semi_sync_wait_for_slave_count <= root.replicas", "acks_exceed_replicas"),
]

def stand(i, env, workload):
    return family_stand(i, env, workload, 1, False, images[i.version], my_conf_text, init_sql_text(i, False))

def client_service(items, key):
    return [item for item in items if type(item) == "service" and item.key == key][0]

def client(items, i):
    return client_service(items, "proxysql" if i.proxysql > 0 else "server")

def client_url(address, target_port):
    return "%s:%s@tcp(%s:%d)/%s?interpolateParams=true" % (login.user, login.password, address, target_port, login.database)

def url(st, i):
    return client_url(st.proxy.first().ip, proxysql_port) if i.proxysql > 0 else client_url(st.db.first().ip, port)

# What the Metrics tab of a run watches on a MySQL or MariaDB server:
# threads by kind, the InnoDB buffer pool hit ratio in percent, slow queries
# per second. Each is a pick of the tab's explorer.
mysql_metrics = [
    # The lines are joined with the query's `or`: Starlark's `or` between two
    # literals answers the first one alone.
    pick("mysql_threads", expr = " or ".join([
         'label_replace(mysql_global_status_threads_running, "threads", "running", "", "")',
         'label_replace(mysql_global_status_threads_connected, "threads", "connected", "", "")'])),
    pick("mysql_cache", expr = "100 * rate(mysql_global_status_innodb_buffer_pool_read_requests[1m]) / "
         + "(rate(mysql_global_status_innodb_buffer_pool_read_requests[1m]) + rate(mysql_global_status_innodb_buffer_pool_reads[1m]))"),
    pick("mysql_slow", name = "mysql_global_status_slow_queries", fn = "rate"),
]

mysql = struct(metrics = mysql_metrics, versions = versions, inputs = inputs, scripts = scripts, stand = stand, client = client, url = url, driver = "mysql",
               rules = _rules,
               subject = ("'MySQL ' + inputs.version + ' · ' + (inputs.replication == 'group' ? 'group' : inputs.replication == 'semi_sync' ? 'semi-sync' : 'async')" +
                          " + (inputs.replicas > 0 ? ' · 1+' + string(inputs.replicas) : '') + (inputs.proxysql > 0 ? ' · ProxySQL' : '')"))
