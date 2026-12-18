# What an engine asks of the machines the launch gives its roles: a package
# names no machine, it reads the one it got (st.<role>.ram_gb,
# env.machine(role)) and refuses a launch whose machine cannot hold it.
load("@test", "refusal", "refuse")

# A memory the launch fixes for the engine does not leave its machine the
# reserve the system needs.
buffer_too_large = refusal("buffer_too_large", params = ["buffer_mb", "ram_mb"])

def fits(ram_mb, buffer_mb):
    """Whether a buffer leaves its machine a reserve for the system: a
    tenth of the RAM, at least 1 GB."""
    reserve = ram_mb // 10 if ram_mb // 10 > 1024 else 1024
    return buffer_mb <= ram_mb - reserve

def check_buffer(st, roles, buffer_mb):
    """Refuses the launch (buffer_too_large) when the buffer a machine of
    any of the roles takes does not fit it, by the least RAM of the role's
    machines. A role the stand lacks, leaves empty or whose RAM is unknown
    (a brought machine without facts) is not checked."""
    for key in roles:
        r = getattr(st, key, None)
        if r == None or r.count == 0 or r.ram_gb == None:
            continue
        ram_mb = int(r.ram_gb * 1024)
        if not fits(ram_mb, buffer_mb):
            refuse(buffer_too_large, buffer_mb = buffer_mb, ram_mb = ram_mb)

def host_of(role):
    """The label matcher of the host series (node_exporter) of a role's
    machines. A series carries no role: the platform names the exporter of a
    created machine `<run>-<role>-<n>-node-exporter`, and the matcher reads the
    role there. A brought machine under another name is not matched."""
    return 'graphene.entity=~"docker/.+-%s-[0-9]+-node-exporter"' % role

machines = struct(fits = fits, check_buffer = check_buffer, host_of = host_of)
