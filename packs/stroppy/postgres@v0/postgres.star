# PostgreSQL: versions, data volume, server settings from the hardware,
# exporter and log format.
versions = ["15", "16", "17", "18"]
exporter_image = "prom/postgres-exporter:v0.15.0"
log_format = "json"

def data_gb(env, warehouses):
    """Data volume of a TPC-C scale: half a GB per warehouse."""
    return warehouses * 0.5

def conf(i, hw):
    """postgresql.conf for one machine: a quarter of RAM as shared buffers."""
    return "\n".join([
        "shared_buffers = %dGB" % int(hw.ram_gb * 0.25),
        "max_connections = 500",
        "work_mem = 32MB",
        "synchronous_commit = on",
    ])

postgres = struct(
    versions = versions,
    exporter_image = exporter_image,
    log_format = log_format,
    data_gb = data_gb,
    conf = conf,
)
