package bind

import (
	"errors"
	"fmt"
	"slices"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// ErrPortConflict is one port of one machine claimed twice: containers share
// the host's network, so the second listener could not start.
var ErrPortConflict = errors.New("port conflict")

// checkPorts refuses a port two listeners claim on one machine: two of the
// stand's services, a service and one the brought machine keeps under
// another key, or a service and the platform's node exporter.
func checkPorts(bound *Bound) error {
	owners := map[string]map[int]string{}
	claim := func(machine string, port int, owner string) error {
		if owners[machine] == nil {
			owners[machine] = map[int]string{spec.NodeExporterPort: "the platform's node exporter"}
		}

		if prior, taken := owners[machine][port]; taken && prior != owner {
			return fmt.Errorf("%w: port %d on %s: %s and %s", ErrPortConflict, port, machine, prior, owner)
		}

		owners[machine][port] = owner

		return nil
	}

	for _, machine := range bound.All {
		if machine.Brought == nil {
			continue
		}

		for _, kept := range machine.Brought.Services {
			for _, port := range kept.Ports {
				if err := claim(machine.Name, port, "service "+kept.Key); err != nil {
					return err
				}
			}
		}
	}

	for _, svc := range bound.Stand.Services {
		ports := svc.Ports

		// The metrics port is the machine's too: the container shares its
		// network.
		if scrape, err := svc.ScrapePort(); err == nil && scrape != 0 {
			ports = append(slices.Clone(ports), scrape)
		}

		for _, machine := range resolve(svc.On, bound) {
			for _, port := range ports {
				if err := claim(machine.Name, port, "service "+svc.Key); err != nil {
					return err
				}
			}
		}
	}

	return nil
}
