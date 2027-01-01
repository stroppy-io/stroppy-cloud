# OrioleDB: PostgreSQL whose tables an engine of its own keeps: one server, or
# the engine(...) of a cluster another package runs.
load("@test", "input", "pick")
load("stroppy/postgres@v1", "PORT", "analytic", "queries_of", "server_of", "settings_of", postgres_client = "client", postgres_metrics = "metrics", postgres_url = "url")
load("stroppy/std@v1", "product")

VERSIONS = ["beta%d-pg%d" % (beta, major) for beta in [19, 18, 17] for major in [18, 17, 16]]
fields = struct(version = input.choice("version", VERSIONS, default = "beta19-pg17", facet = "system"))
# Our images with Patroni beside the server (images/patroni/README.md).
_patroni_images = {
    "beta19-pg18": "sha256:85309fb4267e09a3b00fa7ef6800910ae3d6d0bdd51878c7e31f311789320a45", "beta19-pg17": "sha256:1411251d99004708b17d3ddebb17724af61546d77055124f89861c2c476ce7ac", "beta19-pg16": "sha256:195435d60e5f498e17cbd1c1be41f3caace42bb5706d7eb80cd7c0c70ceaa2df",
}
cluster_fields = struct(version = input.choice("version", _patroni_images.keys(), default = "beta19-pg17", facet = "system"))
client, url = postgres_client, postgres_url
engine_metrics = [
    pick("orioledb_busy", expr = "100 * sum by (pool_name) (orioledb_pages_busy_pages) / sum by (pool_name) (orioledb_pages_all_pages)"),
    pick("orioledb_dirty", expr = "100 * sum by (pool_name) (orioledb_pages_dirty_pages) / sum by (pool_name) (orioledb_pages_all_pages)"),
    pick("orioledb_undo", expr = "sum by (undo_type) (orioledb_undo_undo_size)"),
]
metrics = postgres_metrics + engine_metrics
# Its files on disk against the data loaded: pages and undo logs are cleaned
# behind the load (docs/tuning/orioledb.md).
DISK_FACTOR = 4

# It indexes text in the order of C, POSIX or ICU only, not of libc's C.UTF-8.
_locale = "C"
_init = "CREATE EXTENSION IF NOT EXISTS orioledb;\nALTER SYSTEM SET default_table_access_method = 'orioledb';\nSELECT pg_reload_conf();\n"
# pg_table_size of a table whose index is being built ended the backend.
_flags = ["--no-collector.stat_user_tables"]

def _query(sql, label, gauges):
    return {"query": sql, "metrics": [{label: {"usage": "LABEL", "description": label.replace("_", " ")}}] +
                                     [{name: {"usage": "GAUGE", "description": name.replace("_", " ")}} for name in gauges]}

# PostgreSQL's block counters do not see its tables: its own pools do.
_queries = {
    "orioledb_pages": _query("SELECT pool_name, busy_pages, free_pages, dirty_pages, all_pages FROM orioledb_page_stats()", "pool_name",
                             ["busy_pages", "free_pages", "dirty_pages", "all_pages"]),
    "orioledb_undo": _query("SELECT undo_type, undo_size FROM orioledb_undo_size()", "undo_type", ["undo_size"]),
}

def _within(value, low, high):
    return low if value < low else (high if value > high else value)

def engine(version = "beta19-pg17", settings = {}, clients = 100, data = None, wal = None, queries = 0):
    """The server every table of which is OrioleDB's, for patroni(engine = ...).
    settings: the test's own, over the ones that fit the machine. data, wal:
    the disks patroni(...) got. queries: analytic ones at once, for a load
    that is not transactions."""
    major = version[version.rfind("-pg") + 3:]

    def memory(m):
        """MB of its buffers: the tables' pages and their undo log."""
        ram, cpu = int(m.hardware.ram_gb * 1024), int(m.hardware.cpu)
        pages = ram * 30 // 100 // 128 * 128
        slots = clients + 30 + 2 * cpu + 25
        return pages, _within(pages // 16, (slots * 11 + 79) // 80, 1024)

    # The heap's 256 MB and three small pools of 8 MB lie beside them.
    whole = lambda m: memory(m)[0] + memory(m)[1] + 280

    def tuned(m):
        cpu, (pages, undo) = int(m.hardware.cpu), memory(m)
        own = {
            # The heap keeps the catalogs only; the tables live in main_buffers.
            "shared_buffers": "256MB", "orioledb.main_buffers": "%dMB" % pages, "orioledb.undo_buffers": "%dMB" % undo,
            "orioledb.xid_buffers": "8MB", "orioledb.free_tree_buffers": "8MB", "orioledb.catalog_buffers": "8MB",
            "orioledb.bgwriter_num_workers": _within(cpu // 4, 1, 4), "orioledb.checkpoint_completion_ratio": 1.0,
            "max_worker_processes": 2 * cpu if cpu > 6 else 12, "max_parallel_workers": cpu,
            # A standby and a restart replay rows by key, each worker its share.
            "orioledb.recovery_pool_size": _within(cpu // 2, 3, 32), "orioledb.recovery_idx_pool_size": _within(cpu // 4, 3, 16),
            # A long query ended its backend inside LLVM.
            "jit": "off", "shared_preload_libraries": "'orioledb,pg_stat_statements'",
        }
        if queries:
            own.update(analytic(m, major, queries, whole(m)))
        return settings_of(m, major, clients, data, dict(own, **settings), wal = wal)

    return struct(
        settings = tuned, locale = _locale, init = _init, flags = _flags, queries = dict(queries_of(major), **_queries),
        huge_pages = lambda m: whole(m) * 11 // 20 + 64, version = version,
        image = "registry.stroppy.io/stroppy-io/patroni:orioledb-%s-4.1.5@%s" % (version, _patroni_images[version]) if version in _patroni_images else None,
        bin_dir = "/usr/local/bin", rewind = False,  # it copies every table of the engine whole
    )

def orioledb(on, key = "orioledb", version = "beta19-pg17", settings = {}, clients = 100, data = None, queries = 0):
    """on: one machine. The rest as engine(...) takes it."""
    own = engine(version, settings, clients, data, queries = queries)
    made = server_of(key, on, "orioledb/orioledb:" + version, own.settings, init = own.init, locale = own.locale, data = data, flags = own.flags, queries = own.queries)
    return product(made.service, PORT, protocol = "postgres", items = made.exporter, on = on, huge_pages = own.huge_pages)
