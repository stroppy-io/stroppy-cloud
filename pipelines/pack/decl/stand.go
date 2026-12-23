package decl

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// The stand declarations: role, disk, service, job, host.*, link; selectors
// of a role's machines; lazy references resolved at deploy.

// Named kinds of a link's ends and the attributes of a reference.
const (
	kindRole     = "role"
	kindService  = "service"
	kindJob      = "job"
	kindSelector = "selector"
	kindRef      = "ref"

	attrIP        = "ip"
	attrInstances = "instances"
	attrEndpoint  = "endpoint"
	attrSecret    = "secret"
	attrPort      = "port"
	attrMachine   = "machine"
	attrRAMGB     = "ram_gb"
)

// Errors of the stand builtins.
var (
	errInvalidReadiness = errors.New("out of range")
	errWantSelector     = errors.New("want a role or role.first()/rest()")
	errAfterWantList    = errors.New("want list")
	errAfterWantKind    = errors.New("want service or job")
	errOnOneSelector    = errors.New("on: one selector")
	errInstancesNoArgs  = errors.New("instances takes no arguments")
	errPortOne          = errors.New("port: one port number")
	errLazyNotHashable  = errors.New("a lazy reference is not hashable")
	errSysctlDict       = errors.New("host.sysctl: values: want dict")
	errSysctlValue      = errors.New("want int or str")
	errWantNamed        = errors.New("want role, service, process, job, selector or reference")
	errStandWantList    = errors.New("stand: want a list of declarations")
	errStandWantDecl    = errors.New("stand: want a declaration")
	errStandWantKind    = errors.New("want role, disk, service, job, host.* or link")
	errPortsRange       = errors.New("ports: want 1..65535")
	errMountPath        = errors.New(
		"a mount names a disk of the role and a clean path under it, without colons or commas",
	)
	errMountTarget   = errors.New("a mount's container path is absolute and clean, not the root, no colons or commas")
	errMountDisk     = errors.New("a mount starts with the key of one of the role's disks")
	errLinkPort      = errors.New("want 1..65535")
	errTLSMember     = errors.New("a TLS group and user are keys: lowercase letters, digits and underscores")
	errSecurityOpt   = errors.New("only no-new-privileges or seccomp=unconfined")
	errUlimitName    = errors.New("an ulimit is nofile, nproc or memlock")
	errUlimitValue   = errors.New("an ulimit is from 0 to 1048576, or -1 for memlock")
	errShmSize       = errors.New("shm_size_mb is a size in MB from 0 to 262144")
	errRestartPolicy = errors.New("restart is always or on-failure")
	errPickSource    = errors.New("a pick needs a name or an expression")
	errPickExpr      = errors.New("an expression is read as it is")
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

		return &abi.Selector{Role: role, Index: -1}, nil
	}

	return nil, fmt.Errorf("got %s: %w", value.Type(), errWantSelector)
}

func selObj(thread *starlark.Thread, sel *abi.Selector, role *builtins.Object) starlark.Value {
	return builtins.NewObject(abi.TSelector, "", starlark.StringDict{kindRole: role}, nil, sel, pos(thread))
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
		args["count"] = count // role.count reads it back
	}

	role := &abi.Role{Key: key(args), Count: count, Pos: pos(thread)}

	role.Load = boolean(args, "generator")
	if spread, ok := builtins.Int(args["zone_spread"]); ok {
		if spread < 1 || spread > 3 {
			return nil, fmt.Errorf("role %q: zone spread: %w", role.Key, errInvalidReadiness)
		}

		role.ZoneSpread = spread
	}

	var err error
	if role.Disks, err = list[*abi.DiskDecl](args["disks"], abi.TDisk); err != nil {
		return nil, err
	}

	if role.Labels, err = builtins.StringDictOf(args["labels"]); err != nil {
		return nil, err
	}

	self := obj(abi.TRole, role.Key, args, role, thread)
	self.SetAttrs(starlark.StringDict{
		pickerFirst: selectorBuiltin(pickerFirst, self, &abi.Selector{Role: role, First: true, Index: -1}),
		pickerRest:  selectorBuiltin(pickerRest, self, &abi.Selector{Role: role, Rest: true, Index: -1}),
		pickerAt: indexedPicker(func(thread *starlark.Thread, index int) (starlark.Value, error) {
			return selObj(thread, &abi.Selector{Role: role, Index: index}, self), nil
		}),
		pickerAll:     selectorBuiltin(pickerAll, self, &abi.Selector{Role: role, Index: -1}),
		attrInstances: instancesBuiltin(role.Key, &abi.Selector{Role: role, Index: -1}),
	})

	return self, nil
}

func diskBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	// The launch sizes the disk; one it does not size takes what the
	// workload needs.
	disk := &abi.DiskDecl{Key: key(args), Need: args["need"]}
	if s, ok := starlark.AsString(args["cls"]); ok && !builtins.IsNone(args["cls"]) {
		disk.Cls = s
	}

	if s, ok := starlark.AsString(args[fieldMount]); ok && !builtins.IsNone(args[fieldMount]) {
		if err := spec.ValidMountPoint(s); err != nil {
			return nil, fmt.Errorf("disk %q: mount %q: %w", disk.Key, s, err)
		}

		disk.Mount = s
	}

	disk.FS, _ = starlark.AsString(args["fs"])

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

	if err := deploymentOf(svc, args); err != nil {
		return nil, err
	}

	if svc.Args, err = builtins.StrList(args["args"]); err != nil {
		return nil, fmt.Errorf("service %q: args: %w", svc.Key, err)
	}

	if svc.Entrypoint, err = builtins.StrList(args["entrypoint"]); err != nil {
		return nil, fmt.Errorf("service %q: entrypoint: %w", svc.Key, err)
	}

	ports, _ := builtins.AsList(args["ports"])
	for i := range ports.Len() {
		n, ok := builtins.Int(ports.Index(i))
		if !ok || n < 1 || n > abi.MaxPort {
			return nil, fmt.Errorf("service %q: %w", svc.Key, errPortsRange)
		}

		svc.Ports = append(svc.Ports, n)
	}

	if _, err := svc.ScrapeURL(); err != nil {
		return nil, fmt.Errorf("service %q: %w", svc.Key, err)
	}

	settings, err := containerSettingsOf("service", svc.Key, args)
	if err != nil {
		return nil, err
	}

	svc.Mounts, svc.Ulimits = settings.Mounts, settings.Ulimits
	svc.ShmSizeMB, svc.SecurityOpt = settings.ShmSizeMB, settings.SecurityOpt

	svc.Restart = strv(args["restart"])
	if svc.Restart != "" && svc.Restart != restartAlways && svc.Restart != restartOnFailure {
		return nil, fmt.Errorf("service %q: restart %q: %w", svc.Key, svc.Restart, errRestartPolicy)
	}

	if svc.After, err = afterOf(args["after"]); err != nil {
		return nil, fmt.Errorf("service %q: %w", svc.Key, err)
	}

	self := obj(abi.TService, svc.Key, args, svc, thread)
	self.SetAttrs(starlark.StringDict{"on": onBuiltin(svc)})

	return self, nil
}

func deploymentOf(svc *abi.Service, args map[string]starlark.Value) error {
	const maxReadinessAttempts = 120

	if value := args["ready_interval"]; !builtins.IsNone(value) {
		duration, ok := builtins.AsDuration(value)
		if !ok || duration < time.Second || duration > time.Minute {
			return fmt.Errorf("service %q: readiness interval: %w", svc.Key, errInvalidReadiness)
		}

		svc.ReadyInterval = duration
	}

	if value := args["ready_attempts"]; !builtins.IsNone(value) {
		attempts, ok := builtins.Int(value)
		if !ok || attempts < 1 || attempts > maxReadinessAttempts {
			return fmt.Errorf("service %q: readiness attempts: %w", svc.Key, errInvalidReadiness)
		}

		svc.ReadyAttempts = attempts
	}

	member, err := TLSOf(args["tls"])
	if err != nil {
		return fmt.Errorf("service %q: %w", svc.Key, err)
	}

	svc.TLS = member

	svc.SSHGroup, svc.SSHDir = strv(args["ssh_group"]), strv(args["ssh_dir"])
	if svc.SSHGroup != "" || svc.SSHDir != "" {
		if !mountKeyRe.MatchString(svc.SSHGroup) {
			return fmt.Errorf("service %q: SSH group: %w", svc.Key, errMountDisk)
		}

		if err := validMount(svc.SSHDir, svc.SSHGroup); err != nil {
			return fmt.Errorf("service %q: SSH directory: %w", svc.Key, err)
		}
	}

	return nil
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

	if job.Entrypoint, err = builtins.StrList(args["entrypoint"]); err != nil {
		return nil, fmt.Errorf("job %q: entrypoint: %w", job.Key, err)
	}

	settings, err := containerSettingsOf("job", job.Key, args)
	if err != nil {
		return nil, err
	}

	job.Mounts, job.Ulimits = settings.Mounts, settings.Ulimits
	job.ShmSizeMB, job.SecurityOpt = settings.ShmSizeMB, settings.SecurityOpt

	if job.After, err = afterOf(args["after"]); err != nil {
		return nil, fmt.Errorf("job %q: %w", job.Key, err)
	}

	if job.TLS, err = TLSOf(args["tls"]); err != nil {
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
			attrIP:        &Lazy{ref: ref, attr: attrIP},
			attrEndpoint:  &Lazy{ref: ref, attr: attrEndpoint},
			attrSecret:    &Lazy{ref: ref, attr: attrSecret},
			attrPort:      portBuiltin(ref, nil),
			attrInstances: instancesBuiltin(svc.Key, sel),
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
		attrInstances: instancesBuiltin(svc.Key, sel),
	}, nil, ref, pos(thread))
}

// instancesBuiltin is ref.instances(): the service's instance on every
// machine of the selection, in order — resolved when a resolver is in the
// thread (the deploy evaluates functions of a machine), an empty list
// otherwise: the editor's preview has no machines yet.
func instancesBuiltin(key string, sel *abi.Selector) starlark.Value {
	return starlark.NewBuiltin(attrInstances, func(
		thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, _ []starlark.Tuple,
	) (starlark.Value, error) {
		if len(args) != 0 {
			return nil, errInstancesNoArgs
		}

		out := []starlark.Value{}

		res := ResolverOf(thread)
		if res == nil {
			return starlark.NewList(out), nil
		}

		instances, err := res.Instances(key, sel)
		if err != nil {
			return nil, err
		}

		for _, instance := range instances {
			out = append(out, InstanceValue(instance))
		}

		return starlark.NewList(out), nil
	})
}

// InstanceValue is a service instance on a machine as the code reads it.
func InstanceValue(instance Instance) starlark.Value {
	if instance.Machine == nil || instance.Role == nil {
		return starlark.None
	}

	return builtins.NewObject(abi.TInstance, "", starlark.StringDict{
		attrIP: starlark.String(instance.IP), attrMachine: MachineValue(instance.Machine, instance.Role, instance.Role.Disks),
	}, nil, nil, abi.Position{})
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

// RoleMachine is the machine the launch gives a role: vCPU and RAM, zero
// when unknown.
type RoleMachine struct {
	VCPU  int
	RAMGB float64
}

// Env is the launch profile record given to stand(i, env): where the run
// goes and env.machine(role), the machine the launch gives a role — read,
// never chosen by the package.
func Env(
	provider, profile, region, runID string, diskClasses map[string]string, machineOf func(role string) RoleMachine,
) (starlark.Value, error) {
	classes := starlark.NewDict(len(diskClasses))
	for name, class := range diskClasses {
		if err := classes.SetKey(starlark.String(name), starlark.String(class)); err != nil {
			return nil, fmt.Errorf("disk class %q: %w", name, err)
		}
	}

	fields := starlark.StringDict{
		"provider": starlark.String(provider), "profile": starlark.String(profile), "region": starlark.String(region),
		"disk_classes": classes, "run_id": starlark.String(runID),
	}

	machine := starlark.NewBuiltin("machine", func(
		_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple,
	) (starlark.Value, error) {
		var role string
		if err := starlark.UnpackArgs("machine", args, kwargs, "role", &role); err != nil {
			return nil, fmt.Errorf("env.machine: %w", err)
		}

		var given RoleMachine
		if machineOf != nil {
			given = machineOf(role)
		}

		var (
			vcpu  starlark.Value = starlark.None
			ramGB starlark.Value = starlark.None
		)
		if given.VCPU > 0 {
			vcpu = starlark.MakeInt(given.VCPU)
		}

		if given.RAMGB > 0 {
			ramGB = starlark.Float(given.RAMGB)
		}

		return builtins.NewObject(abi.TRoleMachine, "", starlark.StringDict{"vcpu": vcpu, attrRAMGB: ramGB},
			nil, nil, abi.Position{}), nil
	})

	return builtins.NewObject(abi.TEnv, "", fields, starlark.StringDict{attrMachine: machine}, nil, abi.Position{}), nil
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
	// Instances is the service's instance on every machine of the
	// selection, in order.
	Instances(service string, sel *abi.Selector) ([]Instance, error)
}

// Instance is a service's instance on one machine of a selection.
type Instance struct {
	IP      string
	Machine *Machine
	Role    *abi.Role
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
			if callable, isFunction := args["values"].(starlark.Callable); isFunction {
				setting.ValuesFn = callable

				break
			}

			values, err := SysctlValues(args["values"])
			if err != nil {
				return nil, err
			}

			setting.Values = values
		case "sysfs":
			setting.Path, setting.Value = strv(args["path"]), strv(args["value"])
		case fieldDir:
			setting.Path, setting.Mode, setting.Owner = strv(args["path"]), strv(args["mode"]), strv(args["owner"])
		case wordUnit:
			setting.Name, setting.Content = strv(args[fieldName]), strv(args["content"])
			setting.Enable = boolean(args, "enable")
		case fieldMount:
			setting.Path, setting.Source, setting.FSType = strv(args["path"]), strv(args["source"]), strv(args["fstype"])

			opts, oerr := builtins.StrList(args["opts"])
			if oerr != nil {
				return nil, oerr
			}

			setting.Opts = opts
		}

		if err := checkHostSetting(setting); err != nil {
			return nil, err
		}

		return obj(abi.THost, "", args, setting, thread), nil
	}
}

// protocolTCP is how the ends of a link talk when it does not say.
const protocolTCP = "tcp"

// processBuiltin names a program inside a service's container.
func processBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	owner, err := of[*abi.Service](args[kindService])
	if err != nil {
		return nil, fmt.Errorf("process %q: service: %w", key(args), err)
	}

	port, _ := builtins.Int(args[attrPort])
	if port < 1 || port > abi.MaxPort {
		return nil, fmt.Errorf("process %q: port %d: %w", key(args), port, errLinkPort)
	}

	process := &abi.Process{Key: key(args), Service: owner.Key, Port: port, Pos: pos(thread)}

	return obj(abi.TProcess, process.Key, args, process, thread), nil
}

func linkBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	from, err := namedOf(args["from"])
	if err != nil {
		return nil, fmt.Errorf("link: from: %w", err)
	}

	target, err := namedOf(args["to"])
	if err != nil {
		return nil, fmt.Errorf("link: to: %w", err)
	}

	link := &abi.Link{
		From: from, To: target, Protocol: cmp.Or(strv(args["protocol"]), protocolTCP), Label: strv(args["label"]),
		Local: bool(args["local"].Truth()),
	}

	if port, set := optInt(args["port"]); set {
		if port < 1 || port > abi.MaxPort {
			return nil, fmt.Errorf("link: port %d: %w", port, errLinkPort)
		}

		link.Port = port
	}

	// A process is dialed on its own port, not on the service's first.
	if process, isProcess := builtins.AsObject(args["to"], abi.TProcess); isProcess && link.Port == 0 {
		target, err := of[*abi.Process](process)
		if err != nil {
			return nil, fmt.Errorf("link: to: %w", err)
		}

		link.Port = target.Port
	}

	return obj(abi.TLink, "", args, link, thread), nil
}

// tlsBuiltin declares membership in a run's TLS group.
func tlsBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	member := &abi.TLS{Group: str(args, "group"), Dir: str(args, fieldDir), User: strv(args["user"])}
	if !mountKeyRe.MatchString(member.Group) {
		return nil, fmt.Errorf("tls: group %q: %w", member.Group, errTLSMember)
	}

	if err := validMount(member.Dir, member.Group); err != nil {
		return nil, fmt.Errorf("tls: dir: %w", err)
	}

	if member.User != "" && !mountKeyRe.MatchString(member.User) {
		return nil, fmt.Errorf("tls: user %q: %w", member.User, errTLSMember)
	}

	return obj(abi.TTLS, "", args, member, thread), nil
}

// TLSOf reads a container's tls option: None, or a tls(...) value.
func TLSOf(value starlark.Value) (abi.TLS, error) {
	if value == nil || builtins.IsNone(value) {
		return abi.TLS{}, nil
	}

	member, err := of[*abi.TLS](value)
	if err != nil {
		return abi.TLS{}, fmt.Errorf("tls: %w", err)
	}

	return *member, nil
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
	case *abi.Process:
		return abi.Named{Kind: kindService, Key: payload.Service, Process: payload}, nil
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
			// A provider's resource (a bucket, a database) is declared by the
			// stand too; the interpreter knows each provider's object types.
			if !abi.IsResourceType(declared.Type()) {
				return nil, fmt.Errorf("stand: got %s: %w", declared.Type(), errStandWantKind)
			}

			stand.Resources = append(stand.Resources, &abi.Resource{
				Type: declared.Type(), Key: declared.Key(), Value: declared, Pos: declared.Pos(),
			})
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

// What a container may ask for: the restart policies of a service and the one
// security option that only strengthens.
const (
	restartAlways    = "always"
	restartOnFailure = "on-failure"
	noNewPrivileges  = abi.NoNewPrivileges
)

// containerSettings is what a service and a job share about their container.
type containerSettings struct {
	Mounts      map[string]string
	Ulimits     map[string]int64
	ShmSizeMB   int64
	SecurityOpt []string
}

// containerSettingsOf reads the bind mounts, the rlimits, the size of
// /dev/shm and the security options of a service or a job.
func containerSettingsOf(what, key string, args map[string]starlark.Value) (containerSettings, error) {
	var (
		out containerSettings
		err error
	)

	if out.Mounts, err = mountsOf(what, key, args); err != nil {
		return out, err
	}

	if out.Ulimits, err = ulimitsOf(what, key, args); err != nil {
		return out, err
	}

	if !builtins.IsNone(args["shm_size_mb"]) {
		mb, _ := builtins.Int(args["shm_size_mb"])
		if mb < 0 || mb > abi.MaxShmMB {
			return out, fmt.Errorf("%s %q: shm_size_mb: %w", what, key, errShmSize)
		}

		out.ShmSizeMB = int64(mb)
	}

	opts, err := builtins.StrList(args["security_opt"])
	if err != nil {
		return out, fmt.Errorf("%s %q: security_opt: %w", what, key, err)
	}

	for _, opt := range opts {
		if !abi.SecurityOptionAllowed(opt) {
			return out, fmt.Errorf("%s %q: security_opt %q: %w", what, key, opt, errSecurityOpt)
		}
	}

	out.SecurityOpt = opts

	return out, nil
}

// mountsOf reads a container's mounts: the container path and, for each, a
// disk of the role with a clean path under it.
func mountsOf(what, key string, args map[string]starlark.Value) (map[string]string, error) {
	dict, ok := args["mounts"].(*starlark.Dict)
	if !ok || dict.Len() == 0 {
		return map[string]string{}, nil
	}

	out := map[string]string{}

	for _, item := range dict.Items() {
		target, _ := starlark.AsString(item[0])
		source, _ := starlark.AsString(item[1])

		if err := validMount(target, source); err != nil {
			return nil, fmt.Errorf("%s %q: mounts: %w", what, key, err)
		}

		out[target] = source
	}

	return out, nil
}

// ulimitsOf reads a container's rlimits: nofile or nproc, finite.
func ulimitsOf(what, key string, args map[string]starlark.Value) (map[string]int64, error) {
	dict, ok := args["ulimits"].(*starlark.Dict)
	if !ok || dict.Len() == 0 {
		return map[string]int64{}, nil
	}

	out := map[string]int64{}

	for _, item := range dict.Items() {
		name, _ := starlark.AsString(item[0])
		if !abi.UlimitAllowed(name) {
			return nil, fmt.Errorf("%s %q: ulimits: %q: %w", what, key, name, errUlimitName)
		}

		limit, valid := builtins.Int(item[1])
		if !valid || !abi.ValidUlimit(name, int64(limit)) {
			return nil, fmt.Errorf("%s %q: ulimits: %s: %w", what, key, name, errUlimitValue)
		}

		out[name] = int64(limit)
	}

	return out, nil
}

// The shapes of the paths a mount writes besides the disk's mount point
// (spec.ValidMountPoint): a mount's container path and a mount's path
// under its disk — letters, digits and a
// few separators, nothing a shell or docker's bind string would read.
var (
	mountKeyRe   = regexp.MustCompile(abi.KeyPattern)
	targetPathRe = regexp.MustCompile(`^/[A-Za-z0-9._/+-]+$`)
	subPathRe    = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$`)
)

// validMount is a mount a package may declare: the container's path, and a
// disk of the role with a clean path under it — the platform names the host
// side. No colons or commas: docker's bind string reads them as options.
func validMount(target, source string) error {
	if !targetPathRe.MatchString(target) || target == "/" || path.Clean(target) != target {
		return fmt.Errorf("%q: %w", target, errMountTarget)
	}

	diskKey, sub, _ := strings.Cut(source, "/")
	if !mountKeyRe.MatchString(diskKey) {
		return fmt.Errorf("%q: %w", source, errMountDisk)
	}

	if sub != "" && (!subPathRe.MatchString(sub) || slices.Contains(strings.Split(sub, "/"), "..")) {
		return fmt.Errorf("%q: %w", source, errMountPath)
	}

	return nil
}

// SysctlValues is a sysctl setting's values: a dict of a string or an int
// by sysctl name, each name a kernel parameter's and each value one line.
func SysctlValues(value starlark.Value) (map[string]string, error) {
	dict, ok := value.(*starlark.Dict)
	if !ok {
		return nil, errSysctlDict
	}

	out := map[string]string{}

	for _, item := range dict.Items() {
		name, _ := starlark.AsString(item[0])
		if !sysctlKey.MatchString(name) {
			return nil, fmt.Errorf("host.sysctl: %w: %q", errSysctlKey, name)
		}

		switch value := item[1].(type) {
		case starlark.String:
			out[name] = string(value)
		case starlark.Int:
			out[name] = Text(value)
		default:
			return nil, fmt.Errorf("host.sysctl: %s: got %s: %w", name, item[1].Type(), errSysctlValue)
		}

		if err := oneLine(out[name]); err != nil {
			return nil, fmt.Errorf("host.sysctl: %s: %w", name, errSysctlLine)
		}
	}

	return out, nil
}
