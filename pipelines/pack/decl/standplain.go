package decl

import (
	"sort"
	"strconv"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

// StandPlain is the plain, stable form of a stand declaration: lambdas and
// lazy references appear as their kind, not their value; machines is the
// binder's list per role (nil before binding).
func StandPlain(stand *abi.Stand, machines func(role string) []starlark.Value) map[string]any {
	if machines == nil {
		machines = func(string) []starlark.Value { return nil }
	}

	out := map[string]any{
		"roles": rolesPlain(stand, machines), "services": servicesPlain(stand.Services), "jobs": jobsPlain(stand.Jobs),
		"hosts": hostsPlain(stand.Hosts), "links": linksPlain(stand.Links),
	}

	// A stand without provider resources keeps its plain form as it was.
	if len(stand.Resources) > 0 {
		out["resources"] = resourcesPlain(stand.Resources)
	}

	return out
}

func rolesPlain(stand *abi.Stand, machines func(role string) []starlark.Value) []any {
	out := make([]any, 0, len(stand.Roles))

	for _, role := range stand.Roles {
		out = append(out, map[string]any{
			argKey: role.Key, "count": Plain(role.Count),
			"generator": role.Load, "labels": role.Labels, "disks": disksJSON(role.Disks),
			"machines": MachinesJSON(machines(role.Key)),
		})
	}

	return out
}

// containerPlain is a service or a job with the settings every container
// takes.
func containerPlain(
	key string, on *abi.Selector, image string, cmd starlark.Value, args []string, env, files starlark.Value,
	after []abi.Named, entrypoint []string, mounts map[string]string, ulimits map[string]int64, shmSizeMB int64,
	securityOpt []string,
) map[string]any {
	entry := map[string]any{
		argKey: key, "on": SelectorJSON(on), "image": image, "cmd": Plain(cmd),
		"args": args, "env": Plain(env), argFiles: Plain(files), "after": NamedJSON(after),
	}

	if len(entrypoint) > 0 {
		entry["entrypoint"] = entrypoint
	}

	putContainerSettings(entry, mounts, ulimits, shmSizeMB, securityOpt)

	return entry
}

func servicesPlain(services []*abi.Service) []any {
	out := make([]any, 0, len(services))

	for _, svc := range services {
		entry := containerPlain(svc.Key, svc.On, svc.Image, svc.Cmd, svc.Args, svc.Env, svc.Files, svc.After,
			svc.Entrypoint, svc.Mounts, svc.Ulimits, svc.ShmSizeMB, svc.SecurityOpt)
		entry["ports"], entry["ready"], entry["logs"], entry["scrape"] = PortsJSON(svc.Ports),
			Plain(svc.Ready), svc.Logs, svc.Scrape

		if svc.Restart != "" {
			entry["restart"] = svc.Restart
		}

		out = append(out, entry)
	}

	return out
}

func jobsPlain(jobs []*abi.Job) []any {
	out := make([]any, 0, len(jobs))

	for _, job := range jobs {
		out = append(out, containerPlain(job.Key, job.On, job.Image, job.Cmd, job.Args, job.Env, job.Files, job.After,
			job.Entrypoint, job.Mounts, job.Ulimits, job.ShmSizeMB, job.SecurityOpt))
	}

	return out
}

func hostsPlain(hosts []*abi.HostSetting) []any {
	out := make([]any, 0, len(hosts))

	for _, host := range hosts {
		entry := map[string]any{
			"kind": host.Kind, "on": SelectorJSON(host.On), "values": host.Values, "path": host.Path,
			"value": host.Value, "mode": host.Mode, "owner": host.Owner, fieldName: host.Name,
			"enable": host.Enable, "source": host.Source, "fstype": host.FSType, "opts": host.Opts,
		}

		if host.ValuesFn != nil {
			entry["values_fn"] = Plain(host.ValuesFn)
		}

		out = append(out, entry)
	}

	return out
}

func linksPlain(links []*abi.Link) []any {
	out := make([]any, 0, len(links))

	for _, link := range links {
		entry := map[string]any{"from": link.From.Name(), "to": link.To.Name()}
		// What a link says beyond its ends: a golden of a plain one stays short.
		if link.Protocol != "" && link.Protocol != protocolTCP {
			entry["protocol"] = link.Protocol
		}

		if link.Port != 0 {
			entry["port"] = link.Port
		}

		if link.Label != "" {
			entry["label"] = link.Label
		}

		if link.Local {
			entry["local"] = true
		}

		out = append(out, entry)
	}

	return out
}

func resourcesPlain(resources []*abi.Resource) []any {
	out := make([]any, 0, len(resources))

	for _, resource := range resources {
		out = append(out, map[string]any{"type": resource.Type, argKey: resource.Key})
	}

	return out
}

func disksJSON(disks []*abi.DiskDecl) []any {
	out := make([]any, 0, len(disks))
	for _, disk := range disks {
		row := map[string]any{argKey: disk.Key, "cls": disk.Cls, fieldMount: disk.Mount, "fs": disk.FS}
		if !builtins.IsNone(disk.Need) {
			row["need"] = Plain(disk.Need)
		}

		out = append(out, row)
	}

	return out
}

// MachinesJSON lists machines by name and address.
func MachinesJSON(values []starlark.Value) []any {
	out := []any{}

	for _, value := range values {
		machine, ok := builtins.AsObject(value, abi.TMachine)
		if !ok {
			continue
		}

		name, _ := starlark.AsString(machine.Field(fieldName))
		addr, _ := starlark.AsString(machine.Field("ip"))
		out = append(out, map[string]any{fieldName: name, "ip": addr})
	}

	return out
}

// SelectorJSON names a selection: the role, role.first() or role.rest().
func SelectorJSON(sel *abi.Selector) string {
	switch {
	case sel == nil:
		return pickerAll
	case sel.First:
		return sel.Role.Key + ".first()"
	case sel.Rest:
		return sel.Role.Key + ".rest()"
	case sel.Index >= 0:
		return sel.Role.Key + ".at(" + strconv.Itoa(sel.Index) + ")"
	}

	return sel.Role.Key
}

// NamedJSON lists the keys of named references, sorted.
func NamedJSON(named []abi.Named) []string {
	out := make([]string, 0, len(named))
	for _, n := range named {
		out = append(out, n.Key)
	}

	sort.Strings(out)

	return out
}

// PortsJSON lists ports sorted.
func PortsJSON(ports []int) []int {
	out := make([]int, len(ports))
	copy(out, ports)
	sort.Ints(out)

	return out
}

// Plain renders a value as a golden sees it: a literal as itself, a
// function as "fn", a lazy reference as "ref".
func Plain(value starlark.Value) any {
	if builtins.IsNone(value) {
		return nil
	}

	switch val := value.(type) {
	case *builtins.Duration:
		return val.D.String()
	case *starlark.Function:
		return "fn"
	case *starlark.Builtin:
		return "fn"
	case *builtins.Object:
		switch val.Type() {
		case abi.TRef, abi.TSelector:
			return "ref"
		}

		return val.String()
	}

	if plain, err := builtins.Go(value); err == nil {
		return plain
	}

	return Text(value)
}

// putContainerSettings adds a container's settings to its plain form when
// it has them: a stand without them keeps its golden as it was.
func putContainerSettings(
	entry map[string]any, mounts map[string]string, ulimits map[string]int64, shmMB int64, security []string,
) {
	if len(mounts) > 0 {
		entry["mounts"] = mounts
	}

	if len(ulimits) > 0 {
		entry["ulimits"] = ulimits
	}

	if shmMB > 0 {
		entry["shm_size_mb"] = shmMB
	}

	if len(security) > 0 {
		entry["security_opt"] = security
	}
}
