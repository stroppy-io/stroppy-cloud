# pg-noop: answers PostgreSQL's protocol and stores nothing. What a load
# shows on it is the ceiling of the load itself.
load("@stand", "service")
load("stroppy/postgres@v1", postgres_client = "client")
load("stroppy/std@v1", "product")

VERSION = "0.2.0"
PORT = 5432
client = postgres_client

def url(host, port = PORT):
    return "postgresql://postgres@%s:%d/postgres?sslmode=disable" % (host, port)

def pg_noop(on, key = "pg_noop"):
    """on: a role. It has no metrics of its own: the machine's tell the rest."""
    server = service(
        key, on = on, image = "registry.stroppy.io/stroppy-io/pg-noop@sha256:ac8e348c2f95d9d11aef56cb010717474b92a1fefe4010c5e3e78f23ab5a6598", ports = [PORT],
        env = {"PGNOOP_HOST": "0.0.0.0", "PGNOOP_PORT": str(PORT)}, ready = ["nc", "-z", "127.0.0.1", str(PORT)], restart = "always",
        # It serves over io_uring, which Docker's profile refuses.
        security_opt = ["seccomp=unconfined"], ulimits = {"memlock": -1, "nofile": 1048576},
    )
    return product(server, PORT, protocol = "postgres", on = on)
