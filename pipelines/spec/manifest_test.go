package spec

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/graphene-ci/pipeline/pkg/manifest"

	schemapb "github.com/gopherex/schemapb/go/schemapb"
)

// liveFixturePath keeps historical fixture identities while their files live
// beside the corresponding database cases or shared platform checks.
func liveFixturePath(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("../live/tests/platform/migration/paths.json")
	if err != nil {
		t.Fatal(err)
	}
	var paths map[string]string
	if err := json.Unmarshal(raw, &paths); err != nil {
		t.Fatal(err)
	}
	path, ok := paths[name]
	if !ok || !filepath.IsLocal(path) {
		t.Fatalf("invalid live fixture mapping: %s -> %s", name, path)
	}
	return filepath.Join("../live", path)
}

// The Graphene door validates the reflected manifest, not our product schema.
// JSON values emitted by the server must pass both, including omitted zeros.
func TestOmittedFieldsFitGrapheneManifest(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value any
	}{
		{"quotas-unavailable", QuotasResult{ObservedAt: time.Now().UTC(), UnavailableReason: "permission_denied", Scope: "cloud:b1g", Quotas: []Quota{}}},
		{"quotas-available", QuotasResult{ObservedAt: time.Now().UTC(), Quotas: []Quota{}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := manifest.SchemaOf(reflect.TypeOf(tc.value), schemapb.ID("test", schemapb.SchemaName(tc.name), schemapb.Ver(1, 0, 0)))
			if err != nil {
				t.Fatal(err)
			}
			engine, err := schemapb.Compile(s)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(tc.value)
			if err != nil {
				t.Fatal(err)
			}
			var value map[string]any
			if err := json.Unmarshal(raw, &value); err != nil {
				t.Fatal(err)
			}
			_, result, err := engine.Bake(value)
			if err != nil {
				t.Fatal(err)
			}
			if result.Blocking() {
				for _, issue := range result.GetErrors() {
					t.Errorf("%s: %s %s", issue.GetPath(), issue.GetCode(), issue.GetMessage())
				}
			}
		})
	}
}

func TestLiveFixturesFitProductSchemas(t *testing.T) {
	for _, tc := range []struct{ file, schema string }{
		{"verify-yandex.json", "spec.provider_verify@1"},
		{"verify-yandex.result.json", "spec.result.provider_verify@1"},
		{"verify-missing-secret.json", "spec.provider_verify@1"},
		{"quotas-yandex.json", "spec.quotas@1"},
		{"provider-yandex-zone-a.json", "spec.quotas@1"},
		{"quotas-yandex-unavailable.result.json", "spec.result.quotas@1"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			raw, err := os.ReadFile(liveFixturePath(t, tc.file))
			if err != nil {
				t.Fatal(err)
			}
			var value map[string]any
			if err := json.Unmarshal(raw, &value); err != nil {
				t.Fatal(err)
			}
			bake(t, tc.schema, value)
		})
	}
}
