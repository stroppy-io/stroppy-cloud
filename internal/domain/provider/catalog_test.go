package provider

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/schemas"
)

// Every cloud of the catalog is a valid kind with forms the registry knows
// and somewhere to place machines, the recommended zone first.
func TestCatalog(t *testing.T) {
	t.Parallel()

	registry := schemas.New()
	for _, entry := range Catalog() {
		t.Run(string(entry.Kind), func(t *testing.T) {
			t.Parallel()

			require.True(t, entry.Kind.Valid())
			require.NotEmpty(t, entry.Title)
			require.NotEmpty(t, entry.Locations)
			for _, id := range []string{entry.SettingsSchema, entry.CredentialsSchema} {
				_, ok := registry.Schema(id)
				require.True(t, ok, "schema %s", id)
			}
		})
	}

	require.Contains(t, Catalog()[0].Locations[0].Title, "(recommended)")
}
