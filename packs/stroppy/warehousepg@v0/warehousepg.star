load("stroppy/mpp@v0/mpp.star", "mpp_engine")

warehousepg = mpp_engine("WarehousePG", {
    "7.6.1": struct(tag = "warehousepg:7.6.1-whpg@sha256:b2422dbd9dd63a75afa005befb2790191e1159bb81aa0c9d7636c28175b52329", legacy = False),
    "6.27.7": struct(tag = "warehousepg:6.27.7-whpg@sha256:369f735049b56e583a95673301f1461dfe82c823ddc40408443b9c5ec08c0017", legacy = True),
}, default = "7.6.1")
