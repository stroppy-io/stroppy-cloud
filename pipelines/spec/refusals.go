package spec

// Platform refusal keys: the key of a refusal the platform itself raises
// when it binds a stand, whatever the package. A package's declared refusal
// has its own key; the server's contract lists these (PackPlatformRefusal)
// and the SPA owns their texts. The parameters are the declaration's.
const (
	// RefusalDiskBelowNeed: a disk the launch sized below what the
	// workload takes (need_gb, have_gb); its field is the launch's input.
	RefusalDiskBelowNeed = "disk_below_need"
)

// Reasons of a stand the launch's own options cannot bind — the stand it
// keeps, brings or reuses, the machines it asks for. The server answers
// them as the problem's reason (the contract's ErrorReason lists them);
// the SPA owns their texts. The parameters are named beside each.
const (
	BindContainersDisposable = "pack_needs_disposable_machines"   // key, machine
	BindTLSContainer         = "pack_tls_needs_created_container" // key, machine
	BindTooManyMachines      = "pack_too_many_machines"           // count, max
	BindStandNotBrought      = "pack_stand_not_brought"           // stand
	BindStandUnnamed         = "pack_stand_binding_unnamed"       // stand
	BindStandCount           = "pack_stand_binding_count"         // stand, named, count
	BindStandMachine         = "pack_stand_binding_machine"       // stand, machine
	BindStandLabels          = "pack_stand_binding_labels"        // stand, found, count
)

// BindingRefusalReasons lists every reason of a stand a launch cannot bind.
func BindingRefusalReasons() []string {
	return []string{
		BindContainersDisposable, BindTLSContainer, BindTooManyMachines, BindStandNotBrought,
		BindStandUnnamed, BindStandCount, BindStandMachine, BindStandLabels,
	}
}

// PlatformRefusals lists every platform refusal key.
func PlatformRefusals() []string {
	return []string{RefusalDiskBelowNeed}
}
