package bind

// BindingError is a stand the launch's own options cannot bind: the reason
// the launch is answered with and what it names, around the error itself,
// so that the sentinel stays in its chain.
type BindingError struct {
	Reason string
	Params map[string]string
	Err    error
}

func (e *BindingError) Error() string { return e.Err.Error() }

func (e *BindingError) Unwrap() error { return e.Err }

// The parameters the binding reasons name.
const (
	paramKey     = "key"
	paramMachine = "machine"
	paramStand   = "stand"
	paramCount   = "count"
	paramMax     = "max"
	paramNamed   = "named"
	paramFound   = "found"
	paramRole    = "role"
	paramDisk    = "disk"
	paramFamily  = "platform"
	paramVCPU    = "vcpu"
	paramAllowed = "allowed"
)

// refused wraps a binding error with its reason and parameters.
func refused(reason string, params map[string]string, err error) error {
	return &BindingError{Reason: reason, Params: params, Err: err}
}
