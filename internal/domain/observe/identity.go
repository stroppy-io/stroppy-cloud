package observe

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Scope is where a run's telemetry is: its Graphene namespace and the id
// Graphene knows the run by (a suite cell is "<suite run>-<cell>").
type Scope struct {
	Namespace string `json:"namespace"`
	Run       string `json:"run"`
}

// ScopeOf is the run's telemetry scope.
func ScopeOf(r run.Run) Scope {
	return Scope{Namespace: r.GrapheneNamespace, Run: r.GrapheneID()}
}

// identities translates between the run's plan (roles, machines,
// containers) and the telemetry's agents and entities, with the pipeline's
// own naming (spec.AgentName, spec.ContainerEntity).
type identities struct {
	// agent → machine, machine → role, entity → container.
	machineOf   map[string]string
	roleOf      map[string]string
	containerOf map[string]string
	// container → machine.
	hostOf map[string]string
	// jobPrefix starts the Docker name of every job of the run
	// (spec.ContainerName): what follows it is the job's container label.
	jobPrefix string
}

func identitiesOf(r run.Run) identities {
	id := identities{machineOf: map[string]string{}, roleOf: map[string]string{}, containerOf: map[string]string{}, hostOf: map[string]string{}}
	if r.Snapshot.Pack != nil {
		id.jobPrefix = spec.ContainerName(r.GrapheneID(), "")
		id.observePack(&r.State, id.jobPrefix)

		return id
	}

	var rs spec.Run
	if json.Unmarshal(r.RunSpec, &rs) != nil || rs.RunID == "" {
		return id
	}

	id.jobPrefix = spec.ContainerName(rs.RunID, "")

	for _, m := range rs.Machines {
		id.machineOf[spec.AgentName(rs.RunID, m.Name)] = m.Name
		id.roleOf[m.Name] = m.Role
	}
	for _, c := range rs.Containers {
		id.containerOf[spec.ContainerEntity(rs.RunID, c.Name)] = c.Name
		id.hostOf[c.Name] = c.Machine
	}
	return id
}

func (id identities) observePack(state *run.State, prefix string) {
	for name, machine := range state.Machines {
		if machine.AgentID != "" {
			id.machineOf[machine.AgentID] = name
		}

		id.roleOf[name] = machine.Role
	}

	for name, container := range state.Containers {
		if container.ID == "" {
			continue
		}

		label := strings.TrimPrefix(name, prefix)
		id.containerOf[container.ID] = label
		id.hostOf[label] = container.Machine
	}
}

// agents are the agents that satisfy every selected dimension.
func (id identities) agents(roles, machines []string) []string {
	if len(roles) == 0 && len(machines) == 0 {
		return nil
	}

	var out []string
	for agent, m := range id.machineOf {
		if (len(roles) == 0 || slices.Contains(roles, id.roleOf[m])) && (len(machines) == 0 || slices.Contains(machines, m)) {
			out = append(out, agent)
		}
	}

	return selectedIdentities(out)
}

// entities are the observed entities of the containers named.
func (id identities) entities(containers []string) []string {
	if len(containers) == 0 {
		return nil
	}

	var out []string

	for entity, label := range id.containerOf {
		if slices.Contains(containers, label) {
			out = append(out, entity)
		}
	}

	return selectedIdentities(out)
}

// jobs are the Docker names of the asked containers that are not services:
// jobs of the run, matched by the job attribute of their lines.
func (id identities) jobs(containers []string) []string {
	if id.jobPrefix == "" {
		return nil
	}

	services := map[string]bool{}
	for _, label := range id.containerOf {
		services[label] = true
	}

	var out []string

	for _, c := range containers {
		if !services[c] {
			out = append(out, id.jobPrefix+c)
		}
	}

	sort.Strings(out)

	return out
}

// jobLabel is the container label of a job of this run, from its Docker name.
func (id identities) jobLabel(job string) (string, bool) {
	if id.jobPrefix == "" {
		return "", false
	}

	label, ok := strings.CutPrefix(job, id.jobPrefix)

	return label, ok && label != ""
}

func selectedIdentities(out []string) []string {
	if len(out) == 0 {
		// A filter with no matches must not select every log.
		return []string{"-"}
	}

	sort.Strings(out)

	return out
}

// enrich fills a line's machine, role and container from its agent and entity.
func (id identities) enrich(l *LogLine) {
	if c, ok := id.containerOf[l.Fields[spec.AttrEntity]]; ok && l.Container == "" {
		l.Container = c
		if l.Machine == "" {
			l.Machine = id.hostOf[c]
		}
	}

	if c, ok := id.jobLabel(l.Fields[spec.AttrJob]); ok && l.Container == "" {
		l.Container = c
	}

	if m, ok := id.machineOf[l.Fields[spec.AttrAgent]]; ok && l.Machine == "" {
		l.Machine = m
	}
	if l.Role == "" {
		l.Role = id.roleOf[l.Machine]
	}
}

// facets turns agent/entity facets into machine, role and container ones.
func (id identities) facets(raw []run.Facet) []run.Facet {
	out := []run.Facet{}

	var machines, roles map[string]int

	containers := map[string]int{}

	for _, f := range raw {
		switch f.Field {
		case spec.AttrAgent:
			machines, roles = map[string]int{}, map[string]int{}
			for _, v := range f.Values {
				if m, ok := id.machineOf[v.Value]; ok {
					machines[m] += v.Count
					roles[id.roleOf[m]] += v.Count
				}
			}
		case spec.AttrEntity:
			for _, v := range f.Values {
				if c, ok := id.containerOf[v.Value]; ok {
					containers[c] += v.Count
				}
			}
		case spec.AttrJob:
			for _, v := range f.Values {
				if c, ok := id.jobLabel(v.Value); ok {
					containers[c] += v.Count
				}
			}
		default:
			out = append(out, f)
		}
	}
	add := func(field string, counts map[string]int) {
		if len(counts) == 0 {
			return
		}
		f := run.Facet{Field: field, Values: []run.FacetValue{}}
		for v, n := range counts {
			if v != "" {
				f.Values = append(f.Values, run.FacetValue{Value: v, Count: n})
			}
		}
		sort.Slice(f.Values, func(i, j int) bool { return f.Values[i].Count > f.Values[j].Count })
		out = append(out, f)
	}
	add("machine", machines)
	add("role", roles)
	add("container", containers)
	sort.Slice(out, func(i, j int) bool { return out[i].Field < out[j].Field })
	return out
}
