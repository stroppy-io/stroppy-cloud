load("@testing", "t")
load("custom.star", "url", "simple_pg", "simple_mysql", "simple_ydb_grpc")

# The exporter is declared by the PostgreSQL and MySQL tests only; the
# publication check reads one stand per test, so the field is read by name.
def test_the_image_and_its_exporter_on_every_db_machine():
    st = t.stand(simple_pg, inputs = {"nodes": 2})
    t.eq(len(st.db.all()), 2)
    t.eq(st.custom.count, 2)
    t.eq(getattr(st, "exporter", None).count, 2)
    t.eq(url(st, struct(url = "", user = "stroppy", password = "stroppy", protocol = "pg", port = 5432, database = "stroppy")),
         "postgresql://stroppy:stroppy@%s:5432/stroppy?sslmode=disable" % st.custom.first().ip)

def test_the_url_the_launch_gives_wins():
    st = t.stand(simple_ydb_grpc, inputs = {"url": "grpc://elsewhere:2136/Root/x", "database": "/Root/x"})
    t.eq(url(st, struct(url = "grpc://elsewhere:2136/Root/x")), "grpc://elsewhere:2136/Root/x")
    t.eq(url(st, struct(url = "", user = "", password = "", protocol = "ydb_grpc", port = 2136, database = "/Root/x")),
         "grpc://%s:2136/Root/x" % st.custom.first().ip)

def test_a_mysql_image_gets_the_mysqld_exporter():
    st = t.stand(simple_mysql, inputs = {"port": 3306})
    t.eq(getattr(st, "exporter", None).count, 1)
    t.eq(url(st, struct(url = "", user = "u", password = "", protocol = "mysql", port = 3306, database = "bench")),
         "u@tcp(%s:3306)/bench?interpolateParams=true" % st.custom.first().ip)
