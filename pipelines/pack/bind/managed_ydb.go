package bind

import (
	"errors"
	"fmt"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider/yandex"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

var errManagedYDB = errors.New("managed YDB needs one resource declaration and a named Yandex profile credential")

// ManagedYDB resolves the package's provider resource before allocation.
// Preview and runtime must see the same zonal demand and capacity.
func ManagedYDB(input *spec.PackRun, bound *Bound) (*spec.ManagedYDB, error) {
	var managed *spec.ManagedYDB

	for _, res := range bound.Stand.Resources {
		if res.Type != yandex.TYDBServerless && res.Type != yandex.TYDBDedicated {
			continue
		}

		if managed != nil || input.Provider.Kind != spec.ProviderYandex || input.Provider.CredentialsSecret == "" {
			return nil, fmt.Errorf("resource %q: %w", res.Key, errManagedYDB)
		}

		object, ok := builtins.AsObject(res.Value, res.Type)
		if !ok {
			return nil, fmt.Errorf("resource %q: %w", res.Key, errManagedYDB)
		}

		declared, err := builtins.PayloadAs[*yandex.Database](object)
		if err != nil {
			return nil, fmt.Errorf("resource %q: %w", res.Key, err)
		}

		resolved := declared.Spec
		if declared.ZoneCount > 0 {
			zones, err := spec.YandexPlacement(input.Provider.Settings, input.Machines.Zone, declared.ZoneCount)
			if err != nil {
				return nil, fmt.Errorf("place resource %q: %w", res.Key, err)
			}

			resolved.Zones = zones
		}

		managed = &resolved
	}

	return managed, nil
}
