// Package provider lists the providers the core ships: their ABI modules
// (the editor's completion, the publication checks) and their bindings
// (every evaluator resolves `load("@provider/<name>", ...)`). A new
// provider is a package beside yandex and a line here.
package provider

import (
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider/yandex"
)

// Builtin are the providers as hosts take them.
func Builtin() map[string]host.Provider {
	return map[string]host.Provider{yandex.Name: yandex.Provider()}
}

// Modules are the providers' ABI modules by provider name, as a registry
// of the whole ABI takes them.
func Modules() map[string]*abi.Module {
	out := map[string]*abi.Module{}

	for name, prov := range Builtin() {
		out[name] = prov.Module
	}

	return out
}
