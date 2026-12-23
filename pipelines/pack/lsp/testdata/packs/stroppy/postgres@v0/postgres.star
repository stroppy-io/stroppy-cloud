# PostgreSQL: the versions a test may offer and the image of its exporter.
postgres = struct(
    versions = ["16", "17", "18"],
    exporter_image = "quay.io/prometheuscommunity/postgres-exporter:v0.18.1",
)
