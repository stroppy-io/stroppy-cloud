package abi

import (
	"fmt"
	"time"

	schemapb "github.com/gopherex/schemapb/go/schemapb"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// The Go shapes a test declaration resolves to. Code (stand, run, lambdas,
// widget trees) stays a Starlark value: the pipeline interpreter executes it;
// everything the core reads without executing is plain data.

// Position is where a value was created.
type Position struct {
	File string
	Line int
	Col  int
}

// Manifest is pack.star's pack(...) call.
type Manifest struct {
	Name        string            `json:"name"`    // owner/name
	Version     string            `json:"version"` // X.Y.Z or X.Y.Z-rc.N
	ABI         int               `json:"abi"`
	Deps        map[string]string `json:"deps,omitempty"` // owner/name@vN -> minimal version
	Exports     []string          `json:"exports"`
	Locales     string            `json:"locales,omitempty"` // directory; "" = none
	Description string            `json:"description,omitempty"`
	Pos         Position          `json:"-"`
}

// Check validates what the platform decides: the version's shape and the
// ABI the core can run. The pack builtin and every publish run it.
func (m *Manifest) Check() error {
	if _, err := version.Parse(m.Version); err != nil {
		return fmt.Errorf("version %q is not X.Y.Z or X.Y.Z-rc.N", m.Version)
	}
	if m.ABI < 1 || m.ABI > ABI {
		return fmt.Errorf("abi %d: the core's ABI is %d, a package requires 1..%d", m.ABI, ABI, ABI)
	}
	return nil
}

// PreRelease reports whether the version is X.Y.Z-rc.N.
func (m Manifest) PreRelease() bool {
	_, pre := splitVersion(m.Version)
	return pre != ""
}

func splitVersion(v string) (base, pre string) {
	for i := 0; i+3 < len(v); i++ {
		if v[i] == '-' && v[i+1] == 'r' && v[i+2] == 'c' && v[i+3] == '.' {
			return v[:i], v[i+1:]
		}
	}
	return v, ""
}

// Input is one field of the launch form.
type Input struct {
	Key    string
	Kind   string // int, float, bool, str, text, choice, duration, size
	Field  *schemapb.Schema_Field
	When   string // CEL over root; "" = always
	HasDef bool
	Def    starlark.Value
	Pos    Position
}

// Step is a declared step.
type Step struct {
	Key      string
	Expected starlark.Value // Duration or function of i; nil = none
	Progress *Progress
	Pos      Position
}

// Progress is where a step's share and activities come from.
type Progress struct {
	Ratio      starlark.Value
	Activities starlark.Value
}

// Aggregate is a result over a step window.
type Aggregate struct {
	Fn   string // avg, max, min, p50, p95, p99, last
	Over *Step
}

// Measure is a declared quantity.
type Measure struct {
	Key    string
	Unit   string
	Better string // higher | lower
	Series starlark.Value
	Result *Aggregate
	By     []string
	Pos    Position
}

// Alert is a series check.
type Alert struct {
	Key     string
	Measure *Measure
	Above   *float64
	Below   *float64
	Level   string // warn | fail
	Hold    time.Duration
	Pos     Position
}

// File is a run file.
type File struct {
	Key    string
	Kind   string // json | text | archive
	Schema starlark.Value
	Pos    Position
}

// Failure is a declared test failure reason.
type Failure struct {
	Key    string
	Params []string
	Pos    Position
}

// Refusal is a declared launch refusal reason.
type Refusal struct {
	Key    string
	Field  *Input
	Params []string
	Pos    Position
}

// Rank is a rating over the results.
type Rank struct {
	Key       string
	Measure   *Measure
	Aggregate string // best | median | latest
	CompareBy []starlark.Value
	Partition []starlark.Value
	Pos       Position
}

// Label is a platform label object (hw_class, hw_fingerprint, origin, provider).
type Label struct {
	Name string
}

// Rule is a form-wide CEL rule.
type Rule struct {
	Expr string `json:"expr"`
	Key  string `json:"key"`
}

// Pages holds the surfaces; a nil field takes its default (§13.1).
type Pages struct {
	Row      starlark.Value
	Results  starlark.Value
	Overview starlark.Value
	Sidebar  starlark.Value
	Report   starlark.Value
	Card     starlark.Value
	Tile     starlark.Value
	Compare  starlark.Value
}

// Surfaces are the pages fields by name.
var Surfaces = []string{"row", "results", "overview", "sidebar", "report", "card", "tile", "compare"}

// Set sets a surface's value.
func (p *Pages) Set(name string, v starlark.Value) {
	switch name {
	case "row":
		p.Row = v
	case "results":
		p.Results = v
	case "overview":
		p.Overview = v
	case "sidebar":
		p.Sidebar = v
	case "report":
		p.Report = v
	case "card":
		p.Card = v
	case "tile":
		p.Tile = v
	case "compare":
		p.Compare = v
	}
}

// Get returns a surface's value by name (nil = default).
func (p Pages) Get(name string) starlark.Value {
	switch name {
	case "row":
		return p.Row
	case "results":
		return p.Results
	case "overview":
		return p.Overview
	case "sidebar":
		return p.Sidebar
	case "report":
		return p.Report
	case "card":
		return p.Card
	case "tile":
		return p.Tile
	case "compare":
		return p.Compare
	}
	return nil
}

// Test is the evaluated test(...) export.
type Test struct {
	Key      string
	Module   string // owner/name@version/path.star of the exporting file
	Pack     *Manifest
	Inputs   []*Input
	Schema   *schemapb.Schema
	Stand    starlark.Value
	CanStart starlark.Value
	Run      starlark.Value
	Steps    []*Step
	Measures []*Measure
	Alerts   []*Alert
	Files    []*File
	Failures []*Failure
	Refusals []*Refusal
	Ranks    []*Rank
	Rules    []*Rule
	Pages    Pages
	Pos      Position
}

// Address is the test's address: owner/name@version/key.
func (t *Test) Address() string {
	if t.Pack == nil {
		return t.Key
	}
	return t.Pack.Name + "@" + t.Pack.Version + "/" + t.Key
}

// Input returns the input by key.
func (t *Test) Input(key string) *Input {
	for _, in := range t.Inputs {
		if in.Key == key {
			return in
		}
	}
	return nil
}

// Step returns the step by key.
func (t *Test) Step(key string) *Step {
	for _, s := range t.Steps {
		if s.Key == key {
			return s
		}
	}
	return nil
}

// Measure returns the measure by key.
func (t *Test) Measure(key string) *Measure {
	for _, m := range t.Measures {
		if m.Key == key {
			return m
		}
	}
	return nil
}

// Stand declarations (what stand(i, env) returns), extracted from the
// Starlark objects.

// Role is a group of machines.
type Role struct {
	Key    string
	Count  starlark.Value // int or function of i
	Size   string
	Mem    string
	Disks  []*DiskDecl
	Load   bool
	Labels map[string]string
	Pos    Position
}

// DiskDecl is a disk of a role.
type DiskDecl struct {
	Key   string
	GB    starlark.Value // number or function of i
	Cls   string
	Mount string
}

// Selector picks machines of a role: all, the first, the rest, or one index.
type Selector struct {
	Role  *Role
	First bool
	Rest  bool
	Index int // -1 = not a fixed index
}

// Service is a long-running container.
type Service struct {
	Key    string
	On     *Selector
	Image  string
	Ports  []int
	Cmd    starlark.Value
	Args   []string
	Env    starlark.Value
	Files  starlark.Value
	Ready  starlark.Value
	Logs   string
	Scrape string
	After  []Named
	Pos    Position
}

// Job is a one-shot container.
type Job struct {
	Key   string
	On    *Selector
	Image string
	Cmd   starlark.Value
	Args  []string
	Env   starlark.Value
	Files starlark.Value
	After []Named
	Pos   Position
}

// Named is something with an order key (a service or a job) for `after`.
type Named struct {
	Kind string // service | job
	Key  string
}

// Link is a declared connection.
type Link struct {
	From Named
	To   Named
}

// HostSetting is a reversible host change.
type HostSetting struct {
	Kind    string // sysctl | sysfs | dir | unit | mount
	On      *Selector
	Values  map[string]string // sysctl
	Path    string            // sysfs, dir, mount
	Value   string            // sysfs
	Mode    string            // dir, mount (opts joined)
	Owner   string            // dir
	Name    string            // unit
	Content string            // unit
	Enable  bool              // unit
	Source  string            // mount
	FSType  string            // mount
	Opts    []string          // mount
}

// Stand is the extracted declaration.
type Stand struct {
	Roles    []*Role
	Services []*Service
	Jobs     []*Job
	Hosts    []*HostSetting
	Links    []*Link
}

// Role returns the role by key.
func (s *Stand) Role(key string) *Role {
	for _, r := range s.Roles {
		if r.Key == key {
			return r
		}
	}
	return nil
}

// Service returns the service by key.
func (s *Stand) Service(key string) *Service {
	for _, r := range s.Services {
		if r.Key == key {
			return r
		}
	}
	return nil
}

// Keys are the stand object keys (roles, services, jobs): the fields of st.
func (s *Stand) Keys() []string {
	out := make([]string, 0, len(s.Roles)+len(s.Services)+len(s.Jobs))
	for _, r := range s.Roles {
		out = append(out, r.Key)
	}
	for _, r := range s.Services {
		out = append(out, r.Key)
	}
	for _, r := range s.Jobs {
		out = append(out, r.Key)
	}
	return out
}

// Reserved are the st keys the platform keeps (§7.3).
var Reserved = []string{"env", "machines", "links"}

// Sizes is the nominal class ladder (§10.1); mems are the memory profiles.
var (
	Sizes = []string{"xs", "s", "m", "l", "xl", "xxl", "3xl"}
	Mems  = []string{"highcpu", "standard", "highmem"}
)

// KeyPattern is the shape of every key: [a-z][a-z0-9_]*.
const KeyPattern = `^[a-z][a-z0-9_]*$`
