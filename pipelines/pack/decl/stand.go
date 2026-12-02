package decl

import (
	"fmt"
	"strings"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

// The stand declarations: role, disk, service, job, host.*, link; selectors
// of a role's machines; lazy references resolved at deploy.

// selectorOf turns a role (all its machines) or a selector into a selector.
func selectorOf(v starlark.Value) (*abi.Selector, error) {
	if o, ok := builtins.AsObject(v, abi.TSelector); ok {
		return of[*abi.Selector](o)
	}
	if o, ok := builtins.AsObject(v, abi.TRole); ok {
		role, err := of[*abi.Role](o)
		if err != nil {
			return nil, err
		}
		return &abi.Selector{Role: role}, nil
	}
	return nil, fmt.Errorf("got %s, want a role or role.first()/rest()", v.Type())
}

func selObj(thread *starlark.Thread, sel *abi.Selector, role *builtins.Object) starlark.Value {
	return builtins.NewObject(abi.TSelector, "", starlark.StringDict{"role": role}, nil, sel, pos(thread))
}

func roleBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	count := a["count"]
	if builtins.IsNone(count) {
		count = starlark.MakeInt(1)
	}
	r := &abi.Role{Key: key(a), Count: count, Size: strOr(a, "size", "m"), Mem: strOr(a, "mem", "standard"), Pos: pos(thread)}
	r.Load = boolean(a, "generator")
	var err error
	if r.Disks, err = list[*abi.DiskDecl](a["disks"], abi.TDisk); err != nil {
		return nil, err
	}
	if r.Labels, err = builtins.StringDictOf(a["labels"]); err != nil {
		return nil, err
	}
	if !validChoice(r.Size, abi.Sizes) {
		return nil, fmt.Errorf("role %q: size %q is not one of %s", r.Key, r.Size, strings.Join(abi.Sizes, ", "))
	}
	if !validChoice(r.Mem, abi.Mems) {
		return nil, fmt.Errorf("role %q: mem %q is not one of %s", r.Key, r.Mem, strings.Join(abi.Mems, ", "))
	}
	self := obj(abi.TRole, r.Key, a, r, thread)
	self.SetAttrs(starlark.StringDict{
		"first": starlark.NewBuiltin("first", func(thread *starlark.Thread, _ *starlark.Builtin, _ starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
			return selObj(thread, &abi.Selector{Role: r, First: true, Index: -1}, self), nil
		}),
		"rest": starlark.NewBuiltin("rest", func(thread *starlark.Thread, _ *starlark.Builtin, _ starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
			return selObj(thread, &abi.Selector{Role: r, Rest: true, Index: -1}, self), nil
		}),
		"all": starlark.NewBuiltin("all", func(thread *starlark.Thread, _ *starlark.Builtin, _ starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
			return selObj(thread, &abi.Selector{Role: r, Index: -1}, self), nil
		}),
	})
	return self, nil
}

func diskBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	d := &abi.DiskDecl{Key: key(a), GB: a["gb"]}
	if s, ok := starlark.AsString(a["cls"]); ok && !builtins.IsNone(a["cls"]) {
		d.Cls = s
	}
	if s, ok := starlark.AsString(a["mount"]); ok && !builtins.IsNone(a["mount"]) {
		d.Mount = s
	}
	return obj(abi.TDisk, d.Key, a, d, thread), nil
}

// afterOf reads `after` into named keys.
func afterOf(v starlark.Value) ([]abi.Named, error) {
	var out []abi.Named
	if builtins.IsNone(v) {
		return nil, nil
	}
	list, ok := v.(*starlark.List)
	if !ok {
		return nil, fmt.Errorf("after: got %s, want list", v.Type())
	}
	for i := range list.Len() {
		o, ok := builtins.AsObject(list.Index(i), abi.TService)
		if ok {
			out = append(out, abi.Named{Kind: "service", Key: o.Key()})
			continue
		}
		o, ok = builtins.AsObject(list.Index(i), abi.TJob)
		if !ok {
			return nil, fmt.Errorf("after: got %s, want service or job", list.Index(i).Type())
		}
		out = append(out, abi.Named{Kind: "job", Key: o.Key()})
	}
	return out, nil
}

func serviceBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	sel, err := selectorOf(a["on"])
	if err != nil {
		return nil, fmt.Errorf("service %q: on: %w", key(a), err)
	}
	s := &abi.Service{Key: key(a), On: sel, Image: str(a, "image"), Logs: strv(a["logs"]), Scrape: strv(a["scrape"]), Cmd: a["cmd"], Env: a["env"], Files: a["files"], Ready: a["ready"], Pos: pos(thread)}
	if l, ok := a["args"].(*starlark.List); ok && l.Len() > 0 {
		if s.Args, err = builtins.StrList(l); err != nil {
			return nil, err
		}
	}
	ports, _ := builtins.AsList(a["ports"])
	for i := range ports.Len() {
		n, ok := builtins.Int(ports.Index(i))
		if !ok || n < 1 || n > 65535 {
			return nil, fmt.Errorf("service %q: ports: want 1..65535", s.Key)
		}
		s.Ports = append(s.Ports, n)
	}
	if s.After, err = afterOf(a["after"]); err != nil {
		return nil, fmt.Errorf("service %q: %w", s.Key, err)
	}
	self := obj(abi.TService, s.Key, a, s, thread)
	self.SetAttrs(starlark.StringDict{"on": starlark.NewBuiltin("on", func(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("on: one selector")
		}
		sel, err := selectorOf(args[0])
		if err != nil {
			return nil, err
		}
		return refObj(thread, s, sel), nil
	})})
	return self, nil
}

func strv(v starlark.Value) string {
	s, _ := starlark.AsString(v)
	return s
}

func jobBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	sel, err := selectorOf(a["on"])
	if err != nil {
		return nil, fmt.Errorf("job %q: on: %w", key(a), err)
	}
	j := &abi.Job{Key: key(a), On: sel, Image: str(a, "image"), Cmd: a["cmd"], Env: a["env"], Files: a["files"], Pos: pos(thread)}
	if j.Args, err = builtins.StrList(a["args"]); err != nil {
		return nil, fmt.Errorf("job %q: args: %w", j.Key, err)
	}
	if j.After, err = afterOf(a["after"]); err != nil {
		return nil, fmt.Errorf("job %q: %w", j.Key, err)
	}
	return obj(abi.TJob, j.Key, a, j, thread), nil
}

// refObj is a reference to a service's instance on a selection. With a
// resolver in the thread (the deploy evaluates functions of a machine)
// the address resolves at once; otherwise the reference stays lazy and
// resolves at deploy.
func refObj(thread *starlark.Thread, s *abi.Service, sel *abi.Selector) starlark.Value {
	r := &Ref{Service: s.Key, Selector: sel}
	res := ResolverOf(thread)
	if res == nil {
		self := builtins.NewObject(abi.TRef, "", starlark.StringDict{"service": starlark.String(s.Key)}, nil, r, pos(thread))
		self.SetAttrs(starlark.StringDict{"ip": &Lazy{ref: r, attr: "ip"}, "endpoint": &Lazy{ref: r, attr: "endpoint"}, "secret": &Lazy{ref: r, attr: "secret"}})
		self.SetAttrs(starlark.StringDict{"port": portBuiltin(r, nil)})
		return self
	}
	ip, err := res.InstanceIP(s.Key, sel)
	if err != nil {
		return starlark.None
	}
	self := builtins.NewObject(abi.TRef, "", starlark.StringDict{
		"service": starlark.String(s.Key), "ip": starlark.String(ip), "endpoint": starlark.String(ip), "secret": starlark.String(""),
	}, nil, r, pos(thread))
	self.SetAttrs(starlark.StringDict{"port": portBuiltin(r, res)})
	return self
}

// portBuiltin is ref.port(n): resolved through the resolver, lazy otherwise.
func portBuiltin(r *Ref, res Resolver) starlark.Value {
	return starlark.NewBuiltin("port", func(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("port: one port number")
		}
		n, ok := builtins.Int(args.Index(0))
		if !ok {
			return nil, fmt.Errorf("port: one port number")
		}
		if res == nil {
			return &Lazy{ref: r, attr: "port", port: n}, nil
		}
		return starlark.MakeInt(n), nil
	})
}

func validChoice(v string, choices []string) bool {
	for _, c := range choices {
		if c == v {
			return true
		}
	}
	return false
}

// Env is the launch profile record given to stand(i, env).
func Env(provider, profile, region string, diskClasses map[string]string) (starlark.Value, error) {
	classes := starlark.NewDict(len(diskClasses))
	for k, v := range diskClasses {
		if err := classes.SetKey(starlark.String(k), starlark.String(v)); err != nil {
			return nil, err
		}
	}
	return builtins.NewObject(abi.TEnv, "", starlark.StringDict{
		"provider": starlark.String(provider), "profile": starlark.String(profile), "region": starlark.String(region), "disk_classes": classes,
	}, nil, nil, abi.Position{}), nil
}

// Ref is a lazy reference: service + selector + wanted attribute.
type Ref struct {
	Service  string
	Selector *abi.Selector
}

// Lazy is a lazy attribute of a reference; it resolves through the
// thread's resolver when read as a string (String() has no thread, so a
// Lazy read outside a resolved context explains itself).
type Lazy struct {
	ref  *Ref
	attr string
	port int
}

// Type is "lazy".
func (l *Lazy) Type() string { return "lazy" }

// Freeze is a no-op.
func (l *Lazy) Freeze() {}

// Truth is true.
func (l *Lazy) Truth() starlark.Bool { return starlark.True }

// Hash errors: lazy values are not hashable.
func (l *Lazy) Hash() (uint32, error) { return 0, fmt.Errorf("a lazy reference is not hashable") }

// String resolves when a resolver is present; otherwise names the reference.
func (l *Lazy) String() string { return fmt.Sprintf("<lazy %s.%s>", l.ref.Service, l.attr) }

// Resolver resolves lazy references at deploy.
type Resolver interface {
	// InstanceIP is the address of the service's instance on the selection.
	InstanceIP(service string, sel *abi.Selector) (string, error)
}

const resolverKey = "pack.decl.resolver"

// WithResolver stores the resolver in the thread for the call's duration.
func WithResolver(thread *starlark.Thread, r Resolver) func() {
	thread.SetLocal(resolverKey, r)
	return func() { thread.SetLocal(resolverKey, nil) }
}

// resolverOf reads the thread's resolver (nil when none).
func resolverOf(thread *starlark.Thread) Resolver {
	if r, ok := thread.Local(resolverKey).(Resolver); ok {
		return r
	}
	return nil
}

// ResolverOf reads the thread's resolver (nil when none).
func ResolverOf(thread *starlark.Thread) Resolver {
	return resolverOf(thread)
}

func hostBuiltin(kind string) func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	return func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
		h := &abi.HostSetting{Kind: kind}
		if !builtins.IsNone(a["on"]) {
			sel, err := selectorOf(a["on"])
			if err != nil {
				return nil, fmt.Errorf("host.%s: on: %w", kind, err)
			}
			h.On = sel
		}
		switch kind {
		case "sysctl":
			d, ok := a["values"].(*starlark.Dict)
			if !ok {
				return nil, fmt.Errorf("host.sysctl: values: want dict")
			}
			h.Values = map[string]string{}
			for _, kv := range d.Items() {
				k, _ := starlark.AsString(kv[0])
				switch v := kv[1].(type) {
				case starlark.String:
					h.Values[k] = string(v)
				case starlark.Int:
					h.Values[k] = v.String()
				default:
					return nil, fmt.Errorf("host.sysctl: %s: got %s, want int or str", k, kv[1].Type())
				}
			}
		case "sysfs":
			h.Path, h.Value = strv(a["path"]), strv(a["value"])
		case "dir":
			h.Path, h.Mode, h.Owner = strv(a["path"]), strv(a["mode"]), strv(a["owner"])
		case "unit":
			h.Name, h.Content = strv(a["name"]), strv(a["content"])
			h.Enable = boolean(a, "enable")
		case "mount":
			h.Path, h.Source, h.FSType = strv(a["path"]), strv(a["source"]), strv(a["fstype"])
			opts, oerr := builtins.StrList(a["opts"])
			if oerr != nil {
				return nil, oerr
			}
			h.Opts = opts
		}
		return obj(abi.THost, "", a, h, thread), nil
	}
}

func linkBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	from, err := namedOf(a["from"])
	if err != nil {
		return nil, fmt.Errorf("link: from: %w", err)
	}
	to, err := namedOf(a["to"])
	if err != nil {
		return nil, fmt.Errorf("link: to: %w", err)
	}
	l := &abi.Link{From: from, To: to}
	return obj(abi.TLink, "", a, l, thread), nil
}

// namedOf names the role, service, job, selector or reference a link end is.
func namedOf(v starlark.Value) (abi.Named, error) {
	o, ok := v.(*builtins.Object)
	if !ok {
		return abi.Named{}, fmt.Errorf("got %s, want role, service, job, selector or reference", v.Type())
	}
	switch p := o.Payload().(type) {
	case *abi.Role:
		return abi.Named{Kind: "role", Key: p.Key}, nil
	case *abi.Service:
		return abi.Named{Kind: "service", Key: p.Key}, nil
	case *abi.Job:
		return abi.Named{Kind: "job", Key: p.Key}, nil
	case *abi.Selector:
		return abi.Named{Kind: "selector", Key: p.Role.Key}, nil
	case *Ref:
		return abi.Named{Kind: "ref", Key: p.Service}, nil
	}
	return abi.Named{}, fmt.Errorf("got %s, want role, service, job, selector or reference", o.Type())
}

// StandOf extracts the declaration stand(i, env) returned.
func StandOf(v starlark.Value) (*abi.Stand, error) {
	objs, err := oneOf(v)
	if err != nil {
		return nil, err
	}
	s := &abi.Stand{}
	for _, o := range objs {
		switch o.Type() {
		case abi.TRole:
			r, err := of[*abi.Role](o)
			if err != nil {
				return nil, err
			}
			s.Roles = append(s.Roles, r)
		case abi.TService:
			svc, err := of[*abi.Service](o)
			if err != nil {
				return nil, err
			}
			s.Services = append(s.Services, svc)
		case abi.TJob:
			j, err := of[*abi.Job](o)
			if err != nil {
				return nil, err
			}
			s.Jobs = append(s.Jobs, j)
		case abi.THost:
			h, err := of[*abi.HostSetting](o)
			if err != nil {
				return nil, err
			}
			s.Hosts = append(s.Hosts, h)
		case abi.TLink:
			l, err := of[*abi.Link](o)
			if err != nil {
				return nil, err
			}
			s.Links = append(s.Links, l)
		default:
			return nil, fmt.Errorf("stand: got %s, want role, disk, service, job, host.* or link", o.Type())
		}
	}
	return s, nil
}

func oneOf(v starlark.Value) ([]*builtins.Object, error) {
	l, ok := v.(*starlark.List)
	if !ok {
		return nil, fmt.Errorf("stand: got %s, want a list of declarations", v.Type())
	}
	out := make([]*builtins.Object, 0, l.Len())
	for i := range l.Len() {
		o, ok := l.Index(i).(*builtins.Object)
		if !ok {
			return nil, fmt.Errorf("stand: got %s, want a declaration", l.Index(i).Type())
		}
		out = append(out, o)
	}
	return out, nil
}
