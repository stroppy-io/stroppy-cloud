# A database that runs elsewhere: nothing is raised for it, the machine of
# the load only reads its metrics.
load("@test", "input")
load("stroppy/protocols@v1", "CLIENTS", "exporter")

def fields(when = None):
    """The fields that name it. when: the test's own condition to show them."""
    return struct(
        dsn = input.string("dsn", min_len = 3, max_len = 4096, secret = True, when = when),
        # It is not ours: its tables go only when the launch says so.
        drop_tables = input.bool("drop_tables", default = False, when = when),
    )

def external(on, protocol, dsn, key = "external"):
    """on: the machine that reads its metrics, the load's own."""
    return struct(items = exporter(protocol, key, on, dsn))

def client(protocol, drop_tables = False):
    """How stroppy speaks to it, leaving its tables where they are."""
    speaks = CLIENTS[protocol]
    return struct(driver = speaks.driver, pool = speaks.pool, options = speaks.options, keeps = [] if drop_tables else ["drop_schema"])
