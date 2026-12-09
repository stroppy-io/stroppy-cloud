package system

import schemapb "github.com/gopherex/schemapb/go/schemapb"

// All returns every tenant.* schema, built fresh.
func All() []*schemapb.Schema {
	return []*schemapb.Schema{
		TenantWebhook(),
	}
}
