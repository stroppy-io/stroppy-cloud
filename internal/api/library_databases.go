package api

import (
	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/library"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

func specToWire(spec library.DatabaseSpec) oas.DatabaseSpec {
	out := oas.DatabaseSpec{Kind: oas.DatabaseKind(spec.Kind), Version: spec.Version, Params: schemaValueOf(spec.Params)}
	if len(spec.Runtime) > 0 {
		out.Runtime = oas.NewOptSchemaValue(schemaValueOf(spec.Runtime))
	}
	if spec.Image != "" {
		out.Image = oas.NewOptString(spec.Image)
	}
	if len(spec.Configs) > 0 {
		c := oas.DatabaseSpecConfigs{}
		for role, byID := range configsOf(spec.Configs) {
			c[role] = byID
		}
		out.Configs = oas.NewOptDatabaseSpecConfigs(c)
	}
	if kind, ok := schemaRefOf(spec.Kind); ok {
		out.Schema = oas.NewOptSchemaRef(kind)
	}
	return out
}

func schemaRefOf(kind catalog.DatabaseKind) (oas.SchemaRef, bool) {
	return oas.SchemaRef{ID: "db." + string(kind) + ".params", Version: "1"}, true
}
