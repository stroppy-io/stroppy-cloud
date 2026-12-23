# What every Iceberg REST catalog is to those who use it. A test makes one
# warehouse(...) of the catalog's package and hands it to the catalog, which
# keeps it, and to the loader and the engine, which open it.

def rest(port, path, bucket, prefix, scheme, name = None, credential = None, scope = None):
    """port, path: of the catalog's API. The tables lie in
    <scheme>://<bucket>/<prefix>. name: how a client asks for the warehouse, its
    place without one. credential, scope: of OAuth 2, None without it."""
    location = "%s://%s" % (scheme, "/".join([part for part in [bucket, prefix] if part]))
    return struct(port = port, path = path, bucket = bucket, prefix = prefix, scheme = scheme, location = location, name = name or location,
                  credential = credential, scope = scope)

def address(host, warehouse):
    """The address of the API at a host: the catalog's own or a proxy's."""
    return "http://%s:%d%s" % (host, warehouse.port, warehouse.path)

def address_of(catalog):
    """The same for an engine. A catalog is a product with the facts
    warehouse, ready (what finishes before it serves) and local: every machine
    that asks has a door to it of its own."""
    return address("127.0.0.1" if catalog.local else catalog.service.on(catalog.on).ip, catalog.warehouse)
