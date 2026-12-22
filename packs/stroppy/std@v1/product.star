# What every product answers, and how a test puts products together.
load("@stand", "link")

def to(other, protocol = None, port = None, label = None, local = False):
    """A connection to another product. local: to its instance on the same
    machine, what a config calls 127.0.0.1."""
    return struct(service = other.service, protocol = protocol or other.protocol, port = port or other.port, label = label, local = local)

def _link(start, t):
    return link(start, t.service, protocol = t.protocol, port = t.port, label = t.label, local = t.local)

def product(service, port, protocol = "tcp", items = [], talks = [], cluster = None, **facts):
    """One product on the stand.

    service: what others connect to, on `port`, speaking `protocol`. items:
    what comes with it (its exporter, its setup jobs). talks: to(...) of
    every product it was given: being handed one is the connection, and the
    topology needs no other word. cluster: struct(port, label) when its
    instances talk to each other."""
    links = [_link(service, t) for t in talks]
    if cluster != None:
        links.append(link(service, service, protocol = protocol, port = cluster.port, label = cluster.label))
    return struct(service = service, port = port, protocol = protocol, items = [service] + items + links, **facts)

def assemble(roles, products, generator = None, talks = [], extra = []):
    """The stand's list: the roles, everything the products brought, whom
    the load generator talks to, and the test's own items."""
    out = list(roles) + list(extra)
    for one in products:
        out += one.items
    return out + [_link(generator, t) for t in talks]
