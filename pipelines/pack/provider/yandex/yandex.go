// Package yandex is @provider/yandex: the typed resources of the Yandex
// Cloud provider (design §16) as Starlark builtins. The interpreter reads
// the payloads; the editor's completion and the publication checks read
// the descriptors. A resource's outputs (endpoint) are empty until the
// run provisioned it: the interpreter fills them in on the object.
package yandex

import (
	"errors"
	"fmt"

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

// Provider is the host's binding of the provider.
// ErrPlatform is a memory profile the ladder does not have.
var ErrPlatform = errors.New("yandex: no platform for the memory profile")

// Platform is the family a role of this memory profile is ordered as. The
// cloud has one general-purpose family for the whole ladder, standard-v3
// (the ladder's reference vCPU): a profile's memory is given per vCPU on
// it, and highcpu-v3 or highmem-v3 are no ids of the cloud — it refuses
// them with "Platform not found".
// doc: https://yandex.cloud/en/docs/compute/concepts/vm-platforms
func Platform(mem string) (string, error) {
	switch mem {
	case "standard", "highcpu", "highmem":
		return "standard-v3", nil
	}

	return "", fmt.Errorf("%w %q", ErrPlatform, mem)
}

func Provider() host.Provider {
	return host.Provider{Module: Module(), Impls: Impls(), Platform: Platform}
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
