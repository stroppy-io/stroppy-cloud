load("@testing", "t")
load("mpp.star", "cluster_files")


def _memory(files, role, key):
    conf = files["/etc/stroppy/mpp-gucs-%s.conf" % role]
    prefix = key + " = "
    return int([line[len(prefix):-2] for line in conf.split("\n") if line.startswith(prefix)][0])


def _check_statement_memory(coordinator_ram, segment_ram):
    coordinator = struct(ip = "10.0.0.2", hardware = struct(ram_gb = coordinator_ram, cpu = 8))
    segment = struct(ip = "10.0.0.3", machine = struct(hardware = struct(ram_gb = segment_ram, cpu = 8)))
    inputs = struct(tuning = "auto", optimizer = "orca", segments_per_host = 0)
    files = cluster_files(inputs, struct(vus = 1), coordinator, [segment], "10.0.0.4", False)
    statement = _memory(files, "coordinator", "statement_mem")
    t.eq(statement < _memory(files, "segments", "max_statement_mem"), True)
    t.eq(statement < _memory(files, "coordinator", "max_statement_mem"), True)
    t.eq(statement, _memory(files, "segments", "statement_mem"))
    return statement


def test_coordinator_memory_fits_the_dispatched_query_on_every_segment():
    t.eq(_check_statement_memory(32, 32), 5184)


def test_statement_memory_also_respects_a_smaller_coordinator():
    t.eq(_check_statement_memory(8, 128), 4146)
