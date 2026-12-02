# stroppy/std: helpers of the domain over the core primitives. Plain
# Starlark: nothing here behaves beyond @test, @stand and @source, and
# using it is optional.
pack(
    name = "stroppy/std",
    version = "0.12.0",
    abi = 1,
    exports = ["stroppy.star", "pages.star"],
)
