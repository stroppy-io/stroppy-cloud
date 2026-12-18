pack(
    name = "stroppy/ydb-managed",
    version = "0.1.13",
    abi = 1,
    deps = {"stroppy/std@v0": "0.12.13"},
    exports = ["ydb_managed.star"],
    locales = "locales",
    description = "Dedicated and serverless YDB allocated by the selected Yandex Cloud profile.",
)
