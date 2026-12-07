load("@testing", "t")
load("external.star", "url", "simple_pg", "simple_ydb_grpc", "mysql_dsn_parts")

# Invented logins of a host that does not exist: the old compiler's own examples.
PG_DSN = "postgres://test:example@db.internal:5432/bench"
MYSQL_DSN = "test:example@tcp(db.internal:3306)/bench"

# The exporter is declared by the PostgreSQL and MySQL tests only; the
# publication check reads one stand per test, so the field is read by name.
def test_postgres_exporter_on_the_runner():
    st = t.stand(simple_pg, inputs = {"dsn": PG_DSN})
    t.eq(len(st.runner.all()), 1)
    t.eq(getattr(st, "exporter", None).count, 1)
    t.eq(url(st, struct(dsn = PG_DSN)), PG_DSN)

def test_protocols_without_an_exporter_deploy_nothing():
    st = t.stand(simple_ydb_grpc, inputs = {"dsn": "grpc://db.internal:2136/Root/bench"})
    t.eq(len(st.runner.all()), 1)
    t.eq(getattr(st, "exporter", None), None)

def test_mysql_dsn_parts():
    parts = mysql_dsn_parts(MYSQL_DSN)
    t.eq(parts.user, "test")
    t.eq(parts.address, "db.internal:3306")
    t.eq(mysql_dsn_parts("postgres://no-tcp-form"), None)
