load("stroppy/mpp@v0/mpp.star", "mpp_engine")

warehousepg = mpp_engine("WarehousePG", {
    "7.6.1": struct(tag = "warehousepg:7.6.1-whpg", legacy = False),
    "6.27.7": struct(tag = "warehousepg:6.27.7-whpg", legacy = True),
}, default = "7.6.1")
