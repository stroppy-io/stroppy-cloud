pack(
    name = "stroppy/warehousepg",
    version = "0.1.18",
    abi = 1,
    description = "WarehousePG 6 and 7: one coordinator and primary segments, without mirrors.",
    deps = {"stroppy/mpp@v0": "0.1.18"},
    exports = ["warehousepg.star"],
)
