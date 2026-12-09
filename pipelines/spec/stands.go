package spec

import (
	"errors"
	"fmt"
)

// ErrStand is a run's stand input it cannot run with.
var ErrStand = errors.New("stand: a run needs a test or a stand operation")

// BroughtStand is a stand as a run brings it: what Graphene holds under the
// stand's owner, read by the server — the machines with their labels, their
// address and identity, and the service containers the stand keeps.
type BroughtStand struct {
	ID       string           `json:"id"`
	Machines []BroughtMachine `json:"machines"`
}

// BroughtMachine is a machine of a stand: the agent's record as Graphene
// knows it.
type BroughtMachine struct {
	// Name is the agent's name in Graphene.
	Name     string            `json:"name"`
	Labels   map[string]string `json:"labels,omitempty"`
	IP       string            `json:"ip"`
	Facts    *MachineFacts     `json:"facts,omitempty"`
	Services []BroughtService  `json:"services,omitempty"`
	// DataDir is the directory the owner gave the platform at enrollment:
	// where mounts of the stand's services live. Empty: none was given, and
	// a mount on the machine is refused.
	DataDir string `json:"data_dir,omitempty"`
}

// DataDirLabel is the agent record's label that carries a brought
// machine's data directory from its enrollment to the runs that bind it.
const DataDirLabel = "data-dir"

// BroughtService is a service container the stand keeps on a machine: what
// a later run compares its declaration with (design §9, `reuse`).
type BroughtService struct {
	Name  string `json:"name"`
	Key   string `json:"key"`
	Image string `json:"image"`
	Ports []int  `json:"ports,omitempty"`
	// Mounts are the mount sources the service declared, as written: disk[/path].
	Mounts []string `json:"mounts,omitempty"`
}

// Machine finds a machine by name.
func (s BroughtStand) Machine(name string) (BroughtMachine, bool) {
	for _, machine := range s.Machines {
		if machine.Name == name {
			return machine, true
		}
	}

	return BroughtMachine{}, false
}

// SSHMachine is a machine a stand takes over ssh: the agent is installed
// on it (design §9: a hand-made stand; a leased bare-metal box too).
type SSHMachine struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	User    string `json:"user"`
	// KeySecret names the Graphene secret holding the private key.
	KeySecret string `json:"key_secret"`
	// HostKey is the machine's public host key; TrustFirstHostKey takes
	// whatever the first connection sees instead (what a person at a
	// terminal does with ssh).
	HostKey           string `json:"host_key,omitempty"`
	TrustFirstHostKey bool   `json:"trust_first_host_key,omitempty"`
	// DataDir is a directory the owner gives the platform for the data of
	// the services it deploys here (mounts); empty gives none.
	DataDir string `json:"data_dir,omitempty"`
}

// StandOp is what a run does to a stand instead of running a test: enroll
// machines over ssh into it, or deploy a test's stand on it — in both
// cases the run's records end in the named stand (design §9, «Развернуть
// стенд»).
type StandOp struct {
	ID       string       `json:"id"`
	Deploy   bool         `json:"deploy,omitempty"`
	Machines []SSHMachine `json:"machines,omitempty"`
}

// Validate refuses a stand operation the interpreter cannot perform.
func (op StandOp) Validate() error {
	if op.ID == "" {
		return fmt.Errorf("%w: no stand", ErrStand)
	}

	if !op.Deploy && len(op.Machines) == 0 {
		return fmt.Errorf("%w: nothing to do", ErrStand)
	}

	for _, machine := range op.Machines {
		if machine.Name == "" || machine.Address == "" || machine.User == "" || machine.KeySecret == "" {
			return fmt.Errorf("%w: machine %q: name, address, user and key_secret are required", ErrStand, machine.Name)
		}

		// Either the key is given, or the first one seen is trusted.
		if machine.TrustFirstHostKey == (machine.HostKey != "") {
			return fmt.Errorf("%w: machine %q: host_key or trust_first_host_key, exactly one", ErrStand, machine.Name)
		}

		if machine.DataDir != "" {
			if err := ValidMountPoint(machine.DataDir); err != nil {
				return fmt.Errorf("%w: machine %q: data_dir %q: %w", ErrStand, machine.Name, machine.DataDir, err)
			}
		}
	}

	return nil
}

// Dirty is an arbitrary command a run ran on a brought machine (design
// §9): what makes a stand dirty — the package, the step, the command.
type Dirty struct {
	Machine string `json:"machine"`
	Step    string `json:"step,omitempty"`
	Command string `json:"command"`
}
