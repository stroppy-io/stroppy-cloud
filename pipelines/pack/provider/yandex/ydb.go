package yandex

import (
	"errors"
	"fmt"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Database is the managed resource, without IAM material or an endpoint.
type Database struct {
	Key       string
	Spec      spec.ManagedYDB
	ZoneCount int
}

const (
	serverlessName   = "ydb_serverless"
	dedicatedName    = "ydb_dedicated"
	locationKey      = "location_id"
	defaultZones     = 2
	defaultNodes     = 3
	defaultGroups    = 2
	defaultStorageGB = 50
)

func managedBuiltin(dedicated bool) *abi.Builtin {
	builtin := &abi.Builtin{
		Name: serverlessName, Module: abi.ProviderPrefix + Name, Result: abi.Ref(TYDBServerless),
		Doc: "A serverless YDB database of the run.",
		Params: []abi.Param{
			abi.NewParam("key", abi.Str(), "Resource key."),
			abi.OptParam(locationKey, abi.Str(), `"ru-central1"`, "Regional location."),
		},
	}
	if !dedicated {
		builtin.Params = append(builtin.Params,
			abi.OptParam("throttling_rcu_limit", abi.Int(), "0",
				"Ceiling in request units per second; zero disables throttling."),
			abi.OptParam("provisioned_rcu_limit", abi.Int(), "0", "Reserved request units per second."),
			abi.OptParam("storage_size_limit_gb", abi.Int(), "50", "Storage ceiling in GB."),
		)

		return builtin
	}

	builtin.Name, builtin.Result = dedicatedName, abi.Ref(TYDBDedicated)
	builtin.Doc = "A fixed-size dedicated YDB database of the run."
	builtin.Params = append(builtin.Params,
		abi.OptParam("zones", abi.Int(), "2", "Physical zones, two or three."),
		abi.OptParam("resource_preset_id", abi.Str(), `"medium"`, "YC database VM configuration."),
		abi.OptParam("node_count", abi.Int(), "3", "Number of database nodes."),
		abi.OptParam("storage_groups", abi.Int(), "2", "Number of storage groups."),
		abi.OptParam("storage_type", abi.Str(), `"ssd"`, "YC database storage type."),
		abi.OptParam("assign_public_ips", abi.Bool(), "False", "Give database nodes public IP addresses."),
	)

	return builtin
}

func managedObject(typ string) *abi.ObjectType {
	return &abi.ObjectType{
		Name: typ, Module: abi.ProviderPrefix + Name, Doc: "A managed YDB database.",
		Attrs: []*abi.Attr{
			abi.Field("key", abi.Str(), "The resource key."),
			abi.Field("endpoint", abi.Str(), "The database's endpoint; empty until deployed."),
		},
	}
}

var errManagedYDB = errors.New("invalid managed YDB declaration")

func managedDatabase(dedicated bool) builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		text := func(key, fallback string) string {
			if builtins.IsNone(args[key]) {
				return fallback
			}

			value, _ := starlark.AsString(args[key])

			return value
		}
		number := func(key string, fallback int) int {
			if builtins.IsNone(args[key]) {
				return fallback
			}

			value, ok := builtins.Int(args[key])
			if !ok {
				return -1
			}

			return value
		}
		database := &Database{
			Key: keyOf(args), Spec: spec.ManagedYDB{Type: "serverless", LocationID: text(locationKey, "ru-central1")},
		}

		typ := TYDBServerless
		if dedicated {
			typ, database.Spec.Type = TYDBDedicated, "dedicated"
			database.ZoneCount = number("zones", defaultZones)
			database.Spec.ResourcePresetID = text("resource_preset_id", "medium")
			database.Spec.NodeCount = number("node_count", defaultNodes)
			database.Spec.StorageType = text("storage_type", "ssd")
			database.Spec.StorageGroups = number("storage_groups", defaultGroups)
			database.Spec.AssignPublicIPs = args["assign_public_ips"] == starlark.True
		} else {
			database.Spec.ThrottlingRCULimit = number("throttling_rcu_limit", 0)
			database.Spec.ProvisionedRCULimit = number("provisioned_rcu_limit", 0)
			database.Spec.StorageSizeLimitGB = number("storage_size_limit_gb", defaultStorageGB)
		}

		if err := database.validate(); err != nil {
			return nil, fmt.Errorf("YDB %q: %w", database.Key, err)
		}

		return builtins.NewObject(typ, database.Key, starlark.StringDict{
			"key": starlark.String(database.Key), "endpoint": starlark.String(""),
		}, nil, database, builtins.Pos(thread)), nil
	}
}

func (db Database) validate() error {
	if db.Spec.LocationID == "" {
		return fmt.Errorf("%w: location_id is required", errManagedYDB)
	}

	if db.Spec.Type == "dedicated" {
		if !db.validDedicated() {
			return fmt.Errorf("%w: dedicated placement, compute or storage is out of range", errManagedYDB)
		}

		return nil
	}

	if db.Spec.ThrottlingRCULimit < 0 || db.Spec.ThrottlingRCULimit > 1_000_000 ||
		db.Spec.ProvisionedRCULimit < 0 || db.Spec.ProvisionedRCULimit > 1_000_000 ||
		db.Spec.StorageSizeLimitGB < 1 || db.Spec.StorageSizeLimitGB > 10_000 {
		return fmt.Errorf("%w: serverless capacity is out of range", errManagedYDB)
	}

	return nil
}

func (db Database) validDedicated() bool {
	return db.ZoneCount >= 2 && db.ZoneCount <= 3 && db.Spec.NodeCount >= 1 && db.Spec.NodeCount <= 64 &&
		db.Spec.StorageGroups >= 1 && db.Spec.StorageGroups <= 1024 &&
		db.Spec.ResourcePresetID != "" && db.Spec.StorageType != ""
}
