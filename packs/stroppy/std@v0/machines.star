# The machines of an engine's roles: a size class and a data disk per role
# the launch may set, over the engine's own choice. Unset keeps what the
# engine picks (its fixed class, or the class it derives from the inputs).
load("@test", "input", "refusal", "refuse")

# A memory the launch fixes for the engine does not leave its machine the
# reserve the system needs.
buffer_too_large = refusal("buffer_too_large", params = ["buffer_mb", "ram_mb"])

def inputs(sized, disks = []):
    """The launch's machine fields: <role>_size for every role of `sized`,
    <role>_disk_gb for every role of `disks`."""
    out = [input.size(r + "_size", default = None, optional = True, group = "machines") for r in sized]
    out += [input.int(r + "_disk_gb", min = 10, max = 262144, optional = True, unit = "GB", group = "machines")
            for r in disks]
    return out

def size(i, role, default):
    """The role's size class: the launch's, else the engine's."""
    value = getattr(i, role + "_size", None)
    return default if value == None else value

def disk_gb(i, role):
    """The size the launch gives the role's data disk, in GB; None when it
    gives none. The disk names what the workload takes as its `need`: the
    size then, and the least one it may have — a smaller size the launch
    gave refuses it on that input, in words."""
    return getattr(i, role + "_disk_gb", None)

def fits(ram_mb, buffer_mb):
    """Whether a buffer leaves its machine a reserve for the system: a
    tenth of the RAM, at least 1 GB."""
    reserve = ram_mb // 10 if ram_mb // 10 > 1024 else 1024
    return buffer_mb <= ram_mb - reserve

def check_buffer(st, roles, buffer_mb):
    """Refuses the launch (buffer_too_large) when the buffer a machine of
    any of the roles takes does not fit it, by the role's size and memory
    profile in the launch's lineup. A role the stand lacks or leaves empty
    takes nothing."""
    for key in roles:
        r = getattr(st, key, None)
        if r == None or r.count == 0:
            continue
        ram_mb = int(st.env.ram_gb(r.size, r.mem) * 1024)
        if not fits(ram_mb, buffer_mb):
            refuse(buffer_too_large, buffer_mb = buffer_mb, ram_mb = ram_mb)

def host_of(role):
    """The label matcher of the host series (node_exporter) of a role's
    machines. A series carries no role: the platform names the exporter of a
    created machine `<run>-<role>-<n>-node-exporter`, and the matcher reads the
    role there. A brought machine under another name is not matched."""
    return 'graphene.entity=~"docker/.+-%s-[0-9]+-node-exporter"' % role

machines = struct(inputs = inputs, size = size, disk_gb = disk_gb, fits = fits, check_buffer = check_buffer, host_of = host_of)
