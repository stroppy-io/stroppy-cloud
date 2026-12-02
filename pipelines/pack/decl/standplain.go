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
func StandPlain(st *abi.Stand, machines func(role string) []starlark.Value) map[string]any {
	if machines == nil {
		machines = func(string) []starlark.Value { return nil }
	}
	out := map[string]any{}
	roles := make([]any, 0, len(st.Roles))
	for _, r := range st.Roles {
		roles = append(roles, map[string]any{
			"key": r.Key, "count": Plain(r.Count), "size": r.Size, "mem": r.Mem, "generator": r.Load, "labels": r.Labels,
			"disks": disksJSON(r.Disks), "machines": MachinesJSON(machines(r.Key)),
		})
	}
	services := make([]any, 0, len(st.Services))
	for _, s := range st.Services {
		services = append(services, map[string]any{
			"key": s.Key, "on": SelectorJSON(s.On), "image": s.Image, "ports": PortsJSON(s.Ports), "cmd": Plain(s.Cmd), "args": s.Args,
			"env": Plain(s.Env), "files": Plain(s.Files), "ready": Plain(s.Ready), "logs": s.Logs, "scrape": s.Scrape, "after": NamedJSON(s.After),
		})
	}
	jobs := make([]any, 0, len(st.Jobs))
	for _, j := range st.Jobs {
		jobs = append(jobs, map[string]any{
			"key": j.Key, "on": SelectorJSON(j.On), "image": j.Image, "cmd": Plain(j.Cmd), "args": j.Args, "env": Plain(j.Env), "files": Plain(j.Files), "after": NamedJSON(j.After),
		})
	}
	hosts := make([]any, 0, len(st.Hosts))
	for _, h := range st.Hosts {
		hosts = append(hosts, map[string]any{"kind": h.Kind, "on": SelectorJSON(h.On), "values": h.Values, "path": h.Path, "value": h.Value, "mode": h.Mode, "owner": h.Owner, "name": h.Name, "enable": h.Enable, "source": h.Source, "fstype": h.FSType, "opts": h.Opts})
	}
	links := make([]any, 0, len(st.Links))
	for _, l := range st.Links {
		links = append(links, map[string]any{"from": l.From.Key, "to": l.To.Key})
	}
	out["roles"], out["services"], out["jobs"], out["hosts"], out["links"] = roles, services, jobs, hosts, links
	return out
}

func disksJSON(ds []*abi.DiskDecl) []any {
	out := make([]any, 0, len(ds))
	for _, d := range ds {
		out = append(out, map[string]any{"key": d.Key, "gb": Plain(d.GB), "cls": d.Cls, "mount": d.Mount})
	}
	return out
}

// MachinesJSON lists machines by name and address.
func MachinesJSON(ms []starlark.Value) []any {
	out := []any{}
	for _, m := range ms {
		mo, ok := builtins.AsObject(m, abi.TMachine)
		if !ok {
			continue
		}
		name, _ := starlark.AsString(mo.Field("name"))
		ip, _ := starlark.AsString(mo.Field("ip"))
		out = append(out, map[string]any{"name": name, "ip": ip})
	}
	return out
}

// SelectorJSON names a selection: the role, role.first() or role.rest().
func SelectorJSON(s *abi.Selector) string {
	switch {
	case s == nil:
		return "all"
	case s.First:
		return s.Role.Key + ".first()"
	case s.Rest:
		return s.Role.Key + ".rest()"
	}
	return s.Role.Key
}

// NamedJSON lists the keys of named references, sorted.
func NamedJSON(ns []abi.Named) []string {
	out := make([]string, 0, len(ns))
	for _, n := range ns {
		out = append(out, n.Key)
	}
	sort.Strings(out)
	return out
}

// PortsJSON lists ports sorted.
func PortsJSON(p []int) []int {
	out := make([]int, len(p))
	copy(out, p)
	sort.Ints(out)
	return out
}

// Plain renders a value as a golden sees it: a literal as itself, a
// function as "fn", a lazy reference as "ref".
func Plain(v starlark.Value) any {
	if builtins.IsNone(v) {
		return nil
	}
	switch x := v.(type) {
	case *builtins.Duration:
		return x.D.String()
	case *starlark.Function:
		return "fn"
	case *starlark.Builtin:
		return "fn"
	case *builtins.Object:
		switch x.Type() {
		case abi.TRef, abi.TSelector:
			return "ref"
		}
		return x.String()
	}
	if g, err := builtins.Go(v); err == nil {
		return g
	}
	return v.String()
}
