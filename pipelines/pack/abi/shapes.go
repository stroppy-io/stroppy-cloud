package abi

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.starlark.net/starlark"

	schemapb "github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// The Go shapes a test declaration resolves to. Code (stand, run, lambdas,
// widget trees) stays a Starlark value: the pipeline interpreter executes it;
// everything the core reads without executing is plain data.

// MaxPort is the largest port a service may publish or scrape on.
const MaxPort = 65535

// errScrape is a scrape that names no port and path the service can be read on.
var errScrape = errors.New("not a scrape endpoint")

// Errors of the manifest's own checks.
var (
	errVersionShape = errors.New("is not X.Y.Z or X.Y.Z-rc.N")
	errABIRange     = errors.New("the core's ABI is")
)

// Position is where a value was created.
type Position struct {
	File string
	Line int
	Col  int
}

// ManifestKind is what a published module is.
type ManifestKind string

// The two kinds: a package is one part, a test is what is assembled of them
// and run.
const (
	KindPackage ManifestKind = "package"
	KindTest    ManifestKind = "test"
)

// Manifest is what a module says of itself: pack.star's pack(...) call, or
// the head of test.star's test(...) call.
type Manifest struct {
	Kind    ManifestKind      `json:"kind"`
	Name    string            `json:"name"`    // owner/name
	Version string            `json:"version"` // X.Y.Z or X.Y.Z-rc.N
	ABI     int               `json:"abi"`
	Deps    map[string]string `json:"deps,omitempty"`    // owner/name@vN -> minimal version
	Locales string            `json:"locales,omitempty"` // directory; "" = none
	Pos     Position          `json:"-"`
}

// Check validates what the platform decides: the version's shape and the
// ABI the core can run. The pack builtin and every publish run it.
func (m *Manifest) Check() error {
	if _, err := version.Parse(m.Version); err != nil {
		return fmt.Errorf("version %q: %w", m.Version, errVersionShape)
	}

	if m.ABI < 1 || m.ABI > ABI {
		return fmt.Errorf("abi %d: %w %d, a package requires 1..%d", m.ABI, errABIRange, ABI, ABI)
	}

	return nil
}

// PreRelease reports whether the version is X.Y.Z-rc.N.
func (m Manifest) PreRelease() bool {
	_, pre := splitVersion(m.Version)

	return pre != ""
}

// splitVersion is a version without and with its rc part.
func splitVersion(v string) (string, string) {
	if at := strings.Index(v, "-rc."); at >= 0 {
		return v[:at], v[at+1:]
	}

	return v, ""
}

// Input is one field of the launch form.
type Input struct {
	Key    string
	Kind   string // int, float, bool, string, text, choice, duration, size, json, object, list, map, oneof
	Field  *schemapb.Schema_Field
	When   string // CEL over root; "" = always
	HasDef bool
	Def    starlark.Value
	Pos    Position
	// Owner is the place of the package that declared the input
	// (owner/name@version): the input's words are that package's, whatever
	// test of whichever package the input is part of.
	Owner string
	// Facet is what the input is in the run list (one of the Facet
	// constants); "" is a setting the list neither shows nor compares by.
	Facet string
}

// Facets of an input: what it is in the run list.
const (
	// FacetSystem names a part of the system under test; always shown.
	FacetSystem = "system"
	// FacetOption is a part the system may have: a number or a choice is
	// always shown, a switch when the launch turned it.
	FacetOption = "option"
	// FacetTopology is how many of a part there are; the stand shows it.
	FacetTopology = "topology"
	FacetScale    = "scale"
	FacetWorkload = "workload"
)

// Paths are the input's text paths: its key, then every nested field
// (object fields, a list item's or a map value's fields, oneof variants and
// their fields) as key.field, sorted. Texts are inputs.<path>.
func (in *Input) Paths() []string {
	set := map[string]bool{in.Key: true}
	nestedPaths(in.Field, in.Key, set)

	return sortedKeys(set)
}

// Groups are the form sections the input and its nested fields name, sorted.
func (in *Input) Groups() []string {
	set := map[string]bool{}

	walkFields(in.Field, func(f *schemapb.Schema_Field) {
		if f.GetGroup() != "" {
			set[f.GetGroup()] = true
		}
	})

	return sortedKeys(set)
}

// RuleKeys are the keys of the rules of the input and its nested fields,
// sorted. Texts are rules.<key>.
func (in *Input) RuleKeys() []string {
	set := map[string]bool{}

	walkFields(in.Field, func(f *schemapb.Schema_Field) {
		for _, rule := range f.GetRules() {
			set[rule.GetId()] = true
		}
	})

	return sortedKeys(set)
}

// HoldsSecret reports an input that is a secret or has one inside.
func (in *Input) HoldsSecret() bool {
	secret := false

	walkFields(in.Field, func(f *schemapb.Schema_Field) { secret = secret || f.GetSecret() })

	return secret
}

// nestedPaths adds the paths of the fields nested in field under prefix.
func nestedPaths(field *schemapb.Schema_Field, prefix string, set map[string]bool) {
	for _, child := range childFields(field) {
		set[prefix+"."+child.GetName()] = true
		nestedPaths(child, prefix+"."+child.GetName(), set)
	}

	for variant := range field.GetOneOf().GetVariants() {
		set[prefix+"."+variant] = true
	}
}

// childFields are the fields nested directly in field: an object's fields,
// a list item's or a map value's fields when they are objects, every
// variant's fields of a oneof.
func childFields(field *schemapb.Schema_Field) []*schemapb.Schema_Field {
	switch {
	case field.GetObject() != nil:
		return field.GetObject().GetSchema().GetFields()
	case field.GetList() != nil:
		if items := field.GetList().GetItems(); len(items) > 0 {
			return childFields(items[0])
		}
	case field.GetMap() != nil:
		return childFields(field.GetMap().GetValueField())
	case field.GetOneOf() != nil:
		var out []*schemapb.Schema_Field
		for _, variant := range sortedKeys(field.GetOneOf().GetVariants()) {
			out = append(out, field.GetOneOf().GetVariants()[variant].GetFields()...)
		}

		return out
	}

	return nil
}

// walkFields visits field and every field nested in it, a list's item and
// a map's value field included: their own rules and groups are theirs.
func walkFields(field *schemapb.Schema_Field, visit func(*schemapb.Schema_Field)) {
	visit(field)

	switch {
	case field.GetList() != nil:
		if items := field.GetList().GetItems(); len(items) > 0 {
			walkFields(items[0], visit)
		}

		return
	case field.GetMap() != nil:
		walkFields(field.GetMap().GetValueField(), visit)

		return
	}

	for _, child := range childFields(field) {
		walkFields(child, visit)
	}
}

func sortedKeys[V any](set map[string]V) []string {
	return slices.Sorted(maps.Keys(set))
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

// Pick is a metric the Metrics tab of a run opens with, the way its
// explorer picks one: a recorded name with how it is read, or a whole
// expression that aggregates by itself.
type Pick struct {
	Key  string
	Name string
	Expr string
	Fn   string // value | rate; empty is value
	By   []string
	Agg  string // sum | avg | max | min; empty is sum
	Pos  Position
}

// Label is a platform label object (hw_class, hw_fingerprint, origin, provider).
type Label struct {
	Name string
}

// At opens a step's window when a source turns positive: a phase of a
// tool's run the tool itself announces.
type At struct {
	When starlark.Value // source
	Step *Step
}

// Rule is a form-wide CEL rule.
type Rule struct {
	Expr string `json:"expr"`
	Key  string `json:"key"`
}

// Surfaces of pages(...), by the name they are declared and read under.
const (
	SurfaceRow      = "row"
	SurfaceResults  = "results"
	SurfaceOverview = "overview"
	SurfaceSidebar  = "sidebar"
	SurfaceReport   = "report"
	SurfaceCard     = "card"
	SurfaceTile     = "tile"
	SurfaceCompare  = "compare"
)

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
func Surfaces() []string {
	return []string{
		SurfaceRow, SurfaceResults, SurfaceOverview, SurfaceSidebar,
		SurfaceReport, SurfaceCard, SurfaceTile, SurfaceCompare,
	}
}

// Set sets a surface's value.
func (p *Pages) Set(name string, value starlark.Value) {
	switch name {
	case SurfaceRow:
		p.Row = value
	case SurfaceResults:
		p.Results = value
	case SurfaceOverview:
		p.Overview = value
	case SurfaceSidebar:
		p.Sidebar = value
	case SurfaceReport:
		p.Report = value
	case SurfaceCard:
		p.Card = value
	case SurfaceTile:
		p.Tile = value
	case SurfaceCompare:
		p.Compare = value
	}
}

// Get returns a surface's value by name (nil = default).
func (p Pages) Get(name string) starlark.Value {
	switch name {
	case SurfaceRow:
		return p.Row
	case SurfaceResults:
		return p.Results
	case SurfaceOverview:
		return p.Overview
	case SurfaceSidebar:
		return p.Sidebar
	case SurfaceReport:
		return p.Report
	case SurfaceCard:
		return p.Card
	case SurfaceTile:
		return p.Tile
	case SurfaceCompare:
		return p.Compare
	}

	return nil
}

// Test is the evaluated test(...) export.
type Test struct {
	Name     string // owner/name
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
	Metrics  []*Pick
	Ranks    []*Rank
	Rules    []*Rule
	Pages    Pages
	// Scores are the measures that may be the score of a run, the main one
	// first: the first one the run recorded is. None when the test has no score.
	Scores []*Measure
	// System is the name of the system under test in the run list; "" when
	// an input names it.
	System string
	// SystemParts names what is under test part by part, name -> version: a
	// dict, or a function of the inputs. Nil: the inputs name it.
	SystemParts starlark.Value
	Pos         Position
}

// Address is the test's address: owner/name@version.
func (t *Test) Address() string { return t.Pack.Name + "@" + t.Pack.Version }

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
	Key        string
	Count      starlark.Value // int or function of i
	Disks      []*DiskDecl
	Load       bool
	Labels     map[string]string
	ZoneSpread int
	Pos        Position
}

// TLS is membership in a run's TLS group: the platform mounts the group's
// CA and the member's certificate and key into Dir. A node certificate
// (User empty) names every machine of the stand; a client one names User.
type TLS struct {
	Group string
	Dir   string
	User  string
}

// IsZero reports no membership.
func (t TLS) IsZero() bool { return t.Group == "" }

// DiskDecl is a disk of a role.
type DiskDecl struct {
	Key string
	// Need is what the workload takes, number or function of i: the least
	// size the launch may give the disk, and its size when the launch gives
	// none. None: the launch has to size it.
	Need  starlark.Value
	Cls   string
	Mount string
	// FS is the filesystem a new disk with a mount point is formatted with.
	FS string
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
	Key           string
	On            *Selector
	Image         string
	Ports         []int
	Cmd           starlark.Value
	Entrypoint    []string
	Args          []string
	Env           starlark.Value
	Files         starlark.Value
	Ready         starlark.Value
	ReadyInterval time.Duration
	ReadyAttempts int
	Logs          string
	// Scrape is the service's metrics endpoint: a port with a path
	// (":9187/metrics"), else a path on the first port.
	Scrape   string
	After    []Named
	TLS      TLS
	SSHGroup string
	SSHDir   string
	// Restart is the restart policy: always or on-failure ("" = unless
	// stopped: back after a crash or a Docker restart, not after the
	// platform stops it).
	Restart string
	// Mounts are bind mounts: container path -> host path.
	Mounts map[string]string
	// Ulimits are the container's rlimits by name, soft and hard alike.
	Ulimits map[string]int64
	// ShmSizeMB sizes /dev/shm (0 = Docker's default).
	ShmSizeMB int64
	// SecurityOpt are docker --security-opt values.
	SecurityOpt []string
	Pos         Position
}

// scrapeUserRe is a user name a scrape may ask as.
var scrapeUserRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// ScrapeURL is where the service's metrics are read on its machine: the
// port the scrape names before its path (":9187/metrics"), else the
// service's first port. No scrape is no URL; a scrape that is neither
// form, or a path on a service without ports, is refused.
func (s *Service) ScrapeURL() (string, error) {
	port, path, err := s.scrapeAt()
	if err != nil || port == 0 {
		return "", err
	}

	user, _ := s.scrapeUser()
	if user != "" {
		user += "@"
	}

	return fmt.Sprintf("http://%s127.0.0.1:%d/%s", user, port, path), nil
}

// scrapeUser is the user a scrape asks as ("stroppy@:8080/metrics"), for a
// server that answers its metrics to a named user only, and the rest of the
// scrape. A user is a name, never a password: the scrape is no secret.
func (s *Service) scrapeUser() (string, string) {
	user, rest, named := strings.Cut(s.Scrape, "@")
	if !named || !scrapeUserRe.MatchString(user) {
		return "", s.Scrape
	}

	return user, rest
}

// ScrapePort is the port the service's metrics listen on (0 = no scrape):
// a port of the machine like those it declares.
func (s *Service) ScrapePort() (int, error) {
	port, _, err := s.scrapeAt()

	return port, err
}

// scrapeAt is the scrape's port and path.
func (s *Service) scrapeAt() (int, string, error) {
	_, scrape := s.scrapeUser()
	if scrape == "" {
		return 0, "", nil
	}

	if !strings.HasPrefix(scrape, ":") {
		if !strings.HasPrefix(scrape, "/") {
			return 0, "", fmt.Errorf("scrape %q: want :port/path or /path: %w", scrape, errScrape)
		}

		if len(s.Ports) == 0 {
			return 0, "", fmt.Errorf("scrape %q: the service has no port: %w", scrape, errScrape)
		}

		scrape = fmt.Sprintf(":%d%s", s.Ports[0], scrape)
	}

	port, path, found := strings.Cut(scrape[1:], "/")

	number, err := strconv.Atoi(port)
	if !found || path == "" || err != nil {
		return 0, "", fmt.Errorf("scrape %q: want :port/path or /path: %w", s.Scrape, errScrape)
	}

	if number < 1 || number > MaxPort {
		return 0, "", fmt.Errorf("scrape %q: want 1..%d: %w", s.Scrape, MaxPort, errScrape)
	}

	return number, path, nil
}

// Job is a one-shot container.
type Job struct {
	Key        string
	On         *Selector
	TLS        TLS
	Image      string
	Cmd        starlark.Value
	Entrypoint []string
	Args       []string
	Env        starlark.Value
	Files      starlark.Value
	After      []Named
	// Mounts are bind mounts: container path -> host path.
	Mounts map[string]string
	// Ulimits are the container's rlimits by name, soft and hard alike.
	Ulimits map[string]int64
	// ShmSizeMB sizes /dev/shm (0 = Docker's default).
	ShmSizeMB int64
	// SecurityOpt are docker --security-opt values.
	SecurityOpt []string
	Pos         Position
}

// Named is something with an order key (a service or a job) for `after`.
type Named struct {
	Kind string // service | job
	Key  string
	// Process is the process of the service a link ends at; nil: the
	// service as a whole.
	Process *Process
}

// Name is what the topology calls it: the process, else the key.
func (n Named) Name() string {
	if n.Process != nil {
		return n.Process.Key
	}

	return n.Key
}

// Process is one of several programs a service's container runs, when others
// talk to it apart from the service: a manager beside the server it starts.
type Process struct {
	Key     string
	Service string
	Port    int
	Pos     Position
}

// Link is a declared connection.
type Link struct {
	From Named
	To   Named
	// Protocol is how the two talk, as Graphene's flows name it.
	Protocol string
	// Port is the port dialed; zero: the first the target declares.
	Port int
	// Label says what the link carries.
	Label string
	// Local is a link to the instance on the same machine only.
	Local bool
}

// HostSetting is a reversible host change.
type HostSetting struct {
	Kind   string // sysctl | sysfs | dir | unit | mount
	On     *Selector
	Values map[string]string // sysctl
	// ValuesFn is sysctl values as a function of the machine, evaluated
	// once per machine when the machines are bound.
	ValuesFn starlark.Value
	Path     string   // sysfs, dir, mount
	Value    string   // sysfs
	Mode     string   // dir, mount (opts joined)
	Owner    string   // dir
	Name     string   // unit
	Content  string   // unit
	Enable   bool     // unit
	Source   string   // mount
	FSType   string   // mount
	Opts     []string // mount
}

// Stand is the extracted declaration.
type Stand struct {
	Roles    []*Role
	Services []*Service
	Jobs     []*Job
	Hosts    []*HostSetting
	Links    []*Link
	// Resources are the provider resources stand declares (a bucket, a
	// database), as the objects the provider's builtins made.
	Resources []*Resource
}

// Resource is a provider resource declared by stand: the object as
// declared, kept for the interpreter, which reads each provider's
// payload from it.
type Resource struct {
	Type  string
	Key   string
	Value starlark.Value
	Pos   Position
}

// IsResourceType tells an object type of a provider's resources: the ABI
// names them `<provider>.<resource>`, the only object types with a dot.
func IsResourceType(typ string) bool { return strings.Contains(typ, ".") }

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
	out := make([]string, 0, len(s.Roles)+len(s.Services)+len(s.Jobs)+len(s.Resources))
	for _, r := range s.Roles {
		out = append(out, r.Key)
	}

	for _, r := range s.Services {
		out = append(out, r.Key)
	}

	for _, r := range s.Jobs {
		out = append(out, r.Key)
	}

	for _, res := range s.Resources {
		out = append(out, res.Key)
	}

	return out
}

// Reserved are the st keys the platform keeps (§7.3).
func Reserved() []string { return []string{"env", "machines", "links"} }

// KeyPattern is the shape of every key: [a-z][a-z0-9_]*.
const KeyPattern = `^[a-z][a-z0-9_]*$`
