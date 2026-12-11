// Package schemas is the server's schemapb registry: every product schema
// from the pipelines module, compiled once, plus Bake for the "validate on
// every door" rule. Validation failures are domain errors carrying the
// schemapb result, so the API renders them as Problem.validation.
package schemas

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	schemapb "github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/schemas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Registry holds compiled engines by public id (`ns.name@major`).
type Registry struct {
	byID    map[string]*schemapb.Schema
	mu      sync.Mutex
	engines map[string]*schemapb.Engine
}

// New returns the registry of every product schema. Building the schemas
// compiles all their CEL rules, so it happens once per process: the
// registry is read-only apart from its own locked engine cache.
func New() *Registry { return shared() }

var shared = sync.OnceValue(func() *Registry {
	return &Registry{byID: schemas.ByID(), engines: map[string]*schemapb.Engine{}}
})

// Info is one registered schema in the listing.
type Info struct {
	ID          string
	Namespace   string
	Name        string
	Version     string
	Description string
}

// List is the schema listing by id, optionally of one namespace.
func (r *Registry) List(namespace string) []Info {
	ids := make([]string, 0, len(r.byID))
	for id := range r.byID {
		if namespace == "" || strings.HasPrefix(id, namespace+".") {
			ids = append(ids, id)
		}
	}

	sort.Strings(ids)

	out := make([]Info, 0, len(ids))
	for _, id := range ids {
		out = append(out, r.info(id))
	}

	return out
}

// info describes a registered schema.
func (r *Registry) info(id string) Info {
	s := r.byID[id]

	return Info{
		ID: id, Namespace: s.GetId().GetNamespace(), Name: s.GetId().GetName(), Version: s.GetId().GetVersion(),
		Description: s.GetDescription(),
	}
}

// Schema returns a schema by id. An unversioned id (`db.postgres.params`)
// resolves to the highest registered version.
func (r *Registry) Schema(id string) (*schemapb.Schema, bool) {
	if s, ok := r.byID[id]; ok {
		return s, true
	}
	if strings.Contains(id, "@") {
		return nil, false
	}
	best, bestVer := "", ""
	for k := range r.byID {
		if !strings.HasPrefix(k, id+"@") {
			continue
		}
		ver := strings.TrimPrefix(k, id+"@")
		if best == "" || versionLess(bestVer, ver) {
			best, bestVer = k, ver
		}
	}
	if best == "" {
		return nil, false
	}
	return r.byID[best], true
}

// versionLess compares dotted numeric versions ("10.11" > "9").
func versionLess(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var x, y int
		if i < len(as) {
			if n, err := strconv.Atoi(as[i]); err == nil {
				x = n
			}
		}
		if i < len(bs) {
			if n, err := strconv.Atoi(bs[i]); err == nil {
				y = n
			}
		}
		if x != y {
			return x < y
		}
	}
	return false
}

func (r *Registry) engine(id string) (*schemapb.Engine, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.engines[id]; ok {
		return e, nil
	}
	s, ok := r.byID[id]
	if !ok {
		return nil, errs.Newf(errs.CodeNotFound, "schema %s not found", id).Because("schema_not_found", "schema", id)
	}
	e, err := schemapb.Compile(s)
	if err != nil {
		return nil, fmt.Errorf("schema %s: compile: %w", id, err)
	}
	r.engines[id] = e
	return e, nil
}

// Bake validates value against the schema and returns the resolved value
// (defaults and computed fields applied). Blocking errors come back as a
// CodeValidation domain error with the schemapb result attached.
func (r *Registry) Bake(_ context.Context, id string, value json.RawMessage) (json.RawMessage, error) {
	e, err := r.engine(id)
	if err != nil {
		return nil, err
	}
	generic := map[string]any{}
	if len(value) > 0 {
		generic, err = spec.DecodeObject(value)
		if err != nil || generic == nil {
			return nil, errs.Invalid("value is not a JSON object").Because("value_is_not_a_json_object")
		}
	}
	_, res, err := e.Bake(generic)
	if err != nil {
		return nil, errs.Wrap(errs.CodeInvalid, "value cannot be baked", err)
	}
	if res.Blocking() {
		return nil, &errs.Error{Code: errs.CodeValidation, Detail: "value does not fit " + id, Validation: res}
	}
	out, err := json.Marshal(canonical(generic))
	if err != nil {
		return nil, err
	}
	return out, nil
}

// canonical renders resolved native values in their wire form: durations
// as "5m", timestamps as RFC 3339 — what the schema accepts back.
func canonical(v any) any {
	switch x := v.(type) {
	case time.Duration:
		return x.String()
	case time.Time:
		return x.UTC().Format(time.RFC3339Nano)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = canonical(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = canonical(val)
		}
		return out
	}
	return v
}

// Validate is Bake without the value: the result only.
func (r *Registry) Validate(_ context.Context, id string, value json.RawMessage) (*schemapb.ValidationResult, error) {
	e, err := r.engine(id)
	if err != nil {
		return nil, err
	}
	generic := map[string]any{}
	if len(value) > 0 {
		generic, err = spec.DecodeObject(value)
		if err != nil || generic == nil {
			return nil, errs.Invalid("value is not a JSON object").Because("value_is_not_a_json_object")
		}
	}
	return e.Validate(generic), nil
}

func maskFields(fields []*schemapb.Schema_Field, v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	for _, f := range fields {
		x, present := m[f.GetName()]
		if !present {
			continue
		}
		m[f.GetName()] = maskField(f, x)
	}
	return m
}

func maskField(f *schemapb.Schema_Field, x any) any {
	if f.GetSecret() {
		return "***"
	}
	switch {
	case f.GetObject() != nil:
		return maskFields(f.GetObject().GetSchema().GetFields(), x)
	case f.GetList() != nil:
		items, ok := x.([]any)
		if !ok || len(f.GetList().GetItems()) == 0 {
			return x
		}
		item := f.GetList().GetItems()[0]
		for i := range items {
			items[i] = maskField(item, items[i])
		}
		return items
	case f.GetMap() != nil:
		m, ok := x.(map[string]any)
		if !ok {
			return x
		}
		for k := range m {
			m[k] = maskField(f.GetMap().GetValueField(), m[k])
		}
		return m
	}
	return x
}
