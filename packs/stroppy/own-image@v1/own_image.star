# A database from the launch's own image: the platform knows only what the
# launch says of it.
load("@stand", "service")
load("@test", "input")
load("stroppy/protocols@v1", "CLIENTS", "address", "exporter")
load("stroppy/std@v1", "product")

def fields(when = None):
    """The fields that describe it. when: the test's own condition to show
    them. Without a change it is PostgreSQL from its official image."""
    return struct(
        image = input.string("image", min_len = 1, max_len = 256, default = "postgres:17", facet = "system", when = when),
        port = input.int("image_port", min = 1, max = 65535, default = 5432, when = when),
        user = input.string("image_user", max_len = 128, default = "stroppy", when = when),
        password = input.string("image_password", max_len = 256, default = "stroppy", secret = True, when = when),
        base = input.string("image_base", max_len = 256, default = "stroppy", when = when),
        env = input.map("image_env", input.string("value", max_len = 4096, secret = True), default = {"POSTGRES_USER": "stroppy", "POSTGRES_PASSWORD": "stroppy", "POSTGRES_DB": "stroppy"}, when = when),
        cmd = input.list("image_cmd", input.string("word", max_len = 4096), default = [], when = when),
        data = input.string("image_data", max_len = 256, pattern = "^(/[A-Za-z0-9._-]+)*$", default = "/var/lib/postgresql/data", when = when),
        ready = input.string("image_ready", max_len = 1024, default = "pg_isready -h 127.0.0.1 -U stroppy -d stroppy", when = when),
        metrics = input.string("image_metrics", max_len = 256, pattern = "^(:[0-9]{1,5}/.*)?$", default = "", when = when),
    )

def own_image(on, protocol, i, data = None, key = "own_image"):
    """i: the launch's inputs, with those of fields(...). data: the disk of `on`."""
    server = service(
        key, on = on, image = i.image, ports = [i.image_port], restart = "always", ulimits = {"nofile": 1048576}, shm_size_mb = 4096,
        env = i.image_env, cmd = i.image_cmd or None, ready = ["CMD-SHELL", i.image_ready] if i.image_ready else None,
        mounts = {i.image_data: data + "/" + key} if data and i.image_data else {}, scrape = i.image_metrics or None,
    )
    local = address(protocol, "127.0.0.1", i.image_port, i.image_user, i.image_password, i.image_base)
    return product(server, i.image_port, protocol = protocol, on = on, client = CLIENTS[protocol],
                   items = [] if i.image_metrics else exporter(protocol, key, on, local, server = server, port = i.image_port))

def own_url(protocol, i, host):
    return address(protocol, host, i.image_port, i.image_user, i.image_password, i.image_base)
