package api

import (
	"encoding/json"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/library"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

func segmentsTo(in []json.RawMessage) []oas.SchemaValue {
	out := make([]oas.SchemaValue, 0, len(in))
	for _, s := range in {
		out = append(out, schemaValueOf(s))
	}
	return out
}

func workloadSpecToWire(spec library.WorkloadSpec) oas.WorkloadSpec {
	out := oas.WorkloadSpec{StroppyVersion: spec.StroppyVersion, Protocol: oas.Protocol(spec.Protocol), Segments: segmentsTo(spec.Segments), Schema: oas.NewOptSchemaRef(oas.SchemaRef{ID: "workload.stroppy", Version: "1"})}
	if len(spec.Options) > 0 {
		out.Options = oas.NewOptSchemaValue(schemaValueOf(spec.Options))
	}
	return out
}
