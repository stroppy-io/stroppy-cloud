package spec

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	schemapb "github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/pipelines/schemas"
)

// Building the product schemas compiles all their CEL rules; the tests share
// one set and compile each schema's engine once.
var (
	productSchemas = sync.OnceValue(schemas.ByID)
	enginesMu      sync.Mutex
	engines        = map[string]*schemapb.Engine{}
)

func engineOf(t *testing.T, id string) *schemapb.Engine {
	t.Helper()
	enginesMu.Lock()
	defer enginesMu.Unlock()
	if eng, ok := engines[id]; ok {
		return eng
	}
	s, ok := productSchemas()[id]
	if !ok {
		t.Fatalf("schema %s not registered", id)
	}
	eng, err := schemapb.Compile(s)
	if err != nil {
		t.Fatal(err)
	}
	engines[id] = eng
	return eng
}

// bake marshals v to JSON, decodes it into the generic form and bakes it
// through the named product schema — the round trip a server → pipeline
// hand-off makes. Any drift between the Go types and the schema shows up
// here as a validation error.
func bake(t *testing.T, id string, v any) {
	t.Helper()
	eng := engineOf(t, id)
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatal(err)
	}
	_, res, err := eng.Bake(generic)
	if err != nil {
		t.Fatalf("%s: bake: %v", id, err)
	}
	if res.Blocking() {
		for _, e := range res.GetErrors() {
			t.Errorf("%s: %s: %s %s", id, e.GetPath(), e.GetCode(), e.GetMessage())
		}
		t.Fatalf("%s: value does not fit the schema", id)
	}
}

func TestServicePipelinesFitSchema(t *testing.T) {
	bake(t, "spec.result.quotas@1", QuotasResult{ObservedAt: time.Now().UTC(), UnavailableReason: "permission_denied", Scope: "cloud:b1g", Quotas: []Quota{}})
	bake(t, "spec.provider_verify@1", ProviderVerify{Provider: ProviderAWS, Settings: json.RawMessage(`{"region":"eu-central-1"}`), CredentialsSecret: "aws-keys", DryRun: true})
	bake(t, "spec.result.provider_verify@1", ProviderVerifyResult{OK: true, AccountID: "123", Scope: "folder", Permissions: []Permission{{Name: "compute.instances.create", Granted: true}}})
	bake(t, "spec.quotas@1", Quotas{Provider: ProviderYandex, Settings: json.RawMessage(`{"cloud_id":"b1glku4lgd6gabcdefgh","folder_id":"b1gia87mbaomkfvsleds","network":{"kind":"create"}}`), CredentialsSecret: "yc-sa-key", Location: "ru-central1-d"})
	bake(t, "spec.result.quotas@1", QuotasResult{ObservedAt: time.Now().UTC(), Quotas: []Quota{{Name: "compute.instanceCores.count", Limit: 32, Used: 8, Unit: "cores"}}})
}
