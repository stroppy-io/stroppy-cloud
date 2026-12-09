package spec

import (
	"encoding/json"
	"testing"
)

func TestPipelineJSONDoesNotDiscardUnknownFields(t *testing.T) {
	for _, raw := range []string{`{"unknown":true}`, `{"network":{"allow_public_ips":false,"ignored":true}}`} {
		var r Run
		if json.Unmarshal([]byte(raw), &r) == nil {
			t.Fatal("unknown input accepted:", raw)
		}
	}
	var r Run
	if err := json.Unmarshal([]byte(`{"network":{}}`), &r); err != nil {
		t.Fatal(err)
	}
	if !r.Network.AllowPublicIPs {
		t.Fatal("schema default true was not applied")
	}
}
