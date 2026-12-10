# The machines of an engine's roles: a size class and a data disk per role
# the launch may set, over the engine's own choice. Unset keeps what the
# engine picks (its fixed class, or the class it derives from the inputs).
load("@test", "input")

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

def disk_gb(i, role, default):
    """The role's data disk: the launch's size in GB, else the engine's. A
    size below the engine's — the one it derives from the data the workload
    loads — fails the stand: the disk would fill up on the run."""
    value = getattr(i, role + "_disk_gb", None)
    if value == None:
        return default
    if value < default:
        fail("Disk of role %s: the workload takes %d GB, the launch gives %d" % (role, default, value))
    return value

machines = struct(inputs = inputs, size = size, disk_gb = disk_gb)
