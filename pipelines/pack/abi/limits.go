package abi

import "slices"

// MaxUlimit is the largest finite rlimit a package sets.
const MaxUlimit = 1048576

// MaxShmMB is the largest /dev/shm of a container. It is a bound and reserves
// nothing: a database's parallel workers share gigabytes there.
const MaxShmMB = 262144

const (
	SeccompUnconfined = "seccomp=unconfined"
	NoNewPrivileges   = "no-new-privileges"
	UlimitMemlock     = "memlock"
)

func UlimitAllowed(name string) bool {
	return name == "nofile" || name == "nproc" || name == UlimitMemlock
}

func ValidUlimit(name string, value int64) bool {
	return UlimitAllowed(name) && ((value >= 0 && value <= MaxUlimit) || (name == UlimitMemlock && value == -1))
}

func SecurityOptionAllowed(opt string) bool {
	return opt == NoNewPrivileges || opt == SeccompUnconfined
}

func RequiresDedicatedMachine(ulimits map[string]int64, options []string) bool {
	_, memory := ulimits[UlimitMemlock]

	return memory || slices.Contains(options, SeccompUnconfined)
}
