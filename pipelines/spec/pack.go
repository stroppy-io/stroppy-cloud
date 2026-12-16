package spec

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// PackRun is the input of stroppy-pack-run (design §6, §8, §11): a
// published test with its pinned closure, the inputs and the binding.
// The closure travels by digest: the interpreter fetches its blobs from
// the registry with the run's scoped token and checks every hash.
type PackRun struct {
	RunID    string         `json:"run_id"`
	Tenant   string         `json:"tenant"`
	Provider Provider       `json:"provider"`
	Network  Network        `json:"network"`
	Registry Registry       `json:"registry"`
	Closure  ClosureRef     `json:"closure"`
	Test     string         `json:"test"`
	Inputs   map[string]any `json:"inputs,omitempty"`
	Binding  Binding        `json:"binding,omitzero"`
	// Observability is what the containers get (OTLP endpoint, labels).
	Observability Observability `json:"observability,omitzero"`
	// Profile is the launch profile's name (env.profile).
	Profile string `json:"profile,omitempty"`
	// Machines is how the run creates a machine: the boot image family and
	// the disk type of the profile's catalog.
	Machines MachineDefaults `json:"machines"`
	// Lineup is the ladder the stand's sizes mean.
	Lineup Lineup `json:"lineup"`
	// Calibration is how the run measures its machines.
	Calibration Calibration `json:"calibration,omitzero"`
	// Calibs are measurements the stand already has, by machine name: a
	// machine with one of the run's version is not measured again.
	Calibs map[string]Calib `json:"calibs,omitempty"`
	// Stands are the existing stands a binding names, as the server read
	// them from Graphene; KeepStand is the named stand a kept run's records
	// go to; Stand is what the run does to a stand instead of running a
	// test.
	Stands    map[string]BroughtStand `json:"stands,omitempty"`
	KeepStand string                  `json:"keep_stand,omitempty"`
	Stand     *StandOp                `json:"stand,omitzero"`
	// MetricsURL is the Victoria the wait.until and progress primitives
	// query; empty refuses them at the start.
	MetricsURL string     `json:"metrics_url,omitempty"`
	Limits     PackLimits `json:"limits"`
	Keep       Duration   `json:"keep,omitempty"`
}

// MachineDefaults is how a run's machines are made.
type MachineDefaults struct {
	Image    string `json:"image"`
	DiskType string `json:"disk_type"`
	Zone     string `json:"zone"`
	// DiskClasses are the profile's disk classes by name.
	DiskClasses map[string]string `json:"disk_classes,omitempty"`
}

// Registry is the stroppy-cloud registry as the interpreter reaches it: the
// server's URL and the Graphene secret holding the run's scoped token.
type Registry struct {
	URL         string `json:"url"`
	TokenSecret string `json:"token_secret"`
}

// ClosureRef names a closure by its digest: the sha256 of the closure
// document without content.
type ClosureRef struct {
	SHA256 string `json:"sha256"`
}

// Binding is what the preset binds (§8): roles to existing stands and
// resources to given endpoints. What is not bound is created at the
// provider.
type Binding struct {
	// Stands binds a role to an existing stand's machines; refused until
	// stands are leased (1.6).
	Stands map[string]StandBinding `json:"stands,omitempty"`
	// External binds a provider resource to a given endpoint and secret.
	External map[string]ExternalBinding `json:"external,omitempty"`
}

// StandBinding is a role on the machines of an existing stand (design
// §9): the machines by name, or the first `count` machines whose labels
// match Select; with Reuse the services the stand keeps are compared with
// the declaration and attached when they match.
type StandBinding struct {
	Stand    string            `json:"stand"`
	Machines []string          `json:"machines,omitempty"`
	Select   map[string]string `json:"select,omitempty"`
	Reuse    bool              `json:"reuse,omitempty"`
}

// ExternalBinding is a resource brought by the launcher.
type ExternalBinding struct {
	Endpoint string `json:"endpoint"`
	Secret   string `json:"secret,omitempty"`
}

// PackLimits bound a run. They come from the server's configuration: no
// number of the run lives in the interpreter's code.
type PackLimits struct {
	// RunTimeoutMS bounds the whole run.
	RunTimeoutMS int64 `json:"run_timeout_ms"`
	// StepTimeoutFactor and StepTimeoutSlackMS bound a step with an
	// expected duration: expected × factor + slack. A step without one is
	// bounded by the run alone.
	StepTimeoutFactor  float64 `json:"step_timeout_factor"`
	StepTimeoutSlackMS int64   `json:"step_timeout_slack_ms"`
	// ProgressIntervalMS is how often a step's progress is read.
	ProgressIntervalMS int64 `json:"progress_interval_ms"`
	// MaxSteps is the Starlark step budget of run().
	MaxSteps uint64 `json:"max_steps"`
	// MaxRecords caps ctx.record rows.
	MaxRecords int `json:"max_records"`
	// MaxMachines caps what one run may create.
	MaxMachines int `json:"max_machines"`
}

// Errors of a pack run's input (its validation).
var (
	ErrRunIdentity     = errors.New("run_id and tenant are required")
	ErrClosureDigest   = errors.New("closure.sha256 must be sha256:<64 hex digits>")
	ErrRegistry        = errors.New("registry.url and registry.token_secret are required")
	ErrMachineDefaults = errors.New("machines.image, machines.disk_type and machines.zone are required")
	ErrTestAddress     = errors.New("want owner/name@vN/<version>/<key>")
	ErrRunTimeout      = errors.New("limits.run_timeout_ms must be positive")
	ErrStepFactor      = errors.New("limits.step_timeout_factor must be at least 1")
	ErrLimitsShape     = errors.New("limits.step_timeout_slack_ms must not be negative, " +
		"progress_interval_ms must be positive")
	ErrLimitsBudget = errors.New("limits.max_steps, limits.max_records and limits.max_machines must be positive")
	ErrHashMismatch = errors.New("content does not match its hash")
	ErrSizeMismatch = errors.New("size does not match the bytes")
)

// RunTimeout is the run's bound.
func (l PackLimits) RunTimeout() time.Duration {
	return time.Duration(l.RunTimeoutMS) * time.Millisecond
}

// StepLimit is a step's bound from its expected duration: zero when the
// step expects nothing (the run's bound alone applies).
func (l PackLimits) StepLimit(expected time.Duration) time.Duration {
	if expected <= 0 {
		return 0
	}

	return time.Duration(float64(expected)*l.StepTimeoutFactor) + time.Duration(l.StepTimeoutSlackMS)*time.Millisecond
}

// ProgressInterval is the progress polling step.
func (l PackLimits) ProgressInterval() time.Duration {
	return time.Duration(l.ProgressIntervalMS) * time.Millisecond
}

// Validate refuses a limit set the interpreter cannot run with.
func (l PackLimits) Validate() error {
	if l.RunTimeoutMS <= 0 {
		return ErrRunTimeout
	}

	if l.StepTimeoutFactor < 1 {
		return ErrStepFactor
	}

	if l.StepTimeoutSlackMS < 0 || l.ProgressIntervalMS <= 0 {
		return ErrLimitsShape
	}

	if l.MaxSteps == 0 || l.MaxRecords <= 0 || l.MaxMachines <= 0 {
		return ErrLimitsBudget
	}

	return nil
}

// TestAddress is a test's address split: owner/name@vN, the version, the key.
type TestAddress struct {
	Module  string
	Version string
	Key     string
}

// Address parses owner/name@vN/<version>/<key>.
func (r *PackRun) Address() (TestAddress, error) {
	majorAt := strings.Index(r.Test, "@")
	if majorAt < 0 {
		return TestAddress{}, fmt.Errorf("test %q: %w", r.Test, ErrTestAddress)
	}

	rest := strings.Split(r.Test[majorAt+1:], "/")
	if len(rest) != 3 || rest[1] == "" || rest[2] == "" || !strings.HasPrefix(rest[0], "v") {
		return TestAddress{}, fmt.Errorf("test %q: %w", r.Test, ErrTestAddress)
	}

	return TestAddress{Module: r.Test[:majorAt] + "@" + rest[0], Version: rest[1], Key: rest[2]}, nil
}

// Validate refuses what the interpreter would trip on late.
func (r *PackRun) Validate() error {
	if r.RunID == "" || r.Tenant == "" {
		return ErrRunIdentity
	}

	// A test's code travels by digest; a stand operation without a test
	// (an enrollment) reads no closure.
	if r.Test != "" && !validDigest(r.Closure.SHA256) {
		return ErrClosureDigest
	}

	if r.Stand != nil {
		if err := r.Stand.Validate(); err != nil {
			return err
		}
	} else if _, err := r.Address(); err != nil {
		return err
	}

	if r.KeepStand != "" && r.Keep.Std() <= 0 {
		return fmt.Errorf("%w: keep_stand without keep", ErrStand)
	}

	if err := r.validateDefaults(); err != nil {
		return err
	}

	return r.Limits.Validate()
}

// validateDefaults is the settings every run needs: the registry, the
// machine defaults and the ladder.
func (r *PackRun) validateDefaults() error {
	if r.Registry.URL == "" || r.Registry.TokenSecret == "" {
		return ErrRegistry
	}

	if r.Machines.Image == "" || r.Machines.DiskType == "" || r.Machines.Zone == "" {
		return ErrMachineDefaults
	}

	if len(r.Lineup.Classes) == 0 || len(r.Lineup.Memories) == 0 {
		return ErrLineup
	}

	return nil
}

// validDigest tells a closure's digest: sha256 and 64 hex digits.
func validDigest(digest string) bool {
	return strings.HasPrefix(digest, "sha256:") && len(digest) == len("sha256:")+sha256.Size*2
}

// PackResult is what a run produced: the steps with their timing, the
// recorded rows, the saved files, and the failure or refusal when the run
// did not succeed.
type PackResult struct {
	Test    string       `json:"test"`
	Steps   []StepWindow `json:"steps,omitempty"`
	Rows    []Row        `json:"rows,omitempty"`
	Alerts  []AlertHit   `json:"alerts,omitempty"`
	Files   []FileRef    `json:"files,omitempty"`
	Failure *Failure     `json:"failure,omitempty"`
	Refusal *Refusal     `json:"refusal,omitempty"`
	// Machines is the stand as the run saw it: class, platform, identity,
	// calibration.
	Machines []MachineReport `json:"machines,omitempty"`
	Links    []LinkSpeed     `json:"links,omitempty"`
	// Hardware is the stand's fingerprint; Class the effective class of the
	// loaded roles.
	Hardware string `json:"hardware,omitempty"`
	// HardwareGroups is the fingerprint as people read it.
	HardwareGroups []HardwareGroup `json:"hardware_groups,omitempty"`
	Class          string          `json:"class,omitempty"`
	Noise          Noise           `json:"noise,omitzero"`
	// Dirty are the arbitrary commands the run ran on brought machines:
	// what makes the stand dirty.
	Dirty []Dirty `json:"dirty,omitempty"`
}

// AlertHit is a declared threshold sustained during a package run.
type AlertHit struct {
	Key   string    `json:"key"`
	Step  string    `json:"step,omitempty"`
	Level string    `json:"level"`
	Value float64   `json:"value"`
	At    time.Time `json:"at"`
}

// StepWindow is one window of a step: an action of run() carried it. A
// step runs any number of times; Name tells its windows apart.
type StepWindow struct {
	Key        string    `json:"key"`
	Name       string    `json:"name,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	// ExpectedMS is the planned duration; zero when none.
	ExpectedMS int64 `json:"expected_ms,omitempty"`
	TimedOut   bool  `json:"timed_out,omitempty"`
	// Ratio and Activities are the Victoria expressions whose value is the
	// step's share of work (0 to 1) and its count of finished activities
	// while it is open; empty when the step shows no progress. The server
	// reads them for a live step: the run's workflow does not report progress
	// itself, so a long step costs its run's history nothing.
	Ratio      string `json:"ratio,omitempty"`
	Activities string `json:"activities,omitempty"`
}

// Row is one recorded value of a measure.
type Row struct {
	Measure string            `json:"measure"`
	Value   float64           `json:"value"`
	Labels  map[string]string `json:"labels,omitempty"`
	Step    string            `json:"step,omitempty"`
	// Run names the run of a tool the value belongs to: the window's name,
	// or ctx.record(run = ...).
	Run string    `json:"run,omitempty"`
	At  time.Time `json:"at"`
}

// FileRef is a saved run file in the artifacts.
type FileRef struct {
	Key string `json:"key"`
	// Run is the name of the window the file was saved in: a step that
	// runs several times saves a file per run.
	Run    string `json:"run,omitempty"`
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// ArtifactRetention is how long a run's saved files and reports stay
// downloadable after the run: the legacy pipeline's log retention.
const ArtifactRetention = 30 * 24 * time.Hour

// Failure types (§15): what ended the run.
const (
	FailurePlatform  = "platform"
	FailurePackage   = "package"
	FailureTest      = "test"
	FailureTool      = "tool"
	FailureTimeout   = "timeout"
	FailureCancelled = "canceled"
)

// Failure is a typed failure of a run: the type, the key (a platform enum
// member or a declared failure), its parameters, the step and the place.
type Failure struct {
	Type   string            `json:"type"`
	Key    string            `json:"key"`
	Params map[string]string `json:"params,omitempty"`
	Step   string            `json:"step,omitempty"`
	// Attempt is the run's attempt: one for a fresh run.
	Attempt  int      `json:"attempt,omitempty"`
	Position Position `json:"position,omitzero"`
	// Cause is the container result a tool failure carries.
	Cause *Cause `json:"cause,omitempty"`
	// Refusal is the launch refusal when the failure is one.
	Refusal *Refusal `json:"refusal,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// Position is a place in Starlark.
type Position struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Col  int    `json:"col"`
}

// String renders the place as file:line:col.
func (p Position) String() string { return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Col) }

// IsZero reports whether no place is known.
func (p Position) IsZero() bool { return p.File == "" && p.Line == 0 && p.Col == 0 }

// Cause is the container result behind a tool failure.
type Cause struct {
	ExitCode   int    `json:"exit_code"`
	StderrTail string `json:"stderr_tail,omitempty"`
	Out        string `json:"out,omitempty"`
}

// Refusal is a launch refused before anything ran: a can_start refusal or
// a binding the platform cannot honor yet.
type Refusal struct {
	Key    string            `json:"key"`
	Field  string            `json:"field,omitempty"`
	Params map[string]string `json:"params,omitempty"`
	// Platform names the platform's own refusal (PlatformRefusals): then Key
	// is the same value and the SPA owns the text.
	Platform string `json:"platform,omitempty"`
}

// Closure is a pinned closure with its content: what the registry stores by
// digest and the interpreter fetches.
type Closure struct {
	Modules map[string]ClosureModule `json:"modules"`
}

// ClosureModule is one module of a closure: its exact version and files.
type ClosureModule struct {
	Version string                 `json:"version"`
	Files   map[string]ClosureFile `json:"files"`
}

// ClosureFile is a file by hash; content travels from the registry only.
type ClosureFile struct {
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	Content []byte `json:"content,omitempty"`
}

// Digest is the closure's identity: the sha256 of its document without
// content, in the form ClosureRef carries.
func (c *Closure) Digest() (string, error) {
	bare := &Closure{Modules: make(map[string]ClosureModule, len(c.Modules))}

	for addr, mod := range c.Modules {
		files := make(map[string]ClosureFile, len(mod.Files))

		for name, file := range mod.Files {
			files[name] = ClosureFile{SHA256: file.SHA256, Size: file.Size}
		}

		bare.Modules[addr] = ClosureModule{Version: mod.Version, Files: files}
	}

	raw, err := json.Marshal(bare)
	if err != nil {
		return "", fmt.Errorf("closure digest: %w", err)
	}

	sum := sha256.Sum256(raw)

	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// Verify checks every file's content against its hash and size.
func (c *Closure) Verify() error {
	for addr, mod := range c.Modules {
		for name, file := range mod.Files {
			sum := sha256.Sum256(file.Content)
			if hex.EncodeToString(sum[:]) != file.SHA256 {
				return fmt.Errorf("%s/%s: %w", addr, name, ErrHashMismatch)
			}

			if file.Size != int64(len(file.Content)) {
				return fmt.Errorf("%s/%s: size %d does not match %d bytes: %w",
					addr, name, file.Size, len(file.Content), ErrSizeMismatch)
			}
		}
	}

	return nil
}

// Addresses are the closure's module addresses in order.
func (c *Closure) Addresses() []string {
	out := make([]string, 0, len(c.Modules))

	for addr := range c.Modules {
		out = append(out, addr)
	}

	slices.Sort(out)

	return out
}

// MaxClosureBytes is the largest closure document a run receives. The
// registry is the server: a run fetches the document as one result of an
// activity, and the engine refuses a payload past two mebibytes. A fraction
// of that leaves the result's envelope its room.
const MaxClosureBytes = 1 << 20

// MaxPayloadBytes is the largest payload the engine carries between a
// workflow and an activity. Past it Temporal refuses the payload itself: the
// call cannot even report its failure and is retried without end. What may
// grow with a run's data is asked before it travels (activities.PayloadFits).
const MaxPayloadBytes = 2 << 20

// Size is the closure document as it travels to a run, its content counted.
func (c *Closure) Size() (int, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return 0, fmt.Errorf("closure size: %w", err)
	}

	return len(raw), nil
}
