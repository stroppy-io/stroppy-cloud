# What postgres_exporter does not ask, asked of the coordinator by queries of
# our own: it knows of every segment, and its `gp_dist_random` asks them all
# at once. A name of a metric is the namespace and the column.
def _query(sql, labels, counters = [], gauges = []):
    columns = [(name, "LABEL") for name in labels] + [(name, "COUNTER") for name in counters] + [(name, "GAUGE") for name in gauges]
    return {"query": " ".join([line.strip() for line in sql.split("\n") if line.strip()]),
            "metrics": [{name: {"usage": usage, "description": name.replace("_", " ")}} for name, usage in columns]}

_COMMON = {
    # Is a segment up, in step with its mirror, and still in its own role.
    "gp_segment": _query("""
        SELECT content, preferred_role, hostname, port, (status = 'u')::int AS up, (mode = 's')::int AS synced, (role <> preferred_role)::int AS switched
        FROM gp_segment_configuration
        """, ["content", "preferred_role", "hostname", "port"], [], ["up", "synced", "switched"]),
    # The coordinator's own counters are of the coordinator only.
    "gp_segment_db": _query("""
        SELECT gp_segment_id, pg_stat_get_db_xact_commit(oid) AS xact_commit, pg_stat_get_db_xact_rollback(oid) AS xact_rollback,
               pg_stat_get_db_blocks_hit(oid) AS blks_hit, pg_stat_get_db_blocks_fetched(oid) - pg_stat_get_db_blocks_hit(oid) AS blks_read,
               pg_stat_get_db_tuples_returned(oid) AS tup_returned, pg_stat_get_db_temp_bytes(oid) AS temp_bytes, pg_stat_get_db_temp_files(oid) AS temp_files
        FROM gp_dist_random('pg_database') WHERE datname = 'stroppy'
        """, ["gp_segment_id"], ["xact_commit", "xact_rollback", "blks_hit", "blks_read", "tup_returned", "temp_bytes", "temp_files"]),
    # What the running queries have spilled to the disks.
    "gp_spill": _query("SELECT segid, sum(size) AS bytes, sum(numfiles) AS files FROM gp_toolkit.gp_workfile_usage_per_segment GROUP BY segid",
                       ["segid"], [], ["bytes", "files"]),
    # How many statements the queue runs and how many it keeps waiting.
    "gp_queue": _query("""
        SELECT rsqname, rsqcountlimit AS "limit", rsqcountvalue AS running, rsqwaiters AS waiting, rsqholders AS holding FROM pg_resqueue_status
        """, ["rsqname"], [], ["limit", "running", "waiting", "holding"]),
}

_mirror = """
        SELECT gp_segment_id, application_name, state, sync_state, %s(%s) AS replay_lag_bytes FROM gp_stat_replication
        """
_MODERN = {
    "gp_mirror": _query(_mirror % ("pg_wal_lsn_diff", "sent_lsn, replay_lsn"), ["gp_segment_id", "application_name", "state", "sync_state"], [], ["replay_lag_bytes"]),
}
_LEGACY = {
    "gp_mirror": _query(_mirror % ("pg_xlog_location_diff", "sent_location, replay_location"), ["gp_segment_id", "application_name", "state", "sync_state"],
                        [], ["replay_lag_bytes"]),
    # The exporter's own query names columns PostgreSQL 9.4 has not: this one takes its place.
    "pg_stat_activity": _query("""
        SELECT datname, state, usename, application_name, coalesce(waiting_reason, '') AS waiting_reason, count(*) AS count,
               coalesce(max(extract(epoch FROM now() - xact_start)), 0) AS max_tx_duration
        FROM pg_stat_activity GROUP BY 1, 2, 3, 4, 5
        """, ["datname", "state", "usename", "application_name", "waiting_reason"], [], ["count", "max_tx_duration"]),
}

# Cloudberry has settings without a description. The exporter reads one, fails
# and drops every query of ours with it, so there its own reading is off and
# this one takes its place.
_SETTINGS = {
    "gp_setting": _query("""
        SELECT name, CASE setting WHEN 'on' THEN 1 WHEN 'off' THEN 0 ELSE setting::float8 END AS value
        FROM pg_settings WHERE vartype IN ('bool', 'integer', 'real')
        """, ["name"], [], ["value"]),
}

def exporter_flags(engine):
    return ["--disable-settings-metrics"] if engine == "cloudberry" else []

def settings_of(engine):
    """Asked of every host's exporter, not of the coordinator's alone."""
    return _SETTINGS if engine == "cloudberry" else {}

def queries_of(engine, legacy):
    """legacy: the forks of Greenplum 6, on PostgreSQL 9.4."""
    out = dict(_COMMON)
    out.update(_LEGACY if legacy else _MODERN)
    out.update(settings_of(engine))
    return out
