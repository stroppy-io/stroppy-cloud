# YDB as a service of Yandex Cloud: the run orders the database and deletes
# it with its machines. The cloud's own console has its metrics.
load("@provider/yandex", "ydb_dedicated", "ydb_serverless")
load("@test", "input")

_key = "database"

# The token of the run's profile: the platform hands it to stroppy.
client = struct(driver = "ydb", pool = "sql", options = {}, managed = _key)

fields = struct(
    preset = input.string("preset", min_len = 1, max_len = 64, pattern = "^[a-z0-9][a-z0-9-]*$", default = "medium", facet = "system"),
    nodes = input.int("nodes", min = 1, max = 64, default = 3, facet = "system"),
    storage_groups = input.int("storage_groups", min = 1, max = 1024, default = 2),
    storage_gb = input.int("storage_gb", min = 1, max = 100000, default = 50, facet = "system"),
    request_units = input.int("request_units", min = 0, max = 1000000, default = 0, facet = "system"),
)

def dedicated(preset = "medium", nodes = 3, storage_groups = 2, zones = 2):
    """A database on machines of its own. preset: their size, in the cloud's names."""
    return struct(items = [ydb_dedicated(_key, resource_preset_id = preset, node_count = nodes, storage_groups = storage_groups, zones = zones)])

def serverless(storage_gb = 50, request_units = 0):
    """A database paid by request. request_units: the ceiling per second, none at 0."""
    return struct(items = [ydb_serverless(_key, storage_size_limit_gb = storage_gb, throttling_rcu_limit = request_units)])

def url(st):
    return getattr(st, _key).endpoint
