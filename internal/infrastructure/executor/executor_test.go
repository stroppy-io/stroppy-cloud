package executor

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/exec"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// A worker's answer to a launch preview is a plan or a refusal, and each
// refusal reaches the launch as its own reason with what is known of it.
func TestPreviewRefusalIsTheProblem(t *testing.T) {
	t.Parallel()

	validation := &schemapb.ValidationResult{Errors: []*schemapb.ValidationError{{Path: "runs[0].name"}}}
	raw, err := protojson.Marshal(validation)
	require.NoError(t, err)

	cases := []struct {
		name       string
		answer     *exec.Response
		code       errs.Code
		reason     string
		detail     string
		params     map[string]string
		validation bool
		broken     bool
	}{
		{name: "a plan", answer: &exec.Response{Plan: &bind.Plan{Components: []bind.ComponentPlan{{Key: "svc", Machines: []string{"db-1"}}}}}},
		{name: "no plan and no refusal", answer: &exec.Response{}, broken: true},
		{name: "a refusal the server does not know", answer: &exec.Response{Refusal: "later"}, broken: true},
		{
			name: "the stand refuses the launch in its words", answer: &exec.Response{Refusal: "pack_launch_refused", Error: "count five builds no stand"},
			reason: "package_launch_refused", detail: "count five builds no stand", params: map[string]string{"message": "count five builds no stand"},
		},
		{
			name: "the stand fails otherwise", answer: &exec.Response{Refusal: "pack_inputs_invalid", Error: "x.star:9:5: evaluation_failed"},
			reason: "package_launch_refused", detail: "x.star:9:5: evaluation_failed", params: map[string]string{"message": "x.star:9:5: evaluation_failed"},
		},
		{
			name: "the form refuses the inputs", answer: &exec.Response{Refusal: "pack_inputs_invalid", Validation: raw},
			reason: "pack_inputs_invalid", detail: "package inputs are invalid", validation: true,
		},
		{name: "the address names no test", answer: &exec.Response{Refusal: "test_address"}, reason: "test_address", detail: "invalid test address"},
		{
			name: "the launch keeps a stand the service cannot run on",
			answer: &exec.Response{
				Refusal: "pack_binding_invalid", Error: "server on db-1: container privileges and clock sync require a new disposable machine",
				BindReason: spec.BindContainersDisposable, BindParams: map[string]string{"key": "server", "machine": "db-1"},
			},
			reason: spec.BindContainersDisposable,
			detail: "server on db-1: container privileges and clock sync require a new disposable machine",
			params: map[string]string{"key": "server", "machine": "db-1"},
		},
		{
			name: "the launch binds a stand it does not bring",
			answer: &exec.Response{
				Refusal: "pack_binding_invalid", Error: "an existing stand: stand \"lab\" is not one the run brings",
				BindReason: spec.BindStandNotBrought, BindParams: map[string]string{"stand": "lab"},
			},
			reason: spec.BindStandNotBrought,
			detail: `an existing stand: stand "lab" is not one the run brings`,
			params: map[string]string{"stand": "lab"},
		},
		{
			name: "a binding reason the server does not know", broken: true,
			answer: &exec.Response{Refusal: "pack_binding_invalid", BindReason: "later", BindParams: map[string]string{}},
		},
		{
			name: "the stand binds to nothing", answer: &exec.Response{Refusal: "pack_binding_invalid", Error: "no machine of role db"},
			reason: "pack_binding_invalid", detail: "no machine of role db", params: map[string]string{"message": "no machine of role db"},
		},
		{
			name: "the binding says nothing", answer: &exec.Response{Refusal: "pack_binding_invalid"},
			reason: "pack_binding_invalid", detail: "stand binding is invalid", params: map[string]string{"message": "stand binding is invalid"},
		},
		{
			name: "a kept stand no longer matches", answer: &exec.Response{Refusal: "spec_mismatch"},
			code: errs.CodeConflict, reason: "spec_mismatch", detail: "the stand's kept services do not match the test",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			plan, err := previewAnswer(tc.answer)

			if tc.broken {
				require.ErrorIs(t, err, errEmptyAnswer)

				return
			}

			if tc.reason == "" {
				require.NoError(t, err)
				require.Equal(t, bind.Plan{Components: []bind.ComponentPlan{{Key: "svc", Machines: []string{"db-1"}}}}, plan)

				return
			}

			require.Empty(t, plan)

			var problem *errs.Error
			require.ErrorAs(t, err, &problem)

			code := tc.code
			if code == "" {
				code = errs.CodeInvalid
			}

			require.Equal(t, code, problem.Code)
			require.Equal(t, tc.reason, problem.Reason)
			require.Equal(t, tc.detail, problem.Detail)
			require.Equal(t, tc.params, problem.Params)

			switch report := problem.Validation.(type) {
			case *schemapb.ValidationResult:
				require.True(t, tc.validation)
				require.Len(t, report.GetErrors(), 1)
			case nil:
				require.False(t, tc.validation)
			}

			require.NotErrorIs(t, err, errEmptyAnswer)
		})
	}
}
