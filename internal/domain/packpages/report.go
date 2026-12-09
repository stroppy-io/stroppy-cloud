package packpages

import (
	"context"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// Languages are the languages a release carries its words in, as the
// contract's render locale lists them.
func Languages() []string {
	return []string{"en", "ru"}
}

// Report is what a publication shows of a package run: the test it pinned
// and what its launch was given — the inputs without their secrets — the
// stand it was given, its steps, and the words of every language. A
// publication that shows data carries the report page too.
type Report struct {
	Test          string            `json:"test"`
	ClosureSHA256 string            `json:"closure_sha256,omitempty"`
	Inputs        map[string]string `json:"inputs"`
	Timeline      TimelinePage      `json:"timeline"`
	// Measures are the test's measures by key, as its headline numbers read
	// them: the unit and the better direction of each.
	Measures map[string]Measure           `json:"measures"`
	Machines []Machine                    `json:"machines"`
	Page     *RenderedPage                `json:"page,omitempty"`
	Texts    map[string]map[string]string `json:"texts,omitempty"`
}

// Measure is one measure of a test as a headline number reads it.
type Measure struct {
	Unit   string `json:"unit,omitempty"`
	Better string `json:"better,omitempty"`
}

// Machine is one machine of a run's stand as a publication shows it.
type Machine struct {
	Name         string `json:"name"`
	Role         string `json:"role"`
	CPU          int    `json:"cpu"`
	MemoryGB     int    `json:"memory_gb"`
	InstanceType string `json:"instance_type,omitempty"`
}

// Report reads a run's publication. Without `withData` it names the run
// and its course and reads no measure.
func (s *Service) Report(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID, withData bool) (
	Report, error,
) {
	ctx, cancel := context.WithTimeout(ctx, setReadTimeout)
	defer cancel()

	snap, err := s.load(ctx, actor, tenantID, runID)
	if err != nil {
		return Report{}, err
	}

	inputs, err := packrun.VisibleInputs(snap.test, snap.input.Inputs)
	if err != nil {
		return Report{}, err
	}

	measures := make(map[string]Measure, len(snap.test.Measures))
	for key, measure := range measuresOf(snap.test) {
		measures[key] = Measure{Unit: measure.Unit, Better: measure.Better}
	}

	plan := snap.run.Snapshot.Pack.Machines
	machines := make([]Machine, 0, len(plan))

	for i := range plan {
		machines = append(machines, Machine{
			Name: plan[i].Name, Role: plan[i].Role, CPU: plan[i].CPU, MemoryGB: plan[i].MemoryGB,
			InstanceType: plan[i].InstanceType,
		})
	}

	out := Report{
		Test: snap.input.Test, ClosureSHA256: snap.input.Closure.SHA256, Inputs: packrun.InputTexts(inputs),
		Timeline: timelineOf(&snap.output, snap.test, snap.run.State.Phases), Measures: measures, Machines: machines,
	}
	if pin := snap.run.Snapshot.Pack; pin != nil && pin.Test != "" {
		out.Test = pin.Test
	}

	out.Texts = make(map[string]map[string]string, len(Languages()))

	for _, lang := range Languages() {
		texts, err := s.texts(ctx, &snap.release, lang)
		if err != nil {
			return Report{}, err
		}

		out.Texts[lang] = wordsOf(texts, snap.test.Key)
	}

	if !withData {
		return out, nil
	}

	state, err := s.renderer(ctx, &snap, abi.SurfaceReport, RenderRequest{Locale: Languages()[0]},
		map[string]map[string]string{})
	if err != nil {
		return Report{}, err
	}

	if err := state.visit(ctx, state.page.Widget, abi.SurfaceReport, 0); err != nil {
		return Report{}, err
	}

	// The words travel by language; the page carries none of its own.
	state.page.Texts = map[string]string{}
	out.Page = &state.page

	return out, nil
}

// SystemTexts are the words of a release of the shared area in every
// language, read without a tenant: the public rating shows them. They are
// the words every test shares: a test's own inputs are named per run.
func (s *Service) SystemTexts(ctx context.Context, name, version string) (map[string]map[string]string, error) {
	release, err := s.registry.ReleaseOf(ctx, nil, packages.SharedOwner, name, version)
	if err != nil {
		return nil, err
	}

	out := make(map[string]map[string]string, len(Languages()))
	for _, lang := range Languages() {
		texts, err := s.texts(ctx, &release, lang)
		if err != nil {
			return nil, err
		}

		out[lang] = sharedWords(texts)
	}

	return out, nil
}
