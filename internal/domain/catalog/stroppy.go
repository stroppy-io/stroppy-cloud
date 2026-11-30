package catalog

import (
	"slices"
	"strings"

	schemapb "github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/pipelines/schemas/workload"
)

// StroppyRelease is the one Stroppy release the platform runs; a workload of
// an earlier one is moved to it by migration.
const (
	StroppyRelease = "6.5.0"
	stroppyImage   = "ghcr.io/stroppy-io/stroppy:v6.5.0.76"
)

// The schemas own parameter descriptions and defaults. Catalog only adds build
// identities and protocol availability, never a second handwritten parameter list.
func stroppy() StroppyCatalog {
	all := []Protocol{ProtoPg, ProtoMySQL, ProtoPicodata, ProtoYDBGrpc, ProtoYDBGrpcs, ProtoCockroach, ProtoNoop}
	procs := []Protocol{ProtoPg, ProtoMySQL, ProtoCockroach, ProtoNoop}
	// doc: stroppy workloads/tpcds refuses CockroachDB at define time: it has
	// no ROLLUP, CUBE or GROUPING SETS (cockroach#46280), which 11 of the 103
	// statements use. TPC-H runs there on the PostgreSQL dialect (checked on
	// 6.3.3, all 22 queries).
	noCockroach := []Protocol{ProtoPg, ProtoMySQL, ProtoPicodata, ProtoYDBGrpc, ProtoYDBGrpcs, ProtoNoop}
	scripts := []StroppyScript{
		{ID: "tpcc/tx", Title: "TPC-C, raw transactions", Protocols: all, RatingMetric: "tpmc"},
		{ID: "tpcc/procs", Title: "TPC-C, stored procedures", Protocols: procs, RatingMetric: "tpmc"},
		{ID: "tpcb/tx", Title: "TPC-B, raw transactions", Protocols: all, RatingMetric: "tps"},
		{ID: "tpcb/procs", Title: "TPC-B, stored procedures", Protocols: procs, RatingMetric: "tps"},
		{ID: "tpch/tx", Title: "TPC-H", Protocols: all, RatingMetric: "qphh", Description: "QphH@SF comes from the full mode on PostgreSQL, MySQL, MariaDB and CockroachDB. The Greenplum family cannot run the refresh functions yet (stroppy-io/stroppy#301); YDB and Picodata have no generated query streams."},
		{ID: "tpcds", Title: "TPC-DS", Protocols: noCockroach, RatingMetric: "qphds", Description: "Picodata: load only. YDB: baked queries only. MySQL: baked queries only (generated streams lack queries 51 and 97)."},
		{ID: "simple", Title: "Simple key-value", Protocols: all, RatingMetric: "qps"},
		{ID: "execute_sql", Title: "Execute SQL", Protocols: all},
		{ID: "baseline", Title: "Baseline workload", Protocols: all, Description: "A baseline workload segment; the machine self-check remains separately configurable."},
		// doc: stroppy workloads/banking — pg, mysql, pico and ydb dialects;
		// inject hooks PostgreSQL through the Macavity extension.
		{ID: "banking", Title: "Banking invariants", Protocols: noCockroach, RatingMetric: "tps", Description: "Transfers between accounts; verify checks that money and account tokens still add up. Picodata checks the total only."},
		{ID: "banking/inject", Title: "Banking invariants, fault injection", Protocols: []Protocol{ProtoPg, ProtoNoop}, Description: "Banking with Macavity faults armed inside the transfers; needs the Macavity extension in the PostgreSQL server."},
	}
	schema := workload.Segment()
	var variants map[string]*schemapb.Schema
	var runFields []*schemapb.Schema_Field
	for _, f := range schema.GetFields() {
		if f.GetName() == "workload" {
			variants = f.GetOneOf().GetVariants()
		}
		if f.GetName() == "run" {
			runFields = f.GetObject().GetSchema().GetFields()
		}
	}
	for i := range scripts {
		sc := &scripts[i]
		sc.Steps = scriptSteps(sc.ID)
		for _, f := range variants[sc.ID].GetFields() {
			if f.GetName() != "script" {
				sc.Params = append(sc.Params, schemaParam(f, "workload"))
			}
		}
		for _, f := range runFields {
			sc.Params = append(sc.Params, schemaParam(f, "run"))
		}
	}
	return StroppyCatalog{Source: "static", Versions: []StroppyVersion{
		{Version: StroppyRelease, Image: stroppyImage, Default: true, Baseline: true, Protocols: all, Scripts: scripts},
	}}
}

func schemaParam(f *schemapb.Schema_Field, scope string) StroppyParam {
	parts := strings.Split(f.GetName(), "_")
	for i := 1; i < len(parts); i++ {
		parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
	}
	p := StroppyParam{Name: strings.ReplaceAll(f.GetName(), "_", "-"), Config: strings.Join(parts, ""), Scope: scope, Description: f.GetDescription(), Env: strings.ToUpper(f.GetName())}
	switch {
	case f.GetInt64() != nil:
		p.Type = "int64"
		if v := f.GetInt64().Default; v != nil {
			p.Default = *v
		}
	case f.GetDouble() != nil:
		p.Type = "float64"
		if v := f.GetDouble().Default; v != nil {
			p.Default = *v
		}
	case f.GetBool() != nil:
		p.Type = "bool"
		if v := f.GetBool().Default; v != nil {
			p.Default = *v
		}
	case f.GetDuration() != nil:
		p.Type = "duration"
		if v := f.GetDuration().GetDefault(); v != nil {
			p.Default = v.AsDuration().String()
		}
	case f.GetChoice() != nil:
		p.Type = "string"
		if v := f.GetChoice().GetDefault(); v != nil {
			p.Default = v.GetStringValue()
		}
	default:
		p.Type = "string"
		if v := f.GetString_().Default; v != nil {
			p.Default = *v
		}
	}
	if f.GetNullable() {
		p.DefaultDescription = f.GetDescription()
	}
	return p
}

// scriptSteps lists the steps of every mode of a script in run order, each
// with the modes it runs in; a step of every mode lists none.
func scriptSteps(script string) []StroppyStep {
	modes := workload.Modes(script)
	var out []StroppyStep
	at := map[string]int{}
	for _, mode := range modes {
		prev := -1
		for _, name := range workload.Steps(script, mode) {
			i, ok := at[name]
			if !ok {
				phase := "bootstrap"
				if workload.Measured(script, mode, name) {
					phase = "workload"
				}
				i = prev + 1
				out = slices.Insert(out, i, StroppyStep{ID: name, Phase: phase})
				for k, v := range at {
					if v >= i {
						at[k] = v + 1
					}
				}
				at[name] = i
			}
			if mode != "" {
				out[i].Modes = append(out[i].Modes, mode)
			}
			prev = i
		}
	}
	for i := range out {
		if len(out[i].Modes) == len(modes) {
			out[i].Modes = nil
		}
	}
	return out
}
