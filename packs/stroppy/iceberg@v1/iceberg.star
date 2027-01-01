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

def through(catalog, door):
    """The catalog as an engine is given it: behind a proxy on the machine that
    asks. catalog: a product with the facts warehouse and ready, what finishes
    before it serves."""
    return struct(service = door.service, port = door.port, protocol = "http", on = door.on, warehouse = catalog.warehouse, ready = catalog.ready)

def address_of(catalog):
    """The same for an engine, which asks its own machine."""
    return address("127.0.0.1", catalog.warehouse)
