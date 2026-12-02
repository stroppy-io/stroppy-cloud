// Package testing is the @testing module of *_test.star (§19): the stand on
// fixture machines, refusals, failures, golden files and the fake ctx —
// without a cloud.
package testing

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/ctx"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
)

// UpdateEnv rewrites golden files when set to a non-empty value.
const UpdateEnv = "STROPPY_PACK_TEST_UPDATE"

// Machine is a fixture machine (t.machine).
type Machine struct {
	Name     string
	IP       string
	DiskGB   map[string]float64
	Hardware map[string]starlark.Value
}

// Impls are the bodies of @testing.
func Impls() builtins.Impls {
	return builtins.Impls{
		abi.ModTesting + ".t.stand":    standBuiltin,
		abi.ModTesting + ".t.bind":     bindBuiltin,
		abi.ModTesting + ".t.machine":  machineBuiltin,
		abi.ModTesting + ".t.refused":  refusedBuiltin,
		abi.ModTesting + ".t.failed":   failedBuiltin,
		abi.ModTesting + ".t.golden":   goldenBuiltin,
		abi.ModTesting + ".t.eq":       eqBuiltin,
		abi.ModTesting + ".t.fake_ctx": fakeCtxBuiltin,
	}
}

const rootKey = "pack.testing.root"

// WithRoot tells golden where the package root is.
func WithRoot(thread *starlark.Thread, dir string) func() {
	thread.SetLocal(rootKey, dir)
	return func() { thread.SetLocal(rootKey, "") }
}

func rootOf(thread *starlark.Thread) string {
	s, _ := thread.Local(rootKey).(string)
	return s
}

func machineOf(v starlark.Value) (*Machine, bool) {
	o, ok := builtins.AsObject(v, abi.TMachine)
	if !ok {
		return nil, false
	}
	m, ok := o.Payload().(*Machine)
	return m, ok
}

func machineBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	m := &Machine{Name: str(a["name"]), IP: str(a["ip"]), DiskGB: map[string]float64{}, Hardware: starlark.StringDict{}}
	if d, ok := a["disk_gb"].(*starlark.Dict); ok {
		for _, kv := range d.Items() {
			k, _ := starlark.AsString(kv[0])
			m.DiskGB[k], _ = builtins.Number(kv[1])
		}
	}
	if d, ok := a["hardware"].(*starlark.Dict); ok {
		for _, kv := range d.Items() {
			k, _ := starlark.AsString(kv[0])
			m.Hardware[k] = kv[1]
		}
	}
	return machineValue(m, nil, nil), nil
}

// machineValue builds the Starlark machine: name, ip, public_ip, role,
// hardware, disk(key).
func machineValue(m *Machine, role *abi.Role, disks []*abi.DiskDecl) starlark.Value {
	hw := starlark.StringDict{"cpu": starlark.MakeInt(4), "ram_gb": starlark.Float(16), "calib": starlark.NewDict(0)}
	var views []starlark.Value
	for _, d := range disks {
		if gb, ok := m.DiskGB[d.Key]; ok {
			views = append(views, diskView(d, gb))
		}
	}
	hw["disks"] = starlark.NewList(views)
	for k, v := range m.Hardware {
		hw[k] = v
	}
	self := builtins.NewObject(abi.TMachine, "", starlark.StringDict{
		"name": starlark.String(m.Name), "ip": starlark.String(m.IP), "public_ip": starlark.String(""), "role": starlark.String(keyOf(role)),
	}, starlark.StringDict{"hardware": builtins.NewObject(abi.THardware, "", hw, nil, nil, abi.Position{})}, m, abi.Position{})
	self.SetAttrs(starlark.StringDict{"disk": starlark.NewBuiltin("disk", func(_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("disk: one key")
		}
		k, _ := starlark.AsString(args[0])
		for _, d := range disks {
			if d.Key == k {
				return diskView(d, m.DiskGB[k]), nil
			}
		}
		return nil, fmt.Errorf("machine %s has no disk %q", m.Name, k)
	})})
	return self
}

func diskView(d *abi.DiskDecl, gb float64) starlark.Value {
	return builtins.NewObject(abi.TDiskView, "", starlark.StringDict{"gb": starlark.Float(gb), "cls": starlark.String(d.Cls), "mount": starlark.String(d.Mount)}, nil, nil, abi.Position{})
}

func keyOf(r *abi.Role) string {
	if r == nil {
		return ""
	}
	return r.Key
}

func str(v starlark.Value) string {
	s, _ := starlark.AsString(v)
	return s
}

// inputsRecord builds the i record of the test's defaults plus overrides.
func inputsRecord(t *abi.Test, overrides map[string]starlark.Value) (starlark.Value, error) {
	return ctxRecord(t, overrides)
}

func ctxRecord(t *abi.Test, overrides map[string]starlark.Value) (starlark.Value, error) {
	def, err := decl.Defaults(t)
	if err != nil {
		return nil, err
	}
	for k, v := range overrides {
		g, err := builtins.Go(v)
		if err != nil {
			if d, ok := builtins.AsDuration(v); ok {
				g = d
			} else {
				return nil, fmt.Errorf("input %q: %w", k, err)
			}
		}
		def[k] = g
	}
	baked, vr, err := decl.Validate(t, def)
	if err != nil {
		return nil, err
	}
	if len(vr.GetErrors()) > 0 {
		return nil, fmt.Errorf("inputs: %s at %s", vr.GetErrors()[0].GetMessage(), vr.GetErrors()[0].GetPath())
	}
	rec, err := decl.Record(baked)
	if err != nil {
		return nil, err
	}
	return builtins.NewObject(abi.TI, "", rec, nil, nil, abi.Position{}), nil
}

// Bound is the payload of an st built by t.stand/t.bind: the stand, the
// inputs it was built with and its plain form.
type Bound struct {
	Stand  *abi.Stand
	Inputs map[string]starlark.Value
	plain  map[string]any
}

// Plain is the stand's golden form.
func (b *Bound) Plain() map[string]any { return b.plain }

// boundResult is what bind returns: the st value and its payload.
type boundResult struct {
	st starlark.Value
	b  *Bound
}

// bind evaluates stand and binds roles to fixtures.
func bind(thread *starlark.Thread, t *abi.Test, inputs map[string]starlark.Value, provider string, overrides map[string]*Machine) (*boundResult, error) {
	i, err := inputsRecord(t, inputs)
	if err != nil {
		return nil, err
	}
	if t.Schema == nil {
		return nil, fmt.Errorf("test %q: form not built", t.Key)
	}
	decls, err := starlark.Call(thread, t.Stand, starlark.Tuple{i, decl.Env(provider, provider, "", nil)}, nil)
	if err != nil {
		return nil, err
	}
	st, err := decl.StandOf(decls)
	if err != nil {
		return nil, err
	}
	fields := starlark.StringDict{}
	byRole := map[string][]starlark.Value{}
	var machines []starlark.Value
	ip := 1
	for _, r := range st.Roles {
		count := 1
		switch c := r.Count.(type) {
		case starlark.Int:
			n, _ := builtins.Int(c)
			count = n
		default:
			v, err := starlark.Call(thread, r.Count, starlark.Tuple{i}, nil)
			if err != nil {
				return nil, fmt.Errorf("role %q: count: %w", r.Key, err)
			}
			n, ok := builtins.Int(v)
			if !ok || n < 0 {
				return nil, fmt.Errorf("role %q: count: got %s, want int", r.Key, v.Type())
			}
			count = n
		}
		var ms []starlark.Value
		if m, ok := overrides[r.Key]; ok {
			ms = append(ms, machineValue(m, r, r.Disks))
			byRole[r.Key] = ms
			machines = append(machines, ms...)
			continue
		}
		for n := 1; n <= count; n++ {
			m := &Machine{Name: fmt.Sprintf("%s-%d", r.Key, n), IP: "10.0.0." + strconv.Itoa(ip), DiskGB: map[string]float64{}}
			ip++
			for _, d := range r.Disks {
				m.DiskGB[d.Key] = diskGB(thread, d.GB, i)
			}
			ms = append(ms, machineValue(m, r, r.Disks))
		}
		byRole[r.Key] = ms
		machines = append(machines, ms...)
	}
	// Roles: st.db.all() / first() / rest() / count.
	for _, r := range st.Roles {
		ms := byRole[r.Key]
		fields[r.Key] = groupValue(abi.TRole, r.Key, ms)
	}
	// Services and jobs: instances on the machines their selector picks.
	for _, s := range st.Services {
		fields[s.Key] = groupValue(abi.TService, s.Key, selectMachines(byRole, s.On))
	}
	for _, j := range st.Jobs {
		fields[j.Key] = groupValue(abi.TJob, j.Key, selectMachines(byRole, j.On))
	}
	fields["env"] = decl.Env(provider, provider, "", nil)
	fields["machines"] = starlark.NewList(machines)
	var links []starlark.Value
	for _, l := range st.Links {
		links = append(links, builtins.NewObject(abi.TLink, "", starlark.StringDict{"from": starlark.String(l.From.Key), "to": starlark.String(l.To.Key)}, nil, l, abi.Position{}))
	}
	fields["links"] = starlark.NewList(links)
	b := &Bound{Stand: st, Inputs: inputs, plain: standJSON(st, byRole)}
	bound := builtins.NewObject(abi.TSt, "", fields, nil, b, abi.Position{})
	return &boundResult{st: bound, b: b}, nil
}

func diskGB(thread *starlark.Thread, v starlark.Value, i starlark.Value) float64 {
	if n, ok := builtins.Number(v); ok {
		return n
	}
	res, err := starlark.Call(thread, v, starlark.Tuple{i}, nil)
	if err != nil {
		return 0
	}
	n, _ := builtins.Number(res)
	return n
}

// selectMachines picks the machines a selector addresses.
func selectMachines(byRole map[string][]starlark.Value, sel *abi.Selector) []starlark.Value {
	ms := byRole[sel.Role.Key]
	switch {
	case sel.First:
		if len(ms) > 0 {
			return ms[:1]
		}
	case sel.Rest:
		if len(ms) > 1 {
			return ms[1:]
		}
	default:
		return ms
	}
	return nil
}

// groupValue is a bound role, service or job: all(), first(), rest(),
// count, and instances with ip, machine and port(n).
func groupValue(typ, key string, ms []starlark.Value) starlark.Value {
	isRole := typ == abi.TRole
	instances := make([]starlark.Value, 0, len(ms))
	for _, m := range ms {
		if isRole {
			instances = append(instances, m)
			continue
		}
		mo, _ := builtins.AsObject(m, abi.TMachine)
		ip, _ := starlark.AsString(mo.Field("ip"))
		inst := builtins.NewObject(abi.TInstance, "", starlark.StringDict{"ip": starlark.String(ip), "machine": m}, nil, nil, abi.Position{})
		inst.SetAttrs(starlark.StringDict{"port": starlark.NewBuiltin("port", func(_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("port: one number")
			}
			n, _ := builtins.Int(args.Index(0))
			return starlark.MakeInt(n), nil
		})})
		instances = append(instances, inst)
	}
	self := builtins.NewObject(typ, key, starlark.StringDict{"key": starlark.String(key), "count": starlark.MakeInt(len(instances))}, nil, nil, abi.Position{})
	all := func(vs []starlark.Value) []starlark.Value { return vs }
	head := func(vs []starlark.Value) []starlark.Value { return vs[:min(1, len(vs))] }
	tail := func(vs []starlark.Value) []starlark.Value { return vs[min(1, len(vs)):] }
	self.SetAttrs(starlark.StringDict{
		"all": namedPicker("all", instances, all), "first": namedPicker("first", instances, head), "rest": namedPicker("rest", instances, tail),
	})
	return self
}

// namedPicker builds all()/rest() -> list and first() -> one value.
func namedPicker(name string, vs []starlark.Value, f func([]starlark.Value) []starlark.Value) starlark.Value {
	return starlark.NewBuiltin(name, func(_ *starlark.Thread, _ *starlark.Builtin, _ starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
		got := f(vs)
		if name != "first" {
			return starlark.NewList(got), nil
		}
		if len(got) == 0 {
			return nil, fmt.Errorf("first: no machine")
		}
		return got[0], nil
	})
}

func standBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	t, ok := decl.TestOf(a["test"])
	if !ok {
		return nil, fmt.Errorf("t.stand: test: want a test")
	}
	b, err := bind(thread, t, dictOf(a["inputs"]), str(a["provider"]), nil)
	if err != nil {
		return nil, fmt.Errorf("t.stand: %w", err)
	}
	return b.st, nil
}

func bindBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	t, ok := decl.TestOf(a["test"])
	if !ok {
		return nil, fmt.Errorf("t.bind: test: want a test")
	}
	roles := map[string]*Machine{}
	d, ok := a["roles"].(*starlark.Dict)
	if !ok {
		return nil, fmt.Errorf("t.bind: roles: want machine fixtures")
	}
	for _, kv := range d.Items() {
		k, _ := starlark.AsString(kv[0])
		m, ok := machineOf(kv[1])
		if !ok {
			return nil, fmt.Errorf("t.bind: %s: got %s, want t.machine(...)", k, kv[1].Type())
		}
		roles[k] = m
	}
	b, err := bind(thread, t, dictOf(a["inputs"]), "yandex", roles)
	if err != nil {
		return nil, fmt.Errorf("t.bind: %w", err)
	}
	return b.st, nil
}

func dictOf(v starlark.Value) map[string]starlark.Value {
	out := map[string]starlark.Value{}
	if d, ok := v.(*starlark.Dict); ok {
		for _, kv := range d.Items() {
			k, _ := starlark.AsString(kv[0])
			out[k] = kv[1]
		}
	}
	return out
}

// refusedBuiltin asserts can_start(i, st) refuses with the reason.
func refusedBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	t, st, i, err := testStand(thread, a)
	if err != nil {
		return nil, err
	}
	var refusals []decl.Refusal
	restore := decl.WithRefusals(thread, &refusals)
	_, err = starlark.Call(thread, t.CanStart, starlark.Tuple{i, st}, nil)
	restore()
	if err != nil {
		return nil, err
	}
	want, _ := builtins.AsObject(a["refusal"], abi.TRefusal)
	for _, r := range refusals {
		if r.Decl.Key == want.Key() {
			return starlark.None, nil
		}
	}
	got := make([]string, 0, len(refusals))
	for _, r := range refusals {
		got = append(got, r.Decl.Key)
	}
	return nil, fmt.Errorf("can_start did not refuse with %q (refusals: %v)", want.Key(), got)
}

// testStand resolves the test and st arguments of t.refused into the
// test, the st value and the i the st was built with.
func testStand(thread *starlark.Thread, a map[string]starlark.Value) (*abi.Test, starlark.Value, starlark.Value, error) {
	t, ok := decl.TestOf(a["test"])
	if !ok {
		return nil, nil, nil, fmt.Errorf("test: want a test")
	}
	if t.CanStart == nil {
		return nil, nil, nil, fmt.Errorf("test %q declares no can_start", t.Key)
	}
	if !builtins.IsNone(a["st"]) {
		b, ok := builtins.PayloadOf(a["st"]).(*Bound)
		if !ok {
			return nil, nil, nil, fmt.Errorf("st: got %s, want t.stand(...)", a["st"].Type())
		}
		i, err := inputsRecord(t, b.Inputs)
		return t, a["st"], i, err
	}
	inputs := dictOf(a["inputs"])
	b, err := bind(thread, t, inputs, "yandex", nil)
	if err != nil {
		return nil, nil, nil, err
	}
	i, err := inputsRecord(t, inputs)
	return t, b.st, i, err
}

// failedBuiltin runs run(ctx, i, st) against the fake and asserts fail.
func failedBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	t, ok := decl.TestOf(a["test"])
	if !ok {
		return nil, fmt.Errorf("t.failed: test: want a test")
	}
	fake, ok := builtins.PayloadOf(a["ctx"]).(*ctx.Fake)
	if !ok {
		return nil, fmt.Errorf("t.failed: ctx: got %s, want t.fake_ctx(...)", a["ctx"].Type())
	}
	want, _ := builtins.AsObject(a["failure"], abi.TFailure)
	b, err := bind(thread, t, fake.Inputs, "yandex", nil)
	if err != nil {
		return nil, fmt.Errorf("t.failed: %w", err)
	}
	i, err := inputsRecord(t, fake.Inputs)
	if err != nil {
		return nil, err
	}
	if _, err := starlark.Call(thread, t.Run, starlark.Tuple{a["ctx"], i, b.st}, nil); err != nil {
		return nil, err
	}
	if !fake.FailedWith(want.Key()) {
		return nil, fmt.Errorf("run did not fail with %q (failures: %v)", want.Key(), fake.Failures())
	}
	return starlark.None, nil
}

// goldenBuiltin compares the bound stand with a golden file.
func goldenBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	so, ok := builtins.AsObject(a["st"], abi.TSt)
	if !ok {
		return nil, fmt.Errorf("t.golden: st: got %s, want t.stand(...)", a["st"].Type())
	}
	b, ok := builtins.PayloadOf(so).(*Bound)
	if !ok {
		return nil, fmt.Errorf("t.golden: st: got %s, want t.stand(...)", a["st"].Type())
	}
	path, _ := starlark.AsString(a["path"])
	root := rootOf(thread)
	if root == "" {
		return nil, fmt.Errorf("t.golden: no package root")
	}
	raw, err := json.MarshalIndent(b.plain, "", "  ")
	if err != nil {
		return nil, err
	}
	raw = append(raw, '\n')
	if err := insideRoot(root, path); err != nil {
		return nil, fmt.Errorf("t.golden: %w", err)
	}
	full := filepath.Join(root, filepath.FromSlash(path))
	if os.Getenv(UpdateEnv) != "" {
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(full, raw, 0o644); err != nil {
			return nil, err
		}
		return starlark.None, nil
	}
	want, err := os.ReadFile(full)
	if err != nil {
		return nil, fmt.Errorf("t.golden: %w (set %s=1 to write it)", err, UpdateEnv)
	}
	if !bytes.Equal(want, raw) {
		return nil, fmt.Errorf("t.golden: %s differs from the stand (set %s=1 to rewrite)", path, UpdateEnv)
	}
	return starlark.None, nil
}

// insideRoot refuses a path that leaves the package directory.
func insideRoot(root, path string) error {
	rel, err := filepath.Rel(root, filepath.Join(root, filepath.FromSlash(path)))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%q is outside the package", path)
	}
	return nil
}

func eqBuiltin(_ *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	eq, err := starlark.Equal(a["a"], a["b"])
	if err != nil {
		return nil, fmt.Errorf("t.eq: %w", err)
	}
	if !eq {
		return nil, fmt.Errorf("t.eq: %s != %s", a["a"].String(), a["b"].String())
	}
	return starlark.None, nil
}

func fakeCtxBuiltin(_ *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	f := ctx.NewFake()
	if d, ok := a["files"].(*starlark.Dict); ok {
		for _, kv := range d.Items() {
			k, _ := starlark.AsString(kv[0])
			f.Files[k], _ = starlark.AsString(kv[1])
		}
	}
	for k, v := range dictOf(a["inputs"]) {
		f.Inputs[k] = v
	}
	return f.Value()
}

// standJSON is the plain, stable form of a stand declaration: lambdas and
// lazy references appear as their kind, not their value.
func standJSON(st *abi.Stand, byRole map[string][]starlark.Value) map[string]any {
	out := map[string]any{}
	roles := make([]any, 0, len(st.Roles))
	for _, r := range st.Roles {
		roles = append(roles, map[string]any{
			"key": r.Key, "count": plain(r.Count), "size": r.Size, "mem": r.Mem, "generator": r.Load, "labels": r.Labels,
			"disks": disksJSON(r.Disks), "machines": machinesJSON(byRole[r.Key]),
		})
	}
	services := make([]any, 0, len(st.Services))
	for _, s := range st.Services {
		services = append(services, map[string]any{
			"key": s.Key, "on": selectorJSON(s.On), "image": s.Image, "ports": portsJSON(s.Ports), "cmd": plain(s.Cmd), "args": s.Args,
			"env": plain(s.Env), "files": plain(s.Files), "ready": plain(s.Ready), "logs": s.Logs, "scrape": s.Scrape, "after": namedJSON(s.After),
		})
	}
	jobs := make([]any, 0, len(st.Jobs))
	for _, j := range st.Jobs {
		jobs = append(jobs, map[string]any{
			"key": j.Key, "on": selectorJSON(j.On), "image": j.Image, "cmd": plain(j.Cmd), "args": j.Args, "env": plain(j.Env), "files": plain(j.Files), "after": namedJSON(j.After),
		})
	}
	hosts := make([]any, 0, len(st.Hosts))
	for _, h := range st.Hosts {
		hosts = append(hosts, map[string]any{"kind": h.Kind, "on": selectorJSON(h.On), "values": h.Values, "path": h.Path, "value": h.Value, "mode": h.Mode, "owner": h.Owner, "name": h.Name, "enable": h.Enable, "source": h.Source, "fstype": h.FSType, "opts": h.Opts})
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
		out = append(out, map[string]any{"key": d.Key, "gb": plain(d.GB), "cls": d.Cls, "mount": d.Mount})
	}
	return out
}

func machinesJSON(ms []starlark.Value) []any {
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

func selectorJSON(s *abi.Selector) string {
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

func namedJSON(ns []abi.Named) []string {
	out := make([]string, 0, len(ns))
	for _, n := range ns {
		out = append(out, n.Key)
	}
	sort.Strings(out)
	return out
}

func portsJSON(p []int) []int {
	out := make([]int, len(p))
	copy(out, p)
	sort.Ints(out)
	return out
}

// plain renders a value as a golden sees it: a literal as itself, a
// function as "fn", a lazy reference as "ref".
func plain(v starlark.Value) any {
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
