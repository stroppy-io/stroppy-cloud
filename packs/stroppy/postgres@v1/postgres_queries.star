# What postgres_exporter does not ask, asked by queries of our own. A name of
# a metric is the namespace and the column. `since`: the major its view came
# with; the exporter's own `runonserver` does nothing in 0.18.1.
def _query(sql, labels, counters = [], gauges = [], since = 10):
    columns = [(name, "LABEL") for name in labels] + [(name, "COUNTER") for name in counters] + [(name, "GAUGE") for name in gauges]
    out = {"query": " ".join([line.strip() for line in sql.split("\n") if line.strip()]),
           "metrics": [{name: {"usage": usage, "description": name.replace("_", " ")}} for name, usage in columns]}
    return struct(since = since, query = out)

_io = ["reads", "read_time", "writes", "write_time", "writebacks", "writeback_time", "extends", "extend_time", "hits", "evictions", "reuses", "fsyncs", "fsync_time"]

_ALL = {
    # Who reads and writes, and why: a backend, the checkpointer, a vacuum.
    "pg_stat_io": _query("""
        SELECT backend_type, object, context, %s FROM pg_stat_io
        WHERE coalesce(reads, 0) + coalesce(writes, 0) + coalesce(extends, 0) + coalesce(hits, 0) + coalesce(fsyncs, 0) > 0
        """ % ", ".join(["coalesce(%s, 0) AS %s" % (name, name) for name in _io]), ["backend_type", "object", "context"], _io, since = 16),
    "pg_stat_wal": _query("SELECT wal_records AS records, wal_fpi AS full_page_images, wal_bytes AS bytes, wal_buffers_full AS buffers_full FROM pg_stat_wal",
                          [], ["records", "full_page_images", "bytes", "buffers_full"], since = 14),
    "pg_stat_slru": _query("SELECT name, blks_hit, blks_read, blks_written, flushes FROM pg_stat_slru", ["name"],
                           ["blks_hit", "blks_read", "blks_written", "flushes"], since = 13),
    # Where a commit waits for a standby: its write, its flush, its replay.
    "pg_standby": _query("""
        SELECT application_name, client_addr::text AS client_addr, state, sync_state,
               coalesce(extract(epoch FROM write_lag), 0) AS write_lag_seconds, coalesce(extract(epoch FROM flush_lag), 0) AS flush_lag_seconds,
               coalesce(extract(epoch FROM replay_lag), 0) AS replay_lag_seconds, pg_wal_lsn_diff(sent_lsn, replay_lsn) AS replay_lag_bytes
        FROM pg_stat_replication
        """, ["application_name", "client_addr", "state", "sync_state"], [],
                         ["write_lag_seconds", "flush_lag_seconds", "replay_lag_seconds", "replay_lag_bytes"], since = 10),
    # The exporter counts the sessions of clients only.
    "pg_background": _query("""
        SELECT backend_type, coalesce(wait_event_type, 'none') AS wait_event_type, coalesce(wait_event, 'none') AS wait_event, count(*) AS processes
        FROM pg_stat_activity WHERE backend_type <> 'client backend' GROUP BY 1, 2, 3
        """, ["backend_type", "wait_event_type", "wait_event"], [], ["processes"], since = 10),
    "pg_stat_database_sessions": _query("""
        SELECT datname, sessions, session_time, active_time, idle_in_transaction_time, sessions_abandoned, sessions_fatal, sessions_killed,
               coalesce(checksum_failures, 0) AS checksum_failures
        FROM pg_stat_database WHERE datname IS NOT NULL
        """, ["datname"], ["sessions", "session_time", "active_time", "idle_in_transaction_time", "sessions_abandoned", "sessions_fatal",
                           "sessions_killed", "checksum_failures"], since = 14),
    "pg_stat_index": _query("SELECT relname, indexrelname, idx_scan, idx_tup_read, idx_tup_fetch FROM pg_stat_user_indexes",
                            ["relname", "indexrelname"], ["idx_scan", "idx_tup_read", "idx_tup_fetch"]),
    # The hundred statements the exporter shows too, by what they read, spill and log.
    "pg_statement": _query("""
        SELECT queryid::text AS queryid, sum(shared_blks_hit) AS shared_blks_hit, sum(shared_blks_read) AS shared_blks_read,
               sum(shared_blks_dirtied) AS shared_blks_dirtied, sum(shared_blks_written) AS shared_blks_written,
               sum(temp_blks_read) AS temp_blks_read, sum(temp_blks_written) AS temp_blks_written, sum(wal_bytes) AS wal_bytes, sum(wal_fpi) AS wal_fpi
        FROM pg_stat_statements WHERE queryid IS NOT NULL GROUP BY queryid ORDER BY sum(total_exec_time) DESC LIMIT 100
        """, ["queryid"], ["shared_blks_hit", "shared_blks_read", "shared_blks_dirtied", "shared_blks_written", "temp_blks_read", "temp_blks_written",
                           "wal_bytes", "wal_fpi"], since = 13),
    "pg_load_copy": _query("""
        SELECT relid::regclass::text AS relname, sum(bytes_processed) AS bytes_processed, sum(tuples_processed) AS tuples_processed, count(*) AS running
        FROM pg_stat_progress_copy GROUP BY 1
        """, ["relname"], [], ["bytes_processed", "tuples_processed", "running"], since = 14),
    "pg_load_index": _query("""
        SELECT relid::regclass::text AS relname, index_relid::regclass::text AS indexrelname, phase, blocks_done, blocks_total, tuples_done, tuples_total
        FROM pg_stat_progress_create_index
        """, ["relname", "indexrelname", "phase"], [], ["blocks_done", "blocks_total", "tuples_done", "tuples_total"], since = 12),
}

def queries_of(major):
    """What to ask a server of this major: name -> query of the exporter's file."""
    return {name: _ALL[name].query for name in _ALL if _ALL[name].since <= int(major)}
