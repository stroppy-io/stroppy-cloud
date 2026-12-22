load("@testing", "t")
load("tpcds_trino_s3.star", "STORAGES", "tpcds_trino_s3")

def test_every_storage_stands_on_the_same_stand():
    for name in STORAGES:
        st = t.stand(tpcds_trino_s3, inputs = {"storage": name})
        t.eq([len(r.all()) for r in [st.storage, st.engine, st.runner]], [4, 3, 1])
        t.eq([getattr(st, name).count, st.bucket_warehouse.count, st.trino.count], [4, 1, 3])
