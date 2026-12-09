// Package ids names every schema namespace of the product and builds
// identities the same way everywhere.
package ids

import (
	"strings"

	schemapb "github.com/gopherex/schemapb/go/schemapb"
)

// Namespaces. The public schema id is "<namespace>.<name>@<major>".
const (
	NSProvider schemapb.Namespace = "provider" // provider.<kind>.settings|credentials
	NSSpec     schemapb.Namespace = "spec"     // spec.* — what the pipelines receive/return
	NSTenant   schemapb.Namespace = "tenant"   // tenant.* — tenant-level forms
)

// ID builds a schema identity from a major version.
func ID(ns schemapb.Namespace, name schemapb.SchemaName, major uint64) *schemapb.SchemaIdentity {
	return schemapb.ID(ns, name, schemapb.Ver(major, 0, 0))
}

// Provider is provider.<kind>.<part>.
func Provider(kind, part string, major uint64) *schemapb.SchemaIdentity {
	return ID(NSProvider, schemapb.SchemaName(kind+"."+part), major)
}

// Spec is spec.<name>.
func Spec(name string, major uint64) *schemapb.SchemaIdentity {
	return ID(NSSpec, schemapb.SchemaName(name), major)
}

// Tenant is tenant.<name>.
func Tenant(name string, major uint64) *schemapb.SchemaIdentity {
	return ID(NSTenant, schemapb.SchemaName(name), major)
}

// Public renders the public id "<ns>.<name>@<major>" (or "@<major>.<minor>"
// when the minor is non-zero) — the form used in the API (x-schema,
// /catalog/schemas/{id}) and for golden file names.
func Public(id *schemapb.SchemaIdentity) string {
	v := strings.TrimPrefix(id.GetVersion(), "v")
	parts := strings.SplitN(v, ".", 3)
	out := parts[0]
	if len(parts) > 1 && parts[1] != "0" {
		out += "." + parts[1]
	}
	return id.GetNamespace() + "." + id.GetName() + "@" + out
}
