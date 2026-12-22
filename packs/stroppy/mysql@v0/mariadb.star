load("@stand", "service")
load("@test", "input", "rule")
load("stroppy/std@v0/machines.star", "buffer_too_large", "machines")
load(
    "mysql.star",
    "buffer_pool",
    "buffer_pool_mb",
    "can_start",
    "client_service",
    "client_url",
    "cluster_lines",
    "family_stand",
    "init_sql",
    "init_sql_text",
    "login",
    "maxscale_image",
    "mysql_metrics",
    "on_off",
    "port",
    "proxy_health_path",
    "proxysql",
    "proxysql_port",
    "replicas",
    "scripts",
    "tuning",
)

versions = ["11.4", "11.8", "10.11"]
version = input.choice("version", versions, default = "11.4", facet = "system")
replication = input.choice("replication", ["async", "semi_sync", "galera"], default = "async", facet = "option")
galera_nodes = input.int("galera_nodes", min = 3, max = 7, default = 3, facet = "topology")
maxscale = input.bool("maxscale", default = False, facet = "option")
inputs = [version, replicas, replication, galera_nodes, buffer_pool, buffer_pool_mb, proxysql, maxscale, init_sql, tuning]

maxscale_port = 4006
maxscale_path = "/etc/maxscale.cnf"
maxscale_password = "stroppy_maxscale"

def galera_conf(m, peers, settings, run_id):
    text = ("wsrep_on = ON\nwsrep_provider = /usr/lib/galera/libgalera_smm.so\nwsrep_cluster_name = %s\n" +
            "wsrep_cluster_address = gcomm://%s\nwsrep_node_address = %s\nwsrep_node_name = %s\n" +
            "wsrep_sst_method = mariabackup\nwsrep_sst_auth = root:%s\nwsrep_slave_threads = %s\nwsrep_sync_wait = 0\n") % (
        run_id.replace("-", ""),
        ",".join(peers),
        m.ip,
        m.name,
        login.password,
        settings.get("wsrep_slave_threads", 1),
    )
    if "wsrep_provider_options" in settings:
        text += "wsrep_provider_options = %s\n" % settings["wsrep_provider_options"]
    return text

def conf_text(m, i, index, settings, peers, run_id):
    galera = i.replication == "galera"
    is_1011 = i.version == "10.11"
    is_118 = i.version == "11.8"
    semisync = i.replication == "semi_sync"
    text = "# MariaDB %s - the package's settings.\n[mariadb]\n\n# InnoDB\n" % i.version
    text += ("innodb_buffer_pool_size = %s\ninnodb_log_file_size = %s\ninnodb_log_buffer_size = %s\ninnodb_flush_log_at_trx_commit = 1\n" +
             "innodb_io_capacity = %d\ninnodb_io_capacity_max = %d\n") % (
        settings.get("innodb_buffer_pool_size", "128M"),
        settings.get("innodb_log_file_size", "96M"),
        settings.get("innodb_log_buffer_size", "16M"),
        settings.get("innodb_io_capacity", 200),
        settings.get("innodb_io_capacity_max", 2000),
    )
    text += ("innodb_read_io_threads = 4\ninnodb_write_io_threads = 4\ninnodb_lock_wait_timeout = 50\ninnodb_file_per_table = ON\n" +
             "innodb_autoinc_lock_mode = %d\ninnodb_doublewrite = ON\n") % (2 if galera else 1)
    if is_1011:
        text += "innodb_flush_method = O_DIRECT\ninnodb_change_buffering = none\n"
    else:
        text += "innodb_log_file_buffering = OFF\ninnodb_data_file_buffering = OFF\n"
    if is_118:
        text += "innodb_snapshot_isolation = ON\n"
    text += ("\n# Binary log\nlog_bin = binlog\nbinlog_format = %s\nbinlog_row_image = FULL\nsync_binlog = %d\n" +
             "binlog_expire_logs_seconds = %d\nlog_slave_updates = OFF\n") % ("ROW" if galera else "MIXED", settings.get("sync_binlog", 0), settings.get("binlog_expire_logs_seconds", 0))
    text += cluster_lines(m, index)
    text += "\n# GTID\ngtid_strict_mode = OFF\ngtid_domain_id = 0\ngtid_ignore_duplicates = OFF\n"
    text += ("\n# Replication\nrpl_semi_sync_master_enabled = %s\nrpl_semi_sync_master_timeout = 10000\n" +
             "rpl_semi_sync_master_wait_point = %s\nrpl_semi_sync_slave_enabled = %s\n" +
             "slave_parallel_threads = 0\nslave_parallel_mode = optimistic\nread_only = %s\n") % (
        on_off(semisync and index == 1),
        settings.get("rpl_semi_sync_master_wait_point", "AFTER_COMMIT"),
        on_off(semisync and index > 1),
        on_off(not galera and index > 1),
    )
    text += "\n# Galera\n" + (galera_conf(m, peers, settings, run_id) if galera else "wsrep_on = OFF\n")
    text += "\n# Connections\nbind_address = 0.0.0.0\nport = %d\nmax_connections = %d\nskip_name_resolve = %s\n" % (
        port,
        settings.get("max_connections", 151),
        settings.get("skip_name_resolve", "OFF"),
    )
    text += "max_connect_errors = 100\nthread_cache_size = 256\nwait_timeout = 28800\ninteractive_timeout = 28800\nmax_allowed_packet = 16M\n"
    text += "\n# Tables and caches\ntable_open_cache = 2000\ntable_definition_cache = 400\ntmp_table_size = 16M\nmax_heap_table_size = 16M\nopen_files_limit = 32768\n"
    text += ("\n# SQL\nsql_mode = STRICT_TRANS_TABLES,ERROR_FOR_DIVISION_BY_ZERO,NO_AUTO_CREATE_USER,NO_ENGINE_SUBSTITUTION\n" +
             "character_set_server = utf8mb4\ncollation_server = utf8mb4_general_ci\ndefault_time_zone = +00:00\nlower_case_table_names = 0\n")
    text += "%s = REPEATABLE-READ\n" % ("transaction-isolation" if is_1011 else "transaction_isolation")
    text += "\n# Performance schema\nperformance_schema = OFF\n"
    text += "\n# Logging\ngeneral_log = OFF\nlog_slow_query = OFF\nlog_slow_query_time = 10\nlog_slow_verbosity = \nlog_warnings = 2\n"
    if is_118:
        text += "\n# 11.5-11.7 additions\nmax_tmp_session_space_usage = 0M\nmax_tmp_total_space_usage = 0M\nlog_slow_always_query_time = 0\nslave_abort_blocking_timeout = 31536000\n"
    return text

def maxscale_users_sql():
    text = ""
    for user in ["maxscale_service", "maxscale_monitor", "maxscale_repl"]:
        text += "CREATE USER IF NOT EXISTS '%s'@'%%' IDENTIFIED BY '%s';\n" % (user, maxscale_password)
    for table in ["user", "db", "tables_priv", "columns_priv", "procs_priv", "proxies_priv", "roles_mapping"]:
        text += "GRANT SELECT ON mysql.%s TO 'maxscale_service'@'%%';\n" % table
    return (text + "GRANT SHOW DATABASES ON *.* TO 'maxscale_service'@'%';\n" +
            "GRANT PROCESS, REPLICATION CLIENT, SLAVE MONITOR ON *.* TO 'maxscale_monitor'@'%';\n" +
            "GRANT REPLICATION SLAVE ON *.* TO 'maxscale_repl'@'%';\n")

def maxscale_conf(i, members):
    names = ",".join([member.machine.name.replace("_", "-") for member in members])
    galera = i.replication == "galera"
    text = "[maxscale]\nthreads=auto\nadmin_host=127.0.0.1\nadmin_port=8989\nadmin_secure_gui=false\nsyslog=false\nmaxlog=true\nlog_info=false\n\n"
    for member in members:
        text += "[%s]\ntype=server\naddress=%s\nport=%d\npriority=0\n\n" % (member.machine.name.replace("_", "-"), member.ip, port)
    text += ("[cluster-monitor]\ntype=monitor\nmodule=%s\nservers=%s\nuser=maxscale_monitor\npassword=%s\nmonitor_interval=2000ms\n" +
             "backend_connect_timeout=3000ms\nbackend_read_timeout=3000ms\nbackend_write_timeout=3000ms\n") % (
        "galeramon" if galera else "mariadbmon",
        names,
        maxscale_password,
    )
    if galera:
        text += "use_priority=true\n"
    else:
        text += ("auto_failover=false\nauto_rejoin=false\nenforce_read_only_slaves=false\nfailcount=5\n" +
                 "replication_user=maxscale_repl\nreplication_password=%s\ncooperative_monitoring_locks=none\n") % maxscale_password
    text += ("\n[rwsplit-service]\ntype=service\nrouter=readwritesplit\nservers=%s\nuser=maxscale_service\npassword=%s\n" +
             "enable_root_user=true\nmaster_accept_reads=false\ncausal_reads=%s\ncausal_reads_timeout=10000ms\n" +
             "transaction_replay=false\ntransaction_replay_max_size=1Mi\ntransaction_replay_timeout=30000ms\n" +
             "slave_selection_criteria=least_current_operations\nmax_slave_connections=%d\nmax_replication_lag=0s\n" +
             "master_failure_mode=fail_on_write\n") % (names, maxscale_password, "none" if galera else "global", 0 if galera else 255)
    return text + "\n[rwsplit-listener]\ntype=listener\nservice=rwsplit-service\nprotocol=mariadb\naddress=::\nport=%d\n" % maxscale_port

def maxscale_service(i, members, selectors, proxy):
    def files(_):
        backends = [backend for server, where in zip(members, selectors) for backend in server.on(where).instances()]
        health = ("#!/usr/bin/env bash\nset -euo pipefail\nstates=\"$(maxctrl --tsv list servers | cut -f5)\"\n" +
                  "grep -q Master <<<\"$states\"\ntest \"$(grep -c Running <<<\"$states\")\" -ge %d\n") % len(backends)
        return {maxscale_path: maxscale_conf(i, backends), proxy_health_path: health}

    return service(
        "maxscale",
        on = proxy,
        image = maxscale_image,
        ports = [maxscale_port],
        cmd = ["maxscale", "-d", "-U", "maxscale", "-l", "stdout"],
        restart = "always",
        after = members,
        files = files,
        ready = ["CMD", "bash", proxy_health_path],
    )

# The topologies the stand has no shape for, said by the form: semi-sync
# needs its replica, Galera an odd cluster and no replica beside it, and a
# stand takes one router.
_rules = [
    rule("root.replication != 'semi_sync' || root.replicas >= 1", "replication_needs_replica"),
    rule("root.replication != 'galera' || (root.replicas == 0 && root.galera_nodes % 2 == 1)", "galera_shape"),
    rule("!root.maxscale || root.proxysql == 0", "one_router"),
]

def stand(i, env, workload):
    init = init_sql_text(i, True)
    if i.maxscale:
        init += maxscale_users_sql()
    count = i.galera_nodes if i.replication == "galera" else 1
    return family_stand(i, env, workload, count, True, "mariadb:" + i.version, conf_text, init, maxscale_service if i.maxscale else None)

def client(items, i):
    key = "maxscale" if i.maxscale else ("proxysql" if i.proxysql > 0 else "server")
    return client_service(items, key)

def url(st, i):
    if i.maxscale or i.proxysql > 0:
        return client_url(st.proxy.first().ip, maxscale_port if i.maxscale else proxysql_port)
    return client_url(st.db.first().ip, port)

# The mysql queries of TPC-DS roll up together with ORDER BY, which MariaDB
# refuses: its own dialect of the script, as the old compiler wrote it.
mariadb = struct(metrics = mysql_metrics, versions = versions, inputs = inputs, scripts = scripts, stand = stand, client = client, url = url, driver = "mysql",
                 rules = _rules, can_start = can_start, refusals = [buffer_too_large],
                 dialects = {"tpcds": "mariadb"},
                 # `subject` is the run table's name of the stand: a CEL expression over the run's inputs.
                 system = "MariaDB",
                 subject = ("'MariaDB ' + inputs.version + ' · ' + (inputs.replication == 'galera' ? 'galera ×' + string(inputs.galera_nodes) : 'async')" +
                           " + (inputs.replicas > 0 ? ' · 1+' + string(inputs.replicas) : '') + (inputs.proxysql > 0 ? ' · ProxySQL' : '')" +
                           " + (inputs.maxscale ? ' · MaxScale' : '')"))
