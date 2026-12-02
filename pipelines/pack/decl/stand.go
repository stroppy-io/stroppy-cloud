package decl

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

// The stand declarations: role, disk, service, job, host.*, link; selectors
// of a role's machines; lazy references resolved at deploy.

// maxPort is the largest port a service may publish.
const maxPort = 65535

// Named kinds of a link's ends and the attributes of a reference.
const (
	kindRole     = "role"
	kindService  = "service"
	kindJob      = "job"
	kindSelector = "selector"
	kindRef      = "ref"

	attrIP       = "ip"
	attrEndpoint = "endpoint"
	attrSecret   = "secret"
	attrPort     = "port"
)

// Errors of the stand builtins.
var (
	errWantSelector    = errors.New("want a role or role.first()/rest()")
	errAfterWantList   = errors.New("want list")
	errAfterWantKind   = errors.New("want service or job")
	errOnOneSelector   = errors.New("on: one selector")
	errPortOne         = errors.New("port: one port number")
	errLazyNotHashable = errors.New("a lazy reference is not hashable")
	errSysctlDict      = errors.New("host.sysctl: values: want dict")
	errSysctlValue     = errors.New("want int or str")
	errWantNamed       = errors.New("want role, service, job, selector or reference")
	errStandWantList   = errors.New("stand: want a list of declarations")
	errStandWantDecl   = errors.New("stand: want a declaration")
	errStandWantKind   = errors.New("want role, disk, service, job, host.* or link")
	errPortsRange      = errors.New("ports: want 1..65535")
	errChoice          = errors.New("is not one of")
)

// selectorOf turns a role (all its machines) or a selector into a selector.
func selectorOf(value starlark.Value) (*abi.Selector, error) {
	if declared, ok := builtins.AsObject(value, abi.TSelector); ok {
		return of[*abi.Selector](declared)
	}

	if declared, ok := builtins.AsObject(value, abi.TRole); ok {
		role, err := of[*abi.Role](declared)
		if err != nil {
			return nil, err
		}

		return &abi.Selector{Role: role}, nil
	}

	return nil, fmt.Errorf("got %s: %w", value.Type(), errWantSelector)
}

func selObj(thread *starlark.Thread, sel *abi.Selector, role *builtins.Object) starlark.Value {
	return builtins.NewObject(abi.TSelector, "", starlark.StringDict{"role": role}, nil, sel, pos(thread))
}

// selectorBuiltin is role.first(), role.rest() or role.all(): a selector
// of that role bound to the role object.
func selectorBuiltin(name string, role *builtins.Object, sel *abi.Selector) starlark.Value {
	return starlark.NewBuiltin(name, func(
		thread *starlark.Thread, _ *starlark.Builtin, _ starlark.Tuple, _ []starlark.Tuple,
	) (starlark.Value, error) {
		return selObj(thread, sel, role), nil
	})
}

func roleBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	count := args["count"]
	if builtins.IsNone(count) {
		count = starlark.MakeInt(1)
	}

	role := &abi.Role{
		Key: key(args), Count: count, Size: strOr(args, "size", "m"), Mem: strOr(args, "mem", "standard"), Pos: pos(thread),
	}
	role.Load = boolean(args, "generator")

	var err error
	if role.Disks, err = list[*abi.DiskDecl](args["disks"], abi.TDisk); err != nil {
		return nil, err
	}

	if role.Labels, err = builtins.StringDictOf(args["labels"]); err != nil {
		return nil, err
	}

	if !slices.Contains(abi.Sizes(), role.Size) {
		return nil, fmt.Errorf("role %q: size %q: %w %s", role.Key, role.Size, errChoice, strings.Join(abi.Sizes(), ", "))
	}

	if !slices.Contains(abi.Mems(), role.Mem) {
		return nil, fmt.Errorf("role %q: mem %q: %w %s", role.Key, role.Mem, errChoice, strings.Join(abi.Mems(), ", "))
	}

	self := obj(abi.TRole, role.Key, args, role, thread)
	self.SetAttrs(starlark.StringDict{
		"first": selectorBuiltin("first", self, &abi.Selector{Role: role, First: true, Index: -1}),
		"rest":  selectorBuiltin("rest", self, &abi.Selector{Role: role, Rest: true, Index: -1}),
		"all":   selectorBuiltin("all", self, &abi.Selector{Role: role, Index: -1}),
	})

	return self, nil
}

func diskBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	disk := &abi.DiskDecl{Key: key(args), GB: args["gb"]}
	if s, ok := starlark.AsString(args["cls"]); ok && !builtins.IsNone(args["cls"]) {
		disk.Cls = s
	}

	if s, ok := starlark.AsString(args["mount"]); ok && !builtins.IsNone(args["mount"]) {
		disk.Mount = s
	}

	return obj(abi.TDisk, disk.Key, args, disk, thread), nil
}

// afterOf reads `after` into named keys.
func afterOf(value starlark.Value) ([]abi.Named, error) {
	var out []abi.Named

	if builtins.IsNone(value) {
		return nil, nil
	}

	list, ok := value.(*starlark.List)
	if !ok {
		return nil, fmt.Errorf("after: got %s: %w", value.Type(), errAfterWantList)
	}

	for i := range list.Len() {
		item := list.Index(i)

		svc, isService := builtins.AsObject(item, abi.TService)
		if isService {
			out = append(out, abi.Named{Kind: kindService, Key: svc.Key()})

			continue
		}

		job, isJob := builtins.AsObject(item, abi.TJob)
		if !isJob {
			return nil, fmt.Errorf("after: got %s: %w", item.Type(), errAfterWantKind)
		}

		out = append(out, abi.Named{Kind: kindJob, Key: job.Key()})
	}

	return out, nil
}

func serviceBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	sel, err := selectorOf(args["on"])
	if err != nil {
		return nil, fmt.Errorf("service %q: on: %w", key(args), err)
	}

	svc := &abi.Service{
		Key: key(args), On: sel, Image: str(args, "image"), Logs: strv(args["logs"]), Scrape: strv(args["scrape"]),
		Cmd: args["cmd"], Env: args["env"], Files: args["files"], Ready: args["ready"], Pos: pos(thread),
	}

	if args, ok := args["args"].(*starlark.List); ok && args.Len() > 0 {
		if svc.Args, err = builtins.StrList(args); err != nil {
			return nil, err
		}
	}

	ports, _ := builtins.AsList(args["ports"])
	for i := range ports.Len() {
		n, ok := builtins.Int(ports.Index(i))
		if !ok || n < 1 || n > maxPort {
			return nil, fmt.Errorf("service %q: %w", svc.Key, errPortsRange)
		}

		svc.Ports = append(svc.Ports, n)
	}

	if svc.After, err = afterOf(args["after"]); err != nil {
		return nil, fmt.Errorf("service %q: %w", svc.Key, err)
	}

	self := obj(abi.TService, svc.Key, args, svc, thread)
	self.SetAttrs(starlark.StringDict{"on": onBuiltin(svc)})

	return self, nil
}

// onBuiltin is service.on(selector): a reference to the service's
// instance on that selection.
func onBuiltin(svc *abi.Service) starlark.Value {
	return starlark.NewBuiltin("on", func(
		thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, _ []starlark.Tuple,
	) (starlark.Value, error) {
		if len(args) != 1 {
			return nil, errOnOneSelector
		}

		sel, err := selectorOf(args[0])
		if err != nil {
			return nil, err
		}

		return refObj(thread, svc, sel), nil
	})
}

func strv(value starlark.Value) string {
	s, _ := starlark.AsString(value)

	return s
}

func jobBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	sel, err := selectorOf(args["on"])
	if err != nil {
		return nil, fmt.Errorf("job %q: on: %w", key(args), err)
	}

	job := &abi.Job{
		Key: key(args), On: sel, Image: str(args, "image"),
		Cmd: args["cmd"], Env: args["env"], Files: args["files"], Pos: pos(thread),
	}
	if job.Args, err = builtins.StrList(args["args"]); err != nil {
		return nil, fmt.Errorf("job %q: a: %w", job.Key, err)
	}

	if job.After, err = afterOf(args["after"]); err != nil {
		return nil, fmt.Errorf("job %q: %w", job.Key, err)
	}

	return obj(abi.TJob, job.Key, args, job, thread), nil
}

// refObj is a reference to a service's instance on a selection. With a
// resolver in the thread (the deploy evaluates functions of a machine)
// the address resolves at once; otherwise the reference stays lazy and
// resolves at deploy.
func refObj(thread *starlark.Thread, svc *abi.Service, sel *abi.Selector) starlark.Value {
	ref := &Ref{Service: svc.Key, Selector: sel}

	res := ResolverOf(thread)
	if res == nil {
		fields := starlark.StringDict{"service": starlark.String(svc.Key)}
		self := builtins.NewObject(abi.TRef, "", fields, nil, ref, pos(thread))
		self.SetAttrs(starlark.StringDict{
			attrIP:       &Lazy{ref: ref, attr: attrIP},
			attrEndpoint: &Lazy{ref: ref, attr: attrEndpoint},
			attrSecret:   &Lazy{ref: ref, attr: attrSecret},
			attrPort:     portBuiltin(ref, nil),
		})

		return self
	}

	addr, err := res.InstanceIP(svc.Key, sel)
	if err != nil {
		return starlark.None
	}

	return builtins.NewObject(abi.TRef, "", starlark.StringDict{
		"service": starlark.String(svc.Key), attrIP: starlark.String(addr),
		attrEndpoint: starlark.String(addr), attrSecret: starlark.String(""), attrPort: portBuiltin(ref, res),
	}, nil, ref, pos(thread))
}

// portBuiltin is ref.port(n): resolved through the resolver, lazy otherwise.
func portBuiltin(ref *Ref, res Resolver) starlark.Value {
	return starlark.NewBuiltin(attrPort, func(
		_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, _ []starlark.Tuple,
	) (starlark.Value, error) {
		if len(args) != 1 {
			return nil, errPortOne
		}

		port, ok := builtins.Int(args.Index(0))
		if !ok {
			return nil, errPortOne
		}

		if res == nil {
			return &Lazy{ref: ref, attr: attrPort, port: port}, nil
		}

		return starlark.MakeInt(port), nil
	})
}

// Env is the launch profile record given to stand(i, env).
func Env(provider, profile, region string, diskClasses map[string]string) (starlark.Value, error) {
	classes := starlark.NewDict(len(diskClasses))
	for name, class := range diskClasses {
		if err := classes.SetKey(starlark.String(name), starlark.String(class)); err != nil {
			return nil, fmt.Errorf("disk class %q: %w", name, err)
		}
	}

	fields := starlark.StringDict{
		"provider": starlark.String(provider), "profile": starlark.String(profile), "region": starlark.String(region),
		"disk_classes": classes,
	}

	return builtins.NewObject(abi.TEnv, "", fields, nil, nil, abi.Position{}), nil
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
func (l *Lazy) Hash() (uint32, error) { return 0, errLazyNotHashable }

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

func hostBuiltin(kind string) body {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		setting := &abi.HostSetting{Kind: kind}

		if !builtins.IsNone(args["on"]) {
			sel, err := selectorOf(args["on"])
			if err != nil {
				return nil, fmt.Errorf("host.%s: on: %w", kind, err)
			}

			setting.On = sel
		}

		switch kind {
		case "sysctl":
			dict, ok := args["values"].(*starlark.Dict)
			if !ok {
				return nil, errSysctlDict
			}

			setting.Values = map[string]string{}

			for _, item := range dict.Items() {
				name, _ := starlark.AsString(item[0])

				switch value := item[1].(type) {
				case starlark.String:
					setting.Values[name] = string(value)
				case starlark.Int:
					setting.Values[name] = value.String()
				default:
					return nil, fmt.Errorf("host.sysctl: %s: got %s: %w", name, item[1].Type(), errSysctlValue)
				}
			}
		case "sysfs":
			setting.Path, setting.Value = strv(args["path"]), strv(args["value"])
		case "dir":
			setting.Path, setting.Mode, setting.Owner = strv(args["path"]), strv(args["mode"]), strv(args["owner"])
		case "unit":
			setting.Name, setting.Content = strv(args["name"]), strv(args["content"])
			setting.Enable = boolean(args, "enable")
		case "mount":
			setting.Path, setting.Source, setting.FSType = strv(args["path"]), strv(args["source"]), strv(args["fstype"])

			opts, oerr := builtins.StrList(args["opts"])
			if oerr != nil {
				return nil, oerr
			}

			setting.Opts = opts
		}

		return obj(abi.THost, "", args, setting, thread), nil
	}
}

func linkBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	from, err := namedOf(args["from"])
	if err != nil {
		return nil, fmt.Errorf("link: from: %w", err)
	}

	to, err := namedOf(args["to"])
	if err != nil {
		return nil, fmt.Errorf("link: to: %w", err)
	}

	link := &abi.Link{From: from, To: to}

	return obj(abi.TLink, "", args, link, thread), nil
}

// namedOf names the role, service, job, selector or reference a link end is.
func namedOf(value starlark.Value) (abi.Named, error) {
	declared, isObject := value.(*builtins.Object)
	if !isObject {
		return abi.Named{}, fmt.Errorf("got %s: %w", value.Type(), errWantNamed)
	}

	switch payload := declared.Payload().(type) {
	case *abi.Role:
		return abi.Named{Kind: kindRole, Key: payload.Key}, nil
	case *abi.Service:
		return abi.Named{Kind: kindService, Key: payload.Key}, nil
	case *abi.Job:
		return abi.Named{Kind: kindJob, Key: payload.Key}, nil
	case *abi.Selector:
		return abi.Named{Kind: kindSelector, Key: payload.Role.Key}, nil
	case *Ref:
		return abi.Named{Kind: kindRef, Key: payload.Service}, nil
	}

	return abi.Named{}, fmt.Errorf("got %s: %w", declared.Type(), errWantNamed)
}

// StandOf extracts the declaration stand(i, env) returned.
func StandOf(value starlark.Value) (*abi.Stand, error) {
	objs, err := oneOf(value)
	if err != nil {
		return nil, err
	}

	stand := &abi.Stand{}

	for _, declared := range objs {
		switch declared.Type() {
		case abi.TRole:
			role, err := of[*abi.Role](declared)
			if err != nil {
				return nil, err
			}

			stand.Roles = append(stand.Roles, role)
		case abi.TService:
			svc, err := of[*abi.Service](declared)
			if err != nil {
				return nil, err
			}

			stand.Services = append(stand.Services, svc)
		case abi.TJob:
			job, err := of[*abi.Job](declared)
			if err != nil {
				return nil, err
			}

			stand.Jobs = append(stand.Jobs, job)
		case abi.THost:
			host, err := of[*abi.HostSetting](declared)
			if err != nil {
				return nil, err
			}

			stand.Hosts = append(stand.Hosts, host)
		case abi.TLink:
			link, err := of[*abi.Link](declared)
			if err != nil {
				return nil, err
			}

			stand.Links = append(stand.Links, link)
		default:
			return nil, fmt.Errorf("stand: got %s: %w", declared.Type(), errStandWantKind)
		}
	}

	return stand, nil
}

func oneOf(value starlark.Value) ([]*builtins.Object, error) {
	list, ok := value.(*starlark.List)
	if !ok {
		return nil, fmt.Errorf("stand: got %s: %w", value.Type(), errStandWantList)
	}

	out := make([]*builtins.Object, 0, list.Len())
	for i := range list.Len() {
		item, isObject := list.Index(i).(*builtins.Object)
		if !isObject {
			return nil, fmt.Errorf("stand: got %s: %w", list.Index(i).Type(), errStandWantDecl)
		}

		out = append(out, item)
	}

	return out, nil
}
