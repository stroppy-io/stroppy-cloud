package decl

import (
	"sort"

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

	out := map[string]any{}

	roles := make([]any, 0, len(stand.Roles))
	for _, role := range stand.Roles {
		roles = append(roles, map[string]any{
			argKey: role.Key, "count": Plain(role.Count), "size": role.Size, "mem": role.Mem,
			"generator": role.Load, "labels": role.Labels, "disks": disksJSON(role.Disks),
			"machines": MachinesJSON(machines(role.Key)),
		})
	}

	services := make([]any, 0, len(stand.Services))
	for _, svc := range stand.Services {
		services = append(services, map[string]any{
			argKey: svc.Key, "on": SelectorJSON(svc.On), "image": svc.Image, "ports": PortsJSON(svc.Ports),
			"cmd": Plain(svc.Cmd), "args": svc.Args, "env": Plain(svc.Env), argFiles: Plain(svc.Files),
			"ready": Plain(svc.Ready), "logs": svc.Logs, "scrape": svc.Scrape, "after": NamedJSON(svc.After),
		})
	}

	jobs := make([]any, 0, len(stand.Jobs))
	for _, job := range stand.Jobs {
		jobs = append(jobs, map[string]any{
			argKey: job.Key, "on": SelectorJSON(job.On), "image": job.Image, "cmd": Plain(job.Cmd),
			"args": job.Args, "env": Plain(job.Env), argFiles: Plain(job.Files), "after": NamedJSON(job.After),
		})
	}

	hosts := make([]any, 0, len(stand.Hosts))
	for _, host := range stand.Hosts {
		hosts = append(hosts, map[string]any{
			"kind": host.Kind, "on": SelectorJSON(host.On), "values": host.Values, "path": host.Path,
			"value": host.Value, "mode": host.Mode, "owner": host.Owner, "name": host.Name,
			"enable": host.Enable, "source": host.Source, "fstype": host.FSType, "opts": host.Opts,
		})
	}

	links := make([]any, 0, len(stand.Links))
	for _, link := range stand.Links {
		links = append(links, map[string]any{"from": link.From.Key, "to": link.To.Key})
	}

	out["roles"], out["services"], out["jobs"], out["hosts"], out["links"] = roles, services, jobs, hosts, links

	return out
}

func disksJSON(disks []*abi.DiskDecl) []any {
	out := make([]any, 0, len(disks))
	for _, disk := range disks {
		out = append(out, map[string]any{argKey: disk.Key, "gb": Plain(disk.GB), "cls": disk.Cls, "mount": disk.Mount})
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

		name, _ := starlark.AsString(machine.Field("name"))
		addr, _ := starlark.AsString(machine.Field("ip"))
		out = append(out, map[string]any{"name": name, "ip": addr})
	}

	return out
}

// SelectorJSON names a selection: the role, role.first() or role.rest().
func SelectorJSON(sel *abi.Selector) string {
	switch {
	case sel == nil:
		return "all"
	case sel.First:
		return sel.Role.Key + ".first()"
	case sel.Rest:
		return sel.Role.Key + ".rest()"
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

	return value.String()
}
