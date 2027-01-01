# MySQL: one server, a primary with replicas, or a cluster of equals (Group
# Replication), over the machines of a role. The first machine is the
# primary. servers_of raises MariaDB too: the two share nearly everything.
load("@stand", "host", "job", "link", "service")
load("@test", "failure", "input", "pick")
load("mysql_scripts.star", "mariadb_galera_start", "mysql_group_start")
load("stroppy/std@v1", "product")

PORT = 3306
_group_port, _exporter_port = 33061, 9104
# What a member of a group holds outside InnoDB: a gigabyte of messages, the
# certification of a load's rows, and the server itself.
_group_mb = 3072
_galera_ports = [4567, 4568, 4444]
_data, _log, _conf = "/var/lib/mysql", "/var/lib/mysql-log", "/etc/mysql/conf.d/zz-stroppy.cnf"
_init, _start = "/docker-entrypoint-initdb.d/10-stroppy.sql", "/usr/local/bin/stroppy-start.sh"
VERSIONS = ["8.4", "8.0"]
# The group's name is any UUID; the stand is private to its run.
_group = "5374726f-7070-4953-8461-6e6400000001"
# Private networks, the ones a server lets in by itself. A stand's other machines
# try the port too, and 8.0.46 aborts when it writes down an address it refuses
# (https://github.com/mysql/mysql-server/issues/696).
_private = ["10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"]

# A stand is throwaway and private to its run: nothing here is a secret.
login = struct(user = "root", password = "stroppy_mysql", database = "stroppy")
monitor = struct(user = "exporter", password = "stroppy_exporter")
_recovery = struct(user = "stroppy_recovery", password = "stroppy_recovery")

fields = struct(version = input.choice("version", VERSIONS, default = "8.4", facet = "system"))
client = struct(driver = "mysql", pool = "sql", options = {})
replicas_behind = failure("replicas_behind")
# How long a replica may take to apply what a load of terabytes left it, in seconds.
_patience = 3 * 3600

# What the Metrics tab of a run watches on a MySQL or MariaDB server, as picks
# of the tab's explorer. The lines of one chart are joined with the query's
# `or`: Starlark's `or` between two literals answers the first one alone.
def _lines(label, lines):
    return " or ".join(['label_replace(%s, "%s", "%s", "", "")' % (lines[name], label, name) for name in lines])

metrics = [
    pick("mysql_statements", expr = _lines("op", {
        "commit": 'sum by ("graphene.agent") (rate(mysql_global_status_commands_total{command="commit"}[1m]))',
        "rollback": 'sum by ("graphene.agent") (rate(mysql_global_status_commands_total{command="rollback"}[1m]))',
        "query": "rate(mysql_global_status_queries[1m])"})),
    pick("mysql_threads", expr = _lines("threads", {"running": "mysql_global_status_threads_running", "connected": "mysql_global_status_threads_connected"})),
    pick("mysql_cache", expr = "100 * (1 - rate(mysql_global_status_innodb_buffer_pool_reads[1m]) / rate(mysql_global_status_innodb_buffer_pool_read_requests[1m]))"),
    # How full the redo log is: near 100 the server stops to flush.
    pick("mysql_checkpoint", expr = "100 * (mysql_global_status_innodb_redo_log_current_lsn - mysql_global_status_innodb_redo_log_checkpoint_lsn) / mysql_global_variables_innodb_redo_log_capacity"
         + " or 100 * mysql_global_status_innodb_checkpoint_age / mysql_global_variables_innodb_log_file_size"),
    pick("mysql_lock_wait", expr = "rate(mysql_global_status_innodb_row_lock_time[1m]) / rate(mysql_global_status_innodb_row_lock_waits[1m])"),
    pick("mysql_deadlocks", expr = "rate(mysql_info_schema_innodb_metrics_lock_lock_deadlocks_total[1m]) or rate(mysql_global_status_innodb_deadlocks[1m])"),
    pick("mysql_purge", name = "mysql_info_schema_innodb_metrics_transaction_trx_rseg_history_len"),
]
# What replicas add, by the way they are kept.
lag_metrics = [
    # 8.4 names the source, 8.0 and MariaDB the master.
    pick("mysql_lag", expr = "mysql_slave_status_seconds_behind_source or mysql_slave_status_seconds_behind_master"),
]
group_metrics = [
    pick("mysql_group_queue", expr = _lines("queue", {
        "apply": "mysql_perf_schema_transactions_remote_in_applier_queue", "certify": "mysql_perf_schema_transactions_in_queue"})),
]
galera_metrics = [
    pick("galera_paused", expr = "100 * rate(mysql_global_status_wsrep_flow_control_paused_ns[1m]) / 1e9"),
]

def url(host, port = PORT, database = login.database):
    return "%s:%s@tcp(%s:%d)/%s?interpolateParams=true" % (login.user, login.password, host, port, database)

# -- The configuration (docs/tuning/innodb.md) --
def _within(value, low, high):
    return low if value < low else (high if value > high else value)

def _iops(m, disk):
    """Pages a second InnoDB may flush: what the disk's bandwidth takes when
    each is written twice, 82 MB/s for 93 GB and 100 MB/s for a vCPU."""
    gb = int(m.disk(disk).gb) if disk != None else 0
    return _within(gb * 27, 2000, _within(int(m.hardware.cpu) * 3000, 2000, 30000)) // 100 * 100

def _analytic(m, maria, queries):
    """Joins without an index hash in memory, sorts and temporary tables stay
    there. queries: how many run at once, each with four big joins."""
    ram = int(m.hardware.ram_gb * 1024)
    join, table = _within(ram // 10 // (4 * queries), 16, 1024) // 16 * 16, "%dM" % _within(ram // 128, 16, 4096)
    out = {"join_buffer_size": "%dM" % join, "sort_buffer_size": "%dM" % _within(ram // 1024, 4, 64), "tmp_table_size": table, "max_heap_table_size": table}
    if maria: # it hashes a join only when told to
        out.update(join_cache_level = 8, join_buffer_space_limit = join * 4 * 1024 * 1024, optimizer_switch = "'mrr=on,mrr_sort_keys=on'")
    else:
        out["temptable_max_ram"] = "%dM" % _within(ram // 32, 512, 8192)
    return out

def _tuned(m, maria, clients, disk, iops, queries, log = None, beside = 0):
    """What fits the machine: 70 % of the memory as the buffer pool, a redo
    log of a quarter of it within a tenth of the disk, room for the clients.
    log: a disk of the journals' own, which gives the redo log a tenth too, as
    large as it is: the rest is the binary log of the load. beside: memory in
    MB the pool leaves free on any machine."""
    ram, cpu = int(m.hardware.ram_gb * 1024), int(m.hardware.cpu)
    pool = _within(_within(ram * 7 // 10, 0, ram - beside), 512, ram)
    iops = iops or _iops(m, disk)
    out = {"innodb_log_buffer_size": "64M", "innodb_io_capacity": iops // 2, "innodb_io_capacity_max": iops, "innodb_flush_neighbors": 0, "skip_name_resolve": "ON",
           "max_connections": _within(clients * 3 // 2 + 100, 300, 100000), "binlog_expire_logs_seconds": 86400, "sync_binlog": 1}
    redo = _within(pool // 4, 2048, 131072)
    if log != None:
        redo = _within(int(m.disk(log).gb) * 1024 // 10, 128, 262144)
        # The server writes both in turns at every commit: nothing else waits for that disk.
        out.update({"innodb_log_group_home_dir": _log, "log_bin": _log + "/binlog", "relay_log": _log + "/relay"})
    elif disk != None:
        redo = _within(redo, 128, int(m.disk(disk).gb) * 1024 // 10)
    if maria:
        out["innodb_log_file_size"] = "%dM" % redo
    else:
        parts = _within(_within((cpu + 1) // 2, 1, 16), 1, pool // 1024 if pool >= 1024 else 1)
        pool -= pool % (128 * parts)
        out.update({"innodb_buffer_pool_instances": parts, "innodb_page_cleaners": parts, "innodb_purge_threads": _within(cpu // 2, 1, 4),
                    "innodb_redo_log_capacity": "%dM" % redo, "innodb_flush_method": "O_DIRECT", "innodb_use_fdatasync": "ON",
                    "innodb_adaptive_hash_index": "OFF", "innodb_change_buffering": "none", "open_files_limit": 1048576})
    out["innodb_buffer_pool_size"] = "%dM" % pool
    # A replica applies in as many threads as the primary has cores.
    out["slave_parallel_threads" if maria else "replica_parallel_workers"] = _within(cpu, 4, 32)
    if queries:
        out.update(_analytic(m, maria, queries))
    return out

def _common(m, maria, number):
    out = {"bind_address": "0.0.0.0", "port": PORT, "server_id": number, "report_host": m.ip, "log_bin": "binlog", "binlog_format": "ROW",
           "character_set_server": "utf8mb4", "default_time_zone": "+00:00", "max_allowed_packet": "64M",
           "innodb_monitor_enable": "all"} # every counter of InnoDB, for the exporter
    if maria:
        # Its only histogram of statement times, and who read and wrote how much.
        out.update({"plugin_load_add": "query_response_time", "loose_query_response_time_stats": "ON", "userstat": "ON"})
    else:
        out.update({"gtid_mode": "ON", "enforce_gtid_consistency": "ON", "log_replica_updates": "ON", "replica_preserve_commit_order": "ON"})
    return out

def _replicated(m, maria, replication, first, acks, peers, disk):
    """The settings of the way the copies are kept."""
    if replication == "semi_sync" and maria:
        return {"rpl_semi_sync_master_enabled": "ON", "rpl_semi_sync_master_wait_point": "AFTER_SYNC"} if first else {"rpl_semi_sync_slave_enabled": "ON"}
    if replication == "semi_sync":
        return {"plugin_load_add": "semisync_source.so", "loose-rpl_semi_sync_source_enabled": "ON", "loose-rpl_semi_sync_source_wait_point": "AFTER_SYNC",
                "loose-rpl_semi_sync_source_wait_for_replica_count": acks} if first else {
            "plugin_load_add": "semisync_replica.so", "loose-rpl_semi_sync_replica_enabled": "ON"}
    if replication == "group":
        own = {"group_name": _group, "start_on_boot": "OFF", "bootstrap_group": "OFF", "single_primary_mode": "ON",
               # The primary alone is asked: it needs no word of the others before a
               # transaction, and one leader orders them all.
               "consistency": "BEFORE_ON_PRIMARY_FAILOVER", "paxos_single_leader": "ON",
               "local_address": "%s:%d" % (m.ip, _group_port), "group_seeds": ",".join(["%s:%d" % (ip, _group_port) for ip in peers]),
               "communication_stack": "XCOM", "ssl_mode": "REQUIRED", "recovery_use_ssl": "ON", "ip_allowlist": ",".join(peers + _private), "exit_state_action": "READ_ONLY"}
        return dict({"loose-group_replication_" + name: own[name] for name in own}, plugin_load_add = "group_replication.so", sql_generate_invisible_primary_key = "ON")
    if replication == "galera":
        cache = _within(int(m.disk(disk).gb) * 1024 // 20, 128, 2048) if disk != None else 128
        return {"wsrep_on": "ON", "wsrep_provider": "/usr/lib/galera/libgalera_smm.so", "wsrep_cluster_name": "stroppy", "wsrep_cluster_address": "gcomm://" + ",".join(peers),
                "wsrep_node_address": m.ip, "wsrep_node_name": m.name, "wsrep_sst_method": "mariabackup", "wsrep_sst_auth": "%s:%s" % (login.user, login.password),
                "wsrep_slave_threads": _within(int(m.hardware.cpu), 1, 64), "innodb_autoinc_lock_mode": 2,
                "wsrep_provider_options": '"gcache.size=%dM; gcs.fc_limit=128; gcs.fc_factor=0.8; gcs.fc_single_primary=yes"' % cache}
    return {}

# -- What a server is told once, on its first start --
def _users(maria, databases):
    rights = "SLAVE MONITOR, REPLICATION MASTER ADMIN" if maria else "REPLICATION SLAVE"
    return ("CREATE USER IF NOT EXISTS '{0}'@'%' IDENTIFIED BY '{1}';\nGRANT PROCESS, REPLICATION CLIENT, SELECT, {2} ON *.* TO '{0}'@'%';\n".format(
        monitor.user, monitor.password, rights) + "".join(["CREATE DATABASE IF NOT EXISTS %s;\n" % name for name in databases]))

_recovery_user = ("SET SESSION SQL_LOG_BIN=0;\nCREATE USER '{0}'@'%' IDENTIFIED BY '{1}';\n" +
                  "GRANT REPLICATION SLAVE, CONNECTION_ADMIN ON *.* TO '{0}'@'%';\nSET SESSION SQL_LOG_BIN=1;\n").format(_recovery.user, _recovery.password)

def _follow(maria, source):
    if maria:
        return ("CHANGE MASTER TO MASTER_HOST='%s', MASTER_PORT=%d, MASTER_USER='%s', MASTER_PASSWORD='%s', MASTER_USE_GTID=slave_pos;\n" +
                "START SLAVE;\nSET GLOBAL read_only = ON;\n") % (source, PORT, login.user, login.password)
    return ("CHANGE REPLICATION SOURCE TO SOURCE_HOST='%s', SOURCE_PORT=%d, SOURCE_USER='%s', SOURCE_PASSWORD='%s', SOURCE_AUTO_POSITION=1, " +
            "GET_SOURCE_PUBLIC_KEY=1;\nSTART REPLICA;\nSET PERSIST read_only = ON;\nSET PERSIST super_read_only = ON;\n") % (source, PORT, login.user, login.password)

# -- Readiness --
def _asks(maria, query, tail = "", host = "127.0.0.1"):
    return '%s -h%s -u%s -p%s -Nse "%s"%s' % ("mariadb" if maria else "mysql", host, login.user, login.password, query, tail)

def _ready(maria, replication, first, members):
    if replication == "group":
        query = "SELECT COUNT(*) >= %d AND SUM(MEMBER_STATE='ONLINE')=COUNT(*) FROM performance_schema.replication_group_members" % members
    elif replication == "galera":
        value = "(SELECT VARIABLE_VALUE FROM information_schema.GLOBAL_STATUS WHERE VARIABLE_NAME='%s')"
        query = "SELECT %s >= %d AND %s='4' AND %s='ON'" % (value % "WSREP_CLUSTER_SIZE", members, value % "WSREP_LOCAL_STATE", value % "WSREP_READY")
    elif first:
        query = "SELECT 1"
    else:
        # The first database arrived, so both the receiver and the applier work.
        query = "SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME='%s'" % login.database
    return ["CMD-SHELL", 'test "$(%s)" = 1' % _asks(maria, query)]

# -- Its metrics --
_collectors = ["binlog_size", "engine_innodb_status", "global_status", "global_variables", "slave_status", "info_schema.innodb_metrics", "info_schema.processlist"]

def exporter_of(key, on, server, address, user, password, collectors = [], port = PORT):
    """The exporter that reads a server at `address`, host:port, beside it.
    server: None when it is not on the stand."""
    exporter = service(
        key + "_exporter", on = on, image = "prom/mysqld-exporter:v0.19.0", ports = [_exporter_port], scrape = ":%d/metrics" % _exporter_port, restart = "always",
        after = [server] if server else [], env = {"MYSQLD_EXPORTER_PASSWORD": password},
        cmd = ["--mysqld.address=" + address, "--mysqld.username=" + user, "--web.listen-address=:%d" % _exporter_port] +
              ["--collect." + name for name in _collectors + collectors],
    )
    return product(exporter, _exporter_port, protocol = "http", talks = [
        struct(service = server, protocol = "mysql", port = port, label = "metrics", local = True)] if server else []).items

def _exporter(key, on, server, maria, group):
    collect = ["info_schema.userstats", "info_schema.clientstats", "info_schema.tablestats", "info_schema.schemastats"] if maria else []
    if not maria: # MariaDB keeps its performance schema off
        collect += ["perf_schema.eventsstatements", "perf_schema.eventsstatements.limit=100", "perf_schema.indexiowaits", "perf_schema.memory_events",
                    "perf_schema.replication_applier_status_by_worker", "perf_schema.eventsstatementssum", "perf_schema.eventswaits", "perf_schema.file_events", "perf_schema.tableiowaits", "perf_schema.tablelocks"]
    if group:
        collect += ["perf_schema.replication_group_members", "perf_schema.replication_group_member_stats"]
    return exporter_of(key, on, server, "127.0.0.1:%d" % PORT, monitor.user, monitor.password, collectors = collect)

def servers_of(on, key, image, maria, replication, settings, clients, data, databases, acks, iops, queries, log = None):
    """The first server and, on the other machines, those that follow it."""
    clustered = replication in ["group", "galera"]
    if clustered and on.count < 3:
        fail("a %s cluster keeps a majority and needs three machines, the role has %d" % (replication, on.count))
    if replication == "semi_sync" and acks >= on.count:
        fail("a commit cannot wait for %d replicas of %d machines" % (acks, on.count))

    def addresses():
        return [p.ip for one in servers for p in one.service.on(one.on).instances()]

    def files(m, first):
        ips = addresses()
        number = ips.index(m.ip) + 1 if m.ip in ips else 1
        own = _common(m, maria, number)
        own.update(_tuned(m, maria, clients, data, iops, queries, log, beside = _group_mb if replication == "group" else 0))
        own.update(_replicated(m, maria, replication, first, acks, ips, data))
        if not first and not clustered:
            own["read_only"] = "ON"
        own.update(settings)
        out = {_conf: "[%s]\n" % ("mariadb" if maria else "mysqld") + "".join(["%s = %s\n" % (name, own[name]) for name in sorted(own)])}
        told = _recovery_user if replication == "group" else ""
        if first:
            told += _users(maria, databases)
        elif not clustered:
            told += _follow(maria, ips[0] if ips else m.ip)
        if told:
            out[_init] = told
        if clustered:
            out[_start] = mariadb_galera_start if maria else mysql_group_start
        return out

    def server(name, where, first, after):
        kind = "MARIADB" if maria else "MYSQL"
        env = {kind + "_ROOT_PASSWORD": login.password, kind + "_ROOT_HOST": "%"}
        if first:
            env[kind + "_DATABASE"] = login.database
        if clustered:
            env.update({"STROPPY_CLUSTER_SEED": "1" if first else "0", "STROPPY_RECOVERY_PASSWORD": _recovery.password})
            if not first and not maria:
                env["MYSQL_INITDB_SKIP_TZINFO"] = "1"
        return service(
            name, on = where, image = image, ports = [PORT] + ({"group": [_group_port], "galera": _galera_ports}.get(replication, [])), env = env, after = after,
            restart = "always", mounts = ({_data: data + "/" + key} if data else {}) | ({_log: log + "/" + key} if log else {}), files = lambda m: files(m, first),
            cmd = ["bash", _start] if clustered else [], ready = _ready(maria, replication, first, 1 if first else 2),
            # MariaDB reads and writes over io_uring, which Docker's profile refuses.
            ulimits = {"nofile": 1048576, "memlock": -1} if maria else {"nofile": 1048576}, security_opt = ["seccomp=unconfined"] if maria else [],
        )

    head = server(key, on.first(), True, [])
    servers = [struct(service = head, on = on.first())]
    # The images give their user (999) the data directory only.
    owned = [host.dir("/%s/stroppy/%s" % (log, key), mode = "0750", owner = "999:999", on = on)] if log else []
    items = owned + _exporter(key, on.first(), head, maria, replication == "group")
    if on.count > 1:
        rest = server(key + "_replica", on.rest(), False, [head])
        servers.append(struct(service = rest, on = on.rest()))
        items += [rest] + _exporter(key + "_replica", on.rest(), rest, maria, replication == "group")
        port = {"group": _group_port, "galera": _galera_ports[0]}.get(replication, PORT)
        items.append(link(rest, head, protocol = "mysql", port = port, label = "replication"))
        if replication == "semi_sync":
            # After ten seconds without an answer a commit stops waiting, and the
            # copy is asynchronous in silence. Told once the replicas are there:
            # the first start has none to wait for.
            name = "SET GLOBAL rpl_semi_sync_master_timeout" if maria else "SET PERSIST rpl_semi_sync_source_timeout"
            items.append(job(key + "_semi_sync", on = on.first(), after = [rest], image = image, entrypoint = ["/bin/sh"], cmd = ["-ec", _asks(maria, name + " = 4294967295")]))
        if clustered:
            items += [link(head, rest, protocol = "mysql", port = port, label = "replication"), link(rest, rest, protocol = "mysql", port = port, label = "replication")]
    return product(head, PORT, protocol = "mysql", items = items, on = on.first(), servers = servers, addresses = addresses, maria = maria, replication = replication)

def caught_up(ctx, db, server, step):
    """After a load and before a measurement: waits until every replica has
    applied what the primary of the role `db` holds. Nothing else holds a load
    back, and a replica hours behind is not the stand the test measures.
    server: the primary's service on the stand."""
    maria = server.image.startswith("mariadb:")
    held = "SELECT @@GLOBAL.gtid_binlog_pos" if maria else "SELECT REPLACE(@@GLOBAL.gtid_executed, CHAR(10), '')"
    applied = ("SELECT MASTER_GTID_WAIT('$held', %d)" if maria else "SELECT WAIT_FOR_EXECUTED_GTID_SET('$held', %d)") % _patience
    result = ctx.container(db.first(), server.image, step = step, args = ["sh", "-ec", "\n".join([
        "held=$(%s)" % _asks(maria, held, host = db.first().ip),
        'test -n "$held"',
        "for replica in %s; do" % " ".join([m.ip for m in db.rest()]),
        "  answer=$(%s)" % _asks(maria, applied, host = "$replica"),
        '  echo "$replica answered $answer, 0 is level with $held"',
        '  test "$answer" = 0',
        "done",
    ])])
    if not result.ok:
        ctx.fail(replicas_behind, cause = result)

def mysql(on, key = "mysql", version = "8.4", replication = "async", settings = {}, clients = 100, data = None, databases = [], acks = 1, iops = 0, queries = 0, log = None):
    """on: a role; its first machine is the primary, the others follow it.
    replication: async, semi_sync (a commit waits for `acks` replicas) or
    group (Group Replication, three machines or more). iops: pages a second
    InnoDB may flush, what the disk takes without it. queries: analytic ones
    at once, for a load that is not transactions. settings: the test's own, over the
    ones that fit the machine. data, log: the disks its tables and its journals
    (redo, binary and relay logs) lie on; without log they lie together."""
    if replication not in ["async", "semi_sync", "group"]:
        fail("MySQL replicates async, semi_sync or group, not " + replication)
    # 8.4 always finds the transactions a replica may apply side by side; 8.0 is told to.
    known = {"binlog_transaction_dependency_tracking": "WRITESET"} if version == "8.0" else {}
    return servers_of(on, key, "mysql:" + version, False, replication, dict(known, **settings), clients, data, databases, acks, iops, queries, log)
