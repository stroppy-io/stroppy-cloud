// Package yandex is @provider/yandex: the typed resources of the Yandex
// Cloud provider (design §16) as Starlark builtins. The interpreter reads
// the payloads; the editor's completion and the publication checks read
// the descriptors. A resource's outputs (endpoint) are empty until the
// run provisioned it: the interpreter fills them in on the object.
package yandex

import (
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
)

// Name is the provider's module name (`@provider/yandex`).
const Name = "yandex"

// The object types of the resources: named `<provider>.<resource>`, which
// is what makes them resources to the stand.
const (
	TBucket        = Name + ".bucket"
	TYDBServerless = Name + ".ydb_serverless"
	TYDBDedicated  = Name + ".ydb_dedicated"
)

// Bucket is a declared object storage bucket: the key it is known by in
// the stand and the name to create ("" = derived from the run).
type Bucket struct {
	Key  string
	Name string
}

// Module is the provider's ABI module.
func Module() *abi.Module {
	return &abi.Module{
		Name: abi.ProviderPrefix + Name,
		Doc: "The typed resources of the Yandex Cloud provider: declared in stand(i, env), " +
			"created by the platform, read through their outputs once the run is deployed.",
		Builtins: []*abi.Builtin{
			{
				Name: "bucket", Module: abi.ProviderPrefix + Name, Result: abi.Ref(TBucket),
				Params: []abi.Param{
					abi.NewParam("key", abi.Str(), "Resource key; in code the object it is bound to."),
					abi.OptParam("name", abi.Str(), "None",
						"Bucket name to create; a globally unique one derived from the run when None."),
				},
				Doc: "An object storage bucket of the run.",
			},
			managedBuiltin(false), managedBuiltin(true),
		},
		Objects: []*abi.ObjectType{
			{
				Name: TBucket, Module: abi.ProviderPrefix + Name, Doc: "A bucket of the run.",
				Attrs: []*abi.Attr{
					abi.Field("key", abi.Str(), "The resource key."),
					abi.Field("name", abi.Str(), "The bucket's name in the cloud."),
					abi.Field("endpoint", abi.Str(), "Where the bucket answers (https); empty until deployed."),
				},
			},
			managedObject(TYDBServerless), managedObject(TYDBDedicated),
		},
	}
}

// Impls are the bodies: a resource is its declaration, nothing is declared
// yet (that is the interpreter's, once the inputs are known).
func Impls() builtins.Impls {
	return builtins.Impls{
		abi.ProviderPrefix + Name + ".bucket":         bucket(),
		abi.ProviderPrefix + Name + ".ydb_serverless": managedDatabase(false),
		abi.ProviderPrefix + Name + ".ydb_dedicated":  managedDatabase(true),
	}
}

// Platform is the family a created machine is ordered as when the launch
// names none: the cloud's general-purpose family, whose memory is given per
// vCPU (from 1 to 16 GB a core; doc:
// https://yandex.cloud/en/docs/compute/concepts/vm-platforms). A launch may
// name another, highfreq-v3 for one.
const Platform = "standard-v3"

// compute is the cloud's compute-optimized family.
const compute = "highfreq-v3"

// vcpus are the vCPU counts of a family at a full core: the even ones to 16,
// then every fourth from 20 to most (doc:
// https://yandex.cloud/en/docs/compute/concepts/performance-levels).
func vcpus(most int) []int {
	const evenTo, evenStep, step = 16, 2, 4

	var out []int
	for count := evenStep; count <= evenTo; count += evenStep {
		out = append(out, count)
	}

	for count := evenTo + step; count <= most; count += step {
		out = append(out, count)
	}

	return out
}

// Provider is the host's binding of the provider. A machine is created with
// the software accelerated network, which highfreq-v3 has up to 52 vCPU of
// its 56: the cloud's API refuses the rest.
func Provider() host.Provider {
	const generalMost, computeMost = 96, 52

	return host.Provider{
		Module: Module(), Impls: Impls(), Platform: Platform,
		VCPUs: map[string][]int{Platform: vcpus(generalMost), compute: vcpus(computeMost)},
	}
}

// keyOf is the key argument of a resource builtin.
func keyOf(args map[string]starlark.Value) string {
	key, _ := starlark.AsString(args["key"])

	return key
}

// bucket is the bucket(...) builtin's body.
func bucket() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		name, _ := starlark.AsString(args["name"])

		declared := &Bucket{Key: keyOf(args), Name: name}

		return builtins.NewObject(TBucket, declared.Key, starlark.StringDict{
			"key": starlark.String(declared.Key), "name": starlark.String(declared.Name), "endpoint": starlark.String(""),
		}, nil, declared, builtins.Pos(thread)), nil
	}
}
